package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func continuationStopIntent(t *testing.T, h *roomHarness, s *inputSession) *userStop {
	t.Helper()
	w := inspectContinuation(t, s)
	r := &userStop{WorkID: w.WorkID, ExpectedRevision: w.Revision, ExecutionID: w.CurrentExecution.Turn, Turn: w.CurrentExecution.Turn, Generation: w.CurrentExecution.Generation, Actor: humanCaller.Author, CreatedAt: time.Now().UTC()}
	if err := h.store.saveScheduling(memberScheduling{Version: formatVersion, MemberIdentity: s.storage.id, Used: r.ExecutionID, UserStop: r}); err != nil {
		t.Fatal(err)
	}
	return r
}

func reopenContinuation(t *testing.T, h *roomHarness, s *inputSession) *inputSession {
	t.Helper()
	h.reload(t, true)
	svc := s.service
	svc.store, svc.room = h.store, h.addr
	if _, err := h.store.sharedInputs(false); err != nil {
		t.Fatal(err)
	}
	p, err := svc.inputStorage(s.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	return &inputSession{storage: p, service: svc, execution: s.execution, workID: s.workID, unified: true}
}

func TestWorkContinuationDurableRoomPrivateProtectionAndStop(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 2)
	ref := receiveHistoryItem(t, s, storedGitLab(s.storage.id, "one", "events", "7", "42", "private material"))
	s = nextHistoryTurn(t, h, s)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "room", roomStreamRef(s.storage.id), 100, true)
	readInputStream(t, s, "private", ref, 100, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	before := inspectContinuation(t, s)
	// Remove the original execution protection. Only the persisted work protects.
	if err := s.coordinate(h.ctx, func(r inputstream.ExecutionStorage) error { return r.Seal(s.execution) }); err != nil {
		t.Fatal(err)
	}
	s = reopenContinuation(t, h, s)
	if w := inspectContinuation(t, s); !reflect.DeepEqual(before, w) {
		t.Fatal("reopen changed references or proof", w)
	}
	clear := ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: 1}
	roomError[ClearReceipt](t, h, clear, ErrBusy)
	inventory := inputSourceInventory{Revision: "released", Pending: map[notification.SourceID]map[string]bool{{Provider: "gitlab", Channel: "events"}: {}}}
	plan, err := s.storage.maintain("gitlab", inventory, time.Now().Add(30*24*time.Hour))
	if err != nil || plan.Usage.Records != 0 {
		t.Fatal("private work reclaimed", plan, err)
	}
	// Unrelated successful turns cannot overwrite the last authoritative failure.
	a, err := h.store.LoadAgent(s.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	overwrite := a
	overwrite.TurnNumber++
	overwrite.Turn = &TurnRecord{Number: overwrite.TurnNumber, Status: "running", SnapshotSeq: 2}
	if err := h.store.SaveAgent(overwrite); !errors.Is(err, ErrConflict) {
		t.Fatal("overwrote open work", err)
	}
	stop := continuationStopIntent(t, h, s)
	if err := h.store.stopContinuation(h.ctx, s.storage.id, stop, func() error { return ErrBusy }); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if inspectContinuation(t, s).Closure != nil {
		t.Fatal("idle treated as settlement")
	}
	if _, err := s.storage.prepareContinuation(h.ctx, inputstream.Execution{Generation: "forbidden", Turn: s.execution.Turn + 1}, before.WorkID, before.Revision); !errors.Is(err, ErrBusy) {
		t.Fatal("stop intent allowed rebind", err)
	}
	// The durable scheduling intent survives a second restart before closing.
	s = reopenContinuation(t, h, s)
	saved, err := h.store.loadScheduling(s.storage.id)
	if err != nil || saved.UserStop.WorkID != stop.WorkID {
		t.Fatal(saved, err)
	}
	if err := h.store.stopContinuation(h.ctx, s.storage.id, saved.UserStop, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	after := inspectContinuation(t, s)
	if after.Closure == nil || after.Closure.EndKind != "user_stop" || len(after.Pages) != 0 {
		t.Fatal(after)
	}
	if _, err := h.store.continuationTarget(s.storage.id, stop.WorkID, after.Revision); !errors.Is(err, ErrConflict) {
		t.Fatal("accepted closure revision instead of original stop target", err)
	}
	files := historyTree(t, h.store.dir)
	if err := h.store.stopContinuation(h.ctx, s.storage.id, stop, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(files, historyTree(t, h.store.dir)) {
		t.Fatal("duplicate stop rewrote files")
	}
	if _, err := h.store.continuationTarget(s.storage.id, stop.WorkID, stop.ExpectedRevision+10); !errors.Is(err, ErrConflict) {
		t.Fatal("stale stop accepted", err)
	}
	roomCall[ClearReceipt](t, h, clear)
	plan, err = s.storage.maintain("gitlab", inventory, time.Now().Add(30*24*time.Hour))
	if err != nil || plan.Usage.Records != 1 {
		t.Fatal("closed work retained private prefix", plan, err)
	}
	if h.list(t).Members[0].ReadThrough != 2 {
		t.Fatal("stop changed consumption")
	}
	// A new root replaces the small receipt; delayed requests cannot touch it.
	next, err := s.storage.prepareContinuation(h.ctx, inputstream.Execution{Generation: "new-work", Turn: s.execution.Turn + 1}, "", 0)
	if err != nil || next.WorkID == stop.WorkID {
		t.Fatal(next, err)
	}
	if _, err := h.store.continuationTarget(s.storage.id, stop.WorkID, stop.ExpectedRevision); !errors.Is(err, ErrConflict) {
		t.Fatal("old stop affected replacement", err)
	}
}

func TestWorkContinuationAttachmentProtectionOfflineAndRelease(t *testing.T) {
	parallelFixtureTest(t)
	h, s := roomAttachmentReaderFixture(t)
	one, orphan := uploadTestAttachment(t, h.store, 1), uploadTestAttachment(t, h.store, 2)
	postAttachmentMessage(t, h, "retained image", one)
	s = nextHistoryTurn(t, h, s)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "image", roomStreamRef(s.storage.id), 100, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinate(h.ctx, func(r inputstream.ExecutionStorage) error { return r.Seal(s.execution) }); err != nil {
		t.Fatal(err)
	}
	h.reload(t, true)
	// No member owner is loaded. Disk work still protects Room and its image.
	roomError[ClearReceipt](t, h, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: 1}, ErrBusy)
	h.store.mu.Lock()
	h.store.attachmentStorage().now = func() time.Time { return one.CreatedAt.Add(2 * roomAttachmentTTL) }
	err := h.store.collectAttachments()
	h.store.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(h.store.attachmentPath(one.Attachment.ID)); err != nil {
		t.Fatal("referenced image removed", err)
	}
	if _, err := os.Stat(h.store.attachmentPath(orphan.Attachment.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unreferenced image retained", err)
	}
	s.service.store, s.service.room = h.store, h.addr
	p, err := s.service.inputStorage(s.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	s.storage = p
	stop := continuationStopIntent(t, h, s)
	if err := h.store.stopContinuation(h.ctx, p.id, stop, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	// Closed execution and stop receipt also allow clear with no loaded owner.
	h.reload(t, true)
	h.store.mu.Lock()
	h.store.attachmentStorage().now = func() time.Time { return one.CreatedAt.Add(2 * roomAttachmentTTL) }
	h.store.mu.Unlock()
	roomCall[ClearReceipt](t, h, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: 1})
	if _, err := os.Stat(h.store.attachmentPath(one.Attachment.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("closed work held attachment", err)
	}
}

type continuationSettlementBackend struct {
	dshBackend
	blocked *atomic.Bool
}

func (b continuationSettlementBackend) checkReset(SessionOptions, string) error {
	if b.blocked.Load() {
		return ErrBusy
	}
	return nil
}

func TestWorkContinuationHumanIdleStopControls(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 1)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "read", roomStreamRef(s.storage.id), 100, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	w := inspectContinuation(t, s)
	if err := h.store.saveScheduling(memberScheduling{Version: formatVersion, MemberIdentity: s.storage.id, Used: s.execution.Turn}); err != nil {
		t.Fatal(err)
	}
	a, err := h.store.LoadAgent(s.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	var blocked atomic.Bool
	blocked.Store(true)
	addr, err := h.spawn(&MemberAgent{Options: adapterOptions(h.store, s.storage.id), Store: h.store, Room: h.addr, Backend: continuationSettlementBackend{dshBackend: dshBackend{store: h.store}, blocked: &blocked}, Restored: &a, RestoredTurnsUsed: s.execution.Turn})
	if err != nil {
		t.Fatal(err)
	}
	svc := s.service
	svc.targets = map[string]actorx.Addr{s.storage.id.MembershipID: addr}
	req := apiRequest{Caller: humanCaller, AgentID: s.storage.id.AgentID, MembershipID: s.storage.id.MembershipID, WorkID: w.WorkID, ExpectedRevision: w.Revision}
	bad := req
	bad.ExecutionID = 1
	if _, err := svc.control(h.ctx, bad, "cancel"); !errors.Is(err, ErrRequest) {
		t.Fatal("accepted ambiguous target", err)
	}
	bad = req
	bad.ExpectedRevision++
	if _, err := svc.control(h.ctx, bad, "cancel"); !errors.Is(err, ErrConflict) {
		t.Fatal("accepted stale revision", err)
	}
	if _, err := svc.control(h.ctx, req, "cancel"); !errors.Is(err, ErrBusy) {
		t.Fatal("released before backend settlement", err)
	}
	status := inspectMember(t, h.ctx, addr, s.storage.id)
	if status.Active || !status.Paused || status.WorkContinuation == nil || status.WorkContinuation.Reason != "waiting_for_stop_settlement" {
		t.Fatal(status)
	}
	blocked.Store(false)
	for range 2 {
		if _, err := svc.control(h.ctx, req, "cancel"); err != nil {
			t.Fatal(err)
		}
	}
	status = inspectMember(t, h.ctx, addr, s.storage.id)
	if status.WorkContinuation != nil || status.Active || !status.Paused {
		t.Fatal(status)
	}
	state, err := h.store.loadScheduling(s.storage.id)
	if err != nil || state.UserStop == nil || state.UserStop.Outcome != userStopConfirmed || !state.UserStop.Published || state.Enabled {
		t.Fatal(state, err)
	}
	room, err := h.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, m := range room.Messages {
		if m.Event != nil && m.Event.Kind == "user_stop" {
			count++
			if !strings.Contains(m.Text, "本次处理") {
				t.Fatal(m)
			}
		}
	}
	if count != 1 {
		t.Fatal("duplicate or missing stop event", count)
	}
}

func TestWorkContinuationCorruptionFencesStartupAndGC(t *testing.T) {
	parallelFixtureTest(t)
	for _, kind := range []string{"checksum", "identity", "missing", "proof"} {
		t.Run(kind, func(t *testing.T) {
			h, s := unifiedReaderFixture(t, 1)
			s = admitContinuationTest(t, h, s, false)
			readInputStream(t, s, "read", roomStreamRef(s.storage.id), 100, true)
			if err := finishContinuationTest(h, s, "failed"); err != nil {
				t.Fatal(err)
			}
			if err := s.coordinate(h.ctx, func(r inputstream.ExecutionStorage) error { return r.Seal(s.execution) }); err != nil {
				t.Fatal(err)
			}
			w := inspectContinuation(t, s)
			path := filepath.Join(h.store.dir, "agents", s.storage.id.MembershipID, "continuation.json")
			h.reload(t, true)
			switch kind {
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			default:
				if kind == "checksum" {
					w.Checksum = "bad"
				}
				if kind == "identity" {
					w.MembershipID = "other"
					w.Checksum = workChecksum(w)
				}
				if kind == "proof" {
					w.Pages[0].Evidence.Proof = "forged"
					w.Checksum = workChecksum(w)
				}
				data, _ := json.Marshal(w)
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := h.store.openPlatformInputStorage(s.storage.id, storageAdapters()); err == nil {
				t.Fatal("startup accepted corrupt work")
			}
			before := historyTree(t, h.store.dir)
			if _, err := h.addr.Call[ClearReceipt](h.ctx, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: 1}); err == nil {
				t.Fatal("GC accepted corrupt work")
			}
			if !reflect.DeepEqual(before, historyTree(t, h.store.dir)) {
				t.Fatal("corrupt work mutated storage")
			}
		})
	}
}

func TestWorkContinuationMetadataCapacityIsAtomic(t *testing.T) {
	parallelFixtureTest(t)
	for _, kind := range []string{"pages", "locations", "bytes"} {
		t.Run(kind, func(t *testing.T) {
			h, s := unifiedReaderFixture(t, 1)
			s = admitContinuationTest(t, h, s, false)
			readInputStream(t, s, "read", roomStreamRef(s.storage.id), 100, true)
			original := inspectContinuation(t, s)
			save := func(v workContinuation) error {
				return s.storage.run(h.ctx, "work_context", func(context.Context) error {
					h.store.mu.Lock()
					defer h.store.mu.Unlock()
					return s.storage.saveContinuationLocked(v)
				})
			}
			w := original
			w.Pages = nil
			switch kind {
			case "pages":
				for i := range workContinuationPages {
					p := original.Pages[0]
					p.ID = fmt.Sprint("page-", i)
					p.Evidence = nil
					w.Pages = append(w.Pages, p)
				}
			case "locations":
				for from := 0; from < workContinuationLocations; from += 100 {
					p := original.Pages[0]
					p.ID = fmt.Sprint("max-page-", from)
					p.Evidence = nil
					p.From = uint64(from)
					p.Through = uint64(min(from+100, workContinuationLocations))
					p.Snapshot.Through = 4097
					p.Locations = nil
					for seq := p.From + 1; seq <= p.Through; seq++ {
						p.Locations = append(p.Locations, inputstream.Location{Partition: p.Snapshot.Partition, Seq: seq})
					}
					w.Pages = append(w.Pages, p)
				}
			case "bytes":
				p := original.Pages[0]
				p.Evidence = nil
				p.ID = strings.Repeat("x", workContinuationBytes-4096)
				w.Pages = []workContinuationPage{p}
			}
			if err := save(w); err != nil {
				t.Fatal("valid boundary refused", err)
			}
			before := historyTree(t, h.store.dir)
			switch kind {
			case "pages":
				p := w.Pages[0]
				p.ID = "overflow"
				w.Pages = append(w.Pages, p)
			case "locations":
				p := &w.Pages[len(w.Pages)-1]
				p.Through++
				p.Locations = append(p.Locations, inputstream.Location{Partition: p.Snapshot.Partition, Seq: 4097})
			case "bytes":
				w.Pages[0].ID += strings.Repeat("x", 8192)
			}
			if err := save(w); !errors.Is(err, errWorkContextCapacity) {
				t.Fatal("overflow accepted", err)
			}
			if !reflect.DeepEqual(before, historyTree(t, h.store.dir)) {
				t.Fatal("overflow changed storage")
			}
		})
	}
}

func TestWorkContinuationPausedPrefixBackpressure(t *testing.T) {
	parallelFixtureTest(t)
	state := historyRoom(maxMessages, "retained")
	h, s := newUnifiedReaderFixture(t, state, 40*time.Second)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "first", roomStreamRef(s.storage.id), 1, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinate(h.ctx, func(r inputstream.ExecutionStorage) error { return r.Seal(s.execution) }); err != nil {
		t.Fatal(err)
	}
	h.reload(t, true)
	roomError[ClearReceipt](t, h, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: 128}, ErrBusy)
	roomError[PostReceipt](t, h, h.post(humanCaller, "overflow", "later input"), ErrCapacity)
	s.service.store, s.service.room = h.store, h.addr
	p, err := s.service.inputStorage(s.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	s.storage = p
	w := inspectContinuation(t, s)
	if len(w.Pages) != 1 || len(w.Pages[0].Locations) != 1 {
		t.Fatal(w)
	}
	t.Logf("one retained location holds %d Room records under prefix reclamation; overflow remains backpressured", maxMessages)
	stop := continuationStopIntent(t, h, s)
	if err := h.store.stopContinuation(h.ctx, p.id, stop, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	roomCall[ClearReceipt](t, h, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: 128})
	receipt := roomCall[PostReceipt](t, h, h.post(humanCaller, "overflow", "later input"))
	if receipt.Seq != maxMessages+1 {
		t.Fatal("backpressure changed append identity", receipt)
	}
}

func TestWorkContinuationCandidateStopRetainsNativeBarrier(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 1)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "unconfirmed", roomStreamRef(s.storage.id), 1, false)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	stop := continuationStopIntent(t, h, s)
	s = reopenContinuation(t, h, s)
	if err := h.store.stopContinuation(h.ctx, s.storage.id, stop, func() error { return nil }); !errors.Is(err, inputstream.ErrBusy) {
		t.Fatal("stop bypassed page barrier", err)
	}
	w := inspectContinuation(t, s)
	if w.Closure != nil || len(w.Pages) != 1 || w.Pages[0].Evidence != nil || h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("candidate proved consumption", w)
	}
	roomError[ClearReceipt](t, h, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: 1}, ErrBusy)
}

func TestCollaborationStopRetiresUnconfirmedRoomInput(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 1)
	const generation = "session.json.dsh"
	s.execution.Generation = generation
	s = nextHistoryTurn(t, h, s)
	s = admitContinuationTest(t, h, s, false)
	id := s.storage.id
	dir := filepath.Join(h.store.dir, "agents", id.MembershipID)
	if err := os.Mkdir(filepath.Join(dir, generation), 0700); err != nil {
		t.Fatal(err)
	}
	if err := h.store.save(filepath.Join(dir, "session.json"), sessionReference{Version: formatVersion, MemberIdentity: id, Directory: generation}, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	remote := remoteSession{Device: "worker", Assignment: "original", Operation: "pending", Binding: agent.ExecutionBinding{MemberIdentity: id, Generation: generation}}
	save := func() {
		t.Helper()
		if err := h.store.save(filepath.Join(dir, generation, "remote.json"), remote, maxPrivateFileBytes); err != nil {
			t.Fatal(err)
		}
	}
	save()
	readInputStream(t, s, "unconfirmed", roomStreamRef(id), 1, false)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	continuationStopIntent(t, h, s)
	s = reopenContinuation(t, h, s)
	closeWork := func(stop bool) error { return s.service.closeCollaborationWork(h.ctx, id, humanCaller, stop) }
	if err := closeWork(true); err == nil || inspectContinuation(t, s).Closure != nil {
		t.Fatal("pending device operation allowed stop", err)
	}
	remote.Operation = ""
	save()
	if err := closeWork(false); !errors.Is(err, inputstream.ErrBusy) {
		t.Fatal("completion bypassed missing receipt", err)
	}
	if err := closeWork(true); err != nil {
		t.Fatal(err)
	}
	s = reopenContinuation(t, h, s)
	if err := closeWork(true); err != nil {
		t.Fatal(err)
	}
	state, err := s.storage.repository.State(s.execution)
	if err != nil || !state.Closed || len(state.Attempts) != 1 || state.Attempts[0].Phase != "stopped_unconfirmed" || state.Attempts[0].Received || h.list(t).Members[0].ReadThrough != 0 || h.store.continuationStatus(id) != nil {
		t.Fatal("stop lost or consumed input", err)
	}
	if err := s.storage.repository.Barrier(s.execution); !errors.Is(err, inputstream.ErrBusy) {
		t.Fatal("stop became a delivery proof", err)
	}
	if err := s.storage.repository.Handoff(s.execution, state.Attempts[0].ID); err == nil {
		t.Fatal("replayed stopped input")
	}
}

func TestWorkContinuationSharedAckLossKeepsExactProofAcrossReopen(t *testing.T) {
	parallelFixtureTest(t)
	// Install before input owners start; arm atomically after the original page
	// is prepared, and retain the hook until Store.Close joins all writers.
	var loseAck atomic.Bool
	h, s, _, _ := sharedReadersWithin(t, 10*time.Second, func(_ *Room, store *Store) {
		rename := store.ops.rename
		store.ops.rename = func(from, to string) error {
			if loseAck.Load() && strings.Contains(to, "shared-inboxes") && strings.HasSuffix(to, "partition.json") {
				return errors.New("lost shared release acknowledgement")
			}
			return rename(from, to)
		}
	})
	receiveSharedFixture(t, s, "one", "42")
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "original-call", sharedRef(t, s), 1, false)
	original := inspectContinuation(t, s)
	loseAck.Store(true)
	if err := s.receiveCall(h.ctx, "original-call"); !errors.Is(err, inputstream.ErrCommitUnknown) && !errors.Is(err, ErrCommitUnknown) {
		t.Fatal(err)
	}
	if err := h.store.SaveAgent(AgentSnapshot{Version: formatVersion, MemberIdentity: s.storage.id}); !errors.Is(err, ErrCommitUnknown) {
		t.Fatal("unknown commit did not freeze writes", err)
	}
	s = reopenContinuation(t, h, s)
	state, err := s.inputState(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !state.Attempts[0].Received {
		t.Fatal("lost exact framework-triggered native confirmation")
	}
	if w := inspectContinuation(t, s); w.Pages[0].Evidence == nil || w.Pages[0].Evidence.Proof != state.Attempts[0].Proof() {
		t.Fatal("startup lost original page proof", w)
	}
	if _, err := s.storage.prepareContinuation(h.ctx, inputstream.Execution{Generation: "blocked", Turn: 2}, original.WorkID, original.Revision); err == nil {
		t.Fatal("unfinished original checkpoint admitted replacement")
	}
	// The existing original-call protocol replays its same native confirmation.
	// No cursor-based reconstruction or new call identity is used.
	if err := s.receiveCall(h.ctx, "original-call"); err != nil {
		t.Fatal(err)
	}
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	w := inspectContinuation(t, s)
	if len(w.Pages) != 1 || w.Pages[0].Evidence == nil || !w.Pages[0].Evidence.Received || w.Pages[0].Evidence.Proof != state.Attempts[0].Proof() {
		t.Fatal("original proof not retained", w)
	}
	if err := s.receiveCall(h.ctx, "original-call"); err != nil {
		t.Fatal(err)
	}
	// A fresh read of the persisted shared-consumption file sees one original
	// page proof and no additional consumption/association from receipt retry.
	reopenedShared := s.storage.store.sharedHandle.Load()
	g, _ := reopenedShared.view.Load().grant(inputMember(s.storage.id))
	c, err := inputstream.LoadSharedConsumption(h.store.dir, inputMember(s.storage.id), reopenedShared.view.Load().root.Inbox, g.ID)
	if err != nil || len(c.Proofs) != 1 {
		t.Fatal(c, err)
	}
}

func TestWorkContinuationPageCapacityPreventsDelivery(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 2)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "first", roomStreamRef(s.storage.id), 1, true)
	w := inspectContinuation(t, s)
	page := w.Pages[0]
	w.Pages = nil
	for i := range workContinuationPages {
		p := page
		p.ID = fmt.Sprint("retained-", i)
		p.Evidence = nil
		w.Pages = append(w.Pages, p)
	}
	// Preserve the original page as well, so existing coordinator evidence still
	// has its exact record when the test terminal is eventually saved.
	w.Pages[0] = page
	if err := s.storage.run(h.ctx, "work_context", func(context.Context) error {
		h.store.mu.Lock()
		defer h.store.mu.Unlock()
		return s.storage.saveContinuationLocked(w)
	}); err != nil {
		t.Fatal(err)
	}
	result, _, release, err := s.readStream(h.ctx, "overflow", []byte(fmt.Sprintf(`{"stream_ref":%q,"limit":1}`, roomStreamRef(s.storage.id))))
	if release != nil {
		release()
	}
	if !errors.Is(err, errWorkContextCapacity) || result != nil {
		t.Fatal("capacity delivered new page", result, err)
	}
	if len(inspectContinuation(t, s).Pages) != workContinuationPages || h.list(t).Members[0].ReadThrough != 1 {
		t.Fatal("capacity advanced consumption")
	}
	state, err := s.inputState(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state.Attempts[len(state.Attempts)-1].Phase != "failed_before_output" {
		t.Fatal("overflow handed off", state)
	}
	if !errors.Is(s.finishDelivery(), errWorkContextCapacity) {
		t.Fatal("capacity stop would close unfinished work")
	}
}

func TestWorkContinuationStopIntentStartupCompletesWithoutModel(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 1)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "read", roomStreamRef(s.storage.id), 1, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	stop := continuationStopIntent(t, h, s)
	// Simulate loss of the control response after intent commit, before closure.
	s = reopenContinuation(t, h, s)
	a, err := h.store.LoadAgent(s.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	var blocked atomic.Bool
	addr, err := h.spawn(&MemberAgent{Options: adapterOptions(h.store, s.storage.id), Store: h.store, Room: h.addr, Backend: continuationSettlementBackend{dshBackend: dshBackend{store: h.store}, blocked: &blocked}, Restored: &a, RestoredTurnsUsed: s.execution.Turn})
	if err != nil {
		t.Fatal(err)
	}
	status := waitMember(t, h.ctx, addr, s.storage.id, func(v MemberStatus) bool { return v.WorkContinuation == nil })
	if status.Active || !status.Paused {
		t.Fatal(status)
	}
	saved, err := h.store.loadScheduling(s.storage.id)
	if err != nil || saved.UserStop.WorkID != stop.WorkID || saved.UserStop.Outcome != userStopConfirmed || !saved.UserStop.Published {
		t.Fatal(saved, err)
	}
	if w := inspectContinuation(t, s); w.Closure == nil || w.Closure.EndKind != "user_stop" {
		t.Fatal(w)
	}
}

func TestWorkContinuationStopUnknownCommitReopensSafely(t *testing.T) {
	parallelFixtureTest(t)
	for _, window := range []string{"intent_after_replace", "closure_before_replace", "closure_after_replace"} {
		t.Run(window, func(t *testing.T) {
			h, s := unifiedReaderFixture(t, 1)
			s = admitContinuationTest(t, h, s, false)
			readInputStream(t, s, "read", roomStreamRef(s.storage.id), 1, true)
			if err := finishContinuationTest(h, s, "failed"); err != nil {
				t.Fatal(err)
			}
			w := inspectContinuation(t, s)
			stop := &userStop{WorkID: w.WorkID, ExpectedRevision: w.Revision, ExecutionID: s.execution.Turn, Turn: s.execution.Turn, Generation: s.execution.Generation, Actor: humanCaller.Author, CreatedAt: time.Now().UTC()}
			originalRename, originalSync := h.store.ops.rename, h.store.ops.syncDir
			replaced := false
			h.store.ops.rename = func(from, to string) error {
				if filepath.Base(to) == "continuation.json" && window == "closure_before_replace" {
					return errors.New("interrupted closure replace")
				}
				err := originalRename(from, to)
				if err == nil && (window == "intent_after_replace" && filepath.Base(to) == "collaboration.json" || window == "closure_after_replace" && filepath.Base(to) == "continuation.json") {
					replaced = true
				}
				return err
			}
			h.store.ops.syncDir = func(dir string) error {
				if replaced {
					return errors.New("lost durable write response")
				}
				return originalSync(dir)
			}
			err := h.store.saveScheduling(memberScheduling{Version: formatVersion, MemberIdentity: s.storage.id, Used: s.execution.Turn, UserStop: stop})
			if window != "intent_after_replace" {
				if err != nil {
					t.Fatal(err)
				}
				err = h.store.stopContinuation(h.ctx, s.storage.id, stop, func() error { return nil })
			}
			if !errors.Is(err, ErrCommitUnknown) {
				t.Fatal("uncertain commit not surfaced", err)
			}
			h.store.ops.rename, h.store.ops.syncDir = originalRename, originalSync
			if err := h.store.saveScheduling(memberScheduling{Version: formatVersion, MemberIdentity: s.storage.id}); !errors.Is(err, ErrCommitUnknown) {
				t.Fatal("Store not frozen", err)
			}
			s = reopenContinuation(t, h, s)
			control, err := h.store.loadScheduling(s.storage.id)
			if err != nil || control.UserStop == nil || control.UserStop.WorkID != stop.WorkID {
				t.Fatal("durable intent lost", control, err)
			}
			if err := h.store.stopContinuation(h.ctx, s.storage.id, control.UserStop, func() error { return nil }); err != nil {
				t.Fatal(err)
			}
			closed := inspectContinuation(t, s)
			if closed.Closure == nil || closed.Closure.EndKind != "user_stop" || closed.Closure.StopRevision != stop.ExpectedRevision {
				t.Fatal(closed)
			}
			if h.list(t).Members[0].ReadThrough != 1 {
				t.Fatal("stop replayed consumption")
			}
		})
	}
}

func TestWorkContinuationMaximumNativePagesAndMultipleStreams(t *testing.T) {
	// The original 10s fixture deadline can expire under four-slot race I/O.
	// Keep this capacity case serial rather than extending its timeout.
	h, s := unifiedReaderFixture(t, 100)
	refs := []string{}
	// Five private streams share the original maximum 25-entry per-turn budget.
	for stream := range 5 {
		for n := range 5 {
			ref := receiveHistoryItem(t, s, storedGitLab(s.storage.id, fmt.Sprintf("native-%d-%d", stream, n), "events", "7", fmt.Sprint(100+stream), "saved payload"))
			if n == 0 {
				refs = append(refs, ref)
			}
		}
	}
	s = nextHistoryTurn(t, h, s)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "maximum-room-page", roomStreamRef(s.storage.id), 100, true)
	for i, ref := range refs {
		readInputStream(t, s, fmt.Sprint("native-stream-", i), ref, 25, true)
	}
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	w := inspectContinuation(t, s)
	if len(w.Pages) != 6 || len(w.Pages[0].Locations) != 100 {
		t.Fatal(w)
	}
	private := 0
	for _, p := range w.Pages[1:] {
		private += len(p.Locations)
		if p.Evidence == nil {
			t.Fatal("lost native proof", p)
		}
	}
	if private != inputstream.PlatformReadLimit {
		t.Fatal(private)
	}
	s = reopenContinuation(t, h, s)
	if restored := inspectContinuation(t, s); !reflect.DeepEqual(w, restored) {
		t.Fatal("maximum/multi-stream snapshot changed", restored)
	}
}

func TestWorkContinuationReclamationRacesStop(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 1)
	ref := receiveHistoryItem(t, s, storedGitLab(s.storage.id, "race", "events", "7", "42", "retained"))
	s = nextHistoryTurn(t, h, s)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "room", roomStreamRef(s.storage.id), 1, true)
	readInputStream(t, s, "private", ref, 25, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinate(h.ctx, func(r inputstream.ExecutionStorage) error { return r.Seal(s.execution) }); err != nil {
		t.Fatal(err)
	}
	stop := continuationStopIntent(t, h, s)
	inventory := inputSourceInventory{Revision: "released", Pending: map[notification.SourceID]map[string]bool{{Provider: "gitlab", Channel: "events"}: {}}}
	start := make(chan struct{})
	results := make(chan error, 3)
	go func() {
		<-start
		for range 8 {
			if _, err := s.storage.maintain("gitlab", inventory, time.Now().Add(30*24*time.Hour)); err != nil {
				results <- err
				return
			}
		}
		results <- nil
	}()
	go func() {
		<-start
		_, err := h.addr.Call[ClearReceipt](h.ctx, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: 1})
		results <- err
	}()
	go func() {
		<-start
		results <- h.store.stopContinuation(h.ctx, s.storage.id, stop, func() error { return nil })
	}()
	close(start)
	for range 3 {
		if err := <-results; err != nil && !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
	}
	if w := inspectContinuation(t, s); w.Closure == nil {
		t.Fatal("reclaim raced past work", w)
	}
	roomCall[ClearReceipt](t, h, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: 1})
	if _, err := s.storage.maintain("gitlab", inventory, time.Now().Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	snap, err := s.storage.repository.Snapshot("gitlab")
	if err != nil || snap.Reclaimed != 1 {
		t.Fatal(snap, err)
	}
}

func TestWorkContinuationUnhandedCandidatesStopWithoutConsumption(t *testing.T) {
	parallelFixtureTest(t)
	for _, kind := range []string{"room", "private", "shared"} {
		for _, stage := range []string{"reserved", "prepared"} {
			t.Run(kind+"/"+stage, func(t *testing.T) {
				var h *roomHarness
				var s *inputSession
				var ref string
				switch kind {
				case "room":
					h, s = unifiedReaderFixture(t, 1)
					ref = roomStreamRef(s.storage.id)
				case "private":
					h, s = unifiedReaderFixture(t, 0)
					ref = receiveHistoryItem(t, s, storedGitLab(s.storage.id, "unhanded", "events", "7", "42", "candidate"))
					s = nextHistoryTurn(t, h, s)
				case "shared":
					h, s, _, _ = sharedReaders(t)
					receiveSharedFixture(t, s, "unhanded", "42")
					ref = sharedRef(t, s)
				}
				s = admitContinuationTest(t, h, s, false)
				q := inputstream.ReadRequest{Turn: s.execution.Turn, Stream: ref, ID: "candidate", Limit: 1}
				var page inputstream.ReadAttempt
				var err error
				switch kind {
				case "room":
					page, err = s.reserveRoom(h.ctx, q, nil, roomTextPageBytes)
				case "shared":
					page, err = s.reserveShared(h.ctx, q)
				case "private":
					err = s.coordinate(h.ctx, func(r inputstream.ExecutionStorage) error { var e error; page, e = r.Reserve(s.execution, q); return e })
				}
				if err != nil {
					t.Fatal(err)
				}
				if err := s.recordContinuationPage(h.ctx, page); err != nil {
					t.Fatal(err)
				}
				if stage == "prepared" {
					if kind == "room" {
						err = s.prepareRoomPage(h.ctx, page, s.renderInputPage, roomTextPageBytes)
					} else {
						err = s.preparePlatformPage(h.ctx, page, s.renderInputPage)
					}
					if err != nil {
						t.Fatal(err)
					}
				}
				if err := finishContinuationTest(h, s, "failed"); err != nil {
					t.Fatal(err)
				}
				stop := continuationStopIntent(t, h, s)
				if err := h.store.stopContinuation(h.ctx, s.storage.id, stop, func() error { return nil }); err != nil {
					t.Fatal(err)
				}
				state, err := s.inputState(h.ctx)
				if err != nil || !state.Closed || state.Attempts[0].Phase != "failed_before_output" {
					t.Fatal(state, err)
				}
				if w := inspectContinuation(t, s); w.Closure == nil {
					t.Fatal(w)
				}
				switch kind {
				case "room":
					if h.list(t).Members[0].ReadThrough != 0 {
						t.Fatal("stop consumed unhanded Room candidate")
					}
				case "private":
					locations, err := s.storage.repository.PendingLocations(nil)
					if err != nil || len(locations) != 1 {
						t.Fatal("stop consumed unhanded private candidate", locations, err)
					}
				case "shared":
					shared := h.store.sharedHandle.Load()
					g, _ := shared.view.Load().grant(inputMember(s.storage.id))
					c, err := inputstream.LoadSharedConsumption(h.store.dir, inputMember(s.storage.id), shared.view.Load().root.Inbox, g.ID)
					if err != nil || len(c.Through) != 0 || len(c.Proofs) != 0 {
						t.Fatal("stop consumed unhanded shared candidate", c, err)
					}
					if shared.view.Load().root.Pages[page.ID].State != "aborted" {
						t.Fatal("native page was not released after abort")
					}
				}
			})
		}
	}
}

func TestWorkContinuationSharedPreparationIntentCanStop(t *testing.T) {
	parallelFixtureTest(t)
	for _, fixed := range []bool{false, true} {
		t.Run(fmt.Sprint("fixed-", fixed), func(t *testing.T) {
			h, s, _, shared := sharedReaders(t)
			receiveSharedFixture(t, s, "intent", "42")
			s = admitContinuationTest(t, h, s, false)
			ref := sharedRef(t, s)
			_, g, physical, err := s.sharedStream(ref)
			if err != nil {
				t.Fatal(err)
			}
			q := inputstream.ReadRequest{Turn: s.execution.Turn, Stream: ref, ID: "intent", Limit: 1}
			request, err := inputOwnerValue(h.ctx, s.storage, "work_context", func(context.Context) (inputstream.SharedPageRequest, error) {
				return s.storage.repository.ReserveSharedIntent(s.execution, q, inputstream.SharedPageRequest{Inbox: shared.view.Load().root.Inbox, Partition: shared.view.Load().snapshot.Partition, Member: inputMember(s.storage.id), Grant: g.ID, Stream: physical, Execution: s.execution, From: g.Start})
			})
			if err != nil {
				t.Fatal(err)
			}
			if fixed {
				if _, err := sharedOwnerValue(h.ctx, shared, func() (inputstream.SharedPage, error) { return shared.repository.FixSharedPage(request) }); err != nil {
					t.Fatal(err)
				}
			}
			if err := finishContinuationTest(h, s, "failed"); err != nil {
				t.Fatal(err)
			}
			stop := continuationStopIntent(t, h, s)
			if err := h.store.stopContinuation(h.ctx, s.storage.id, stop, func() error { return nil }); err != nil {
				t.Fatal(err)
			}
			state, err := s.inputState(h.ctx)
			if err != nil || state.SharedIntent != nil || !state.Closed {
				t.Fatal(state, err)
			}
			if fixed && shared.view.Load().root.Pages[request.Page].State != "aborted" {
				t.Fatal("fixed intent leaked native protection")
			}
			c, err := inputstream.LoadSharedConsumption(h.store.dir, inputMember(s.storage.id), shared.view.Load().root.Inbox, g.ID)
			if err != nil || len(c.Through) != 0 || len(c.Proofs) != 0 {
				t.Fatal("intent stop consumed input", c, err)
			}
		})
	}
}
