//go:build integration || e2e

package room

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/persistence"
	"github.com/mark3labs/mcp-go/mcp"
)

func readCorrection(t *testing.T, s *inputSession, native string) receiverInput {
	t.Helper()
	target := receiptTarget{s.storage.id, s.execution, s.inputWorkID(), native}
	result := receiptTool(t, s, target.call(), "inbox_read", inputstream.StreamReadRequest{Stream: roomStreamRef(target.Member)})
	return receiverInput{Target: target, Result: *result}
}

// A synthetic operation, using the actual Server checkpoint format. The MCP
// receiver runs locally, without a WorkerLink connection or a device grant.
func bindReceiptOperation(t *testing.T, first receiptTarget, in *receiverInput) string {
	t.Helper()
	binding := agent.ExecutionBinding{MemberIdentity: in.Target.Member, Generation: in.Target.Execution.Generation, UserID: "user", SpaceID: "space"}
	job := link.Job{ID: rand.Text(), Runtime: "primary", Binding: binding, Member: link.MemberOwner(binding), Call: first.call()}
	choice := remoteChoice{}.effective()
	choice.Runtime = job.Runtime
	server := remoteSession{Device: "device", Host: "worker", Choice: choice, Member: job.Member, Tools: link.MemberTools,
		Binding: binding, Operation: job.ID, Request: link.Digest(job),
		Page: &memberCheckpoint{AfterWork: true, Inbox: true, Work: in.Target.Work, Call: in.Target.call(), Through: 2,
			Body: link.Fingerprint(mcp.GetTextFromContent(in.Result.Content[0]))}}
	dir := filepath.Join(t.TempDir(), binding.Generation)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := persistence.NewWriter(persistence.DefaultOperations()).Save(filepath.Join(dir, "remote.json"), server, 128<<10); err != nil {
		t.Fatal(err)
	}
	in.Route = receiptRoute{server.Device, job.Runtime, job.ID, server.Request}
	return dir
}

func TestInputReceiptCorrectionWindows(t *testing.T) {
	parallelFixtureTest(t)
	for _, mode := range []string{"native", "live-lost", "worker-before", "worker-after", "source-after", "server-after"} {
		t.Run(mode, func(t *testing.T) {
			code := rand.Text()[:8]
			room := historyRoom(1, "请只回复代号 "+code)
			room.IsDirect = true
			h, s := newUnifiedReaderFixture(t, room, 10*time.Second)
			s = admitContinuationTest(t, h, s, false)
			first := readReceiptInput(t, h, s, code)
			dir := t.TempDir()
			runInputReceiver(t, dir, mustJSON(t, first), "accept", nil)
			if err := reconcileInputReceipt(h.ctx, s, dir); err != nil {
				t.Fatal(err)
			}
			roomCall[PostReceipt](t, h, h.post(humanCaller, "stop", "撤回，不要回复。"))
			in := readCorrection(t, s, rand.Text()[:22])
			server := bindReceiptOperation(t, first.Target, &in)
			original, err := s.inputState(h.ctx)
			if err != nil || len(original.Attempts) != 2 || !original.Attempts[0].Received || original.Attempts[1].From != 1 ||
				original.Attempts[1].Through != 2 || original.Attempts[1].Phase != "awaiting_confirmation" || original.Attempts[1].Received ||
				!strings.Contains(mcp.GetTextFromContent(in.Result.Content[0]), "撤回，不要回复。") {
				t.Fatal("wrong correction handoff", err)
			}
			worker := t.TempDir()
			wire := mustJSON(t, in)
			switch mode {
			case "native":
				interruptInputReceiver(t, worker, wire, "native")
			case "worker-before", "worker-after":
				interruptInputReceiver(t, worker, wire, strings.TrimPrefix(mode, "worker-"))
			case "live-lost", "source-after", "server-after":
				var live receiverRecord
				if err := json.Unmarshal(runReceiverProcess(t, worker, wire, "live"), &live); err != nil || live.Stage != "accepted" {
					t.Fatal("missing realtime receipt", err)
				}
				if mode == "source-after" {
					// Stop after the Room commit but before SettleOwned.
					// The live receipt disappears with this execution.
					if err := checkInputReceipt(h.ctx, s, live, in.Route); err != nil {
						t.Fatal(err)
					}
					roomCall[ReadConfirmation](t, h, ConfirmInputRead{MemberIdentity: s.storage.id, Attempt: original.Attempts[1]})
				}
				if mode == "server-after" {
					if err := verifyInputReceipt(h.ctx, s, live, in.Route); err != nil {
						t.Fatal(err)
					}
				}
				// No receiver or Worker record. Discard even the live response.
			}
			s = reopenReceiptTurn(t, h, s)
			op, err := readRemote(server)
			if err != nil || op.Binding.MemberIdentity != s.storage.id || op.Binding.Generation != s.execution.Generation ||
				op.Page == nil || !op.Page.AfterWork || op.Page.Work != s.inputWorkID() || op.Page.Call != original.Attempts[1].Request.ID ||
				op.Page.Body != link.Fingerprint(mcp.GetTextFromContent(in.Result.Content[0])) {
				t.Fatal("lost Server operation", err)
			}
			route := receiptRoute{op.Device, op.Choice.Runtime, op.Operation, op.Request}
			checkPending := func() {
				t.Helper()
				st, err := s.inputState(h.ctx)
				w := inspectContinuation(t, s)
				if err != nil || !reflect.DeepEqual(st.Attempts, original.Attempts) || !reflect.DeepEqual(st.Calls, original.Calls) ||
					w.WorkID != first.Target.Work || w.CurrentExecution != first.Target.Execution || len(w.Pages) != 2 ||
					w.Pages[1].ID != st.Attempts[1].ID || w.Pages[1].Evidence != nil || h.list(t).Members[0].ReadThrough != 1 ||
					!errors.Is(s.confirmationError(), inputstream.ErrBusy) || !errors.Is(s.service.checkSessionRecovery(s.storage.id), inputstream.ErrBusy) {
					t.Fatal("lost pending correction or allowed recovery", err)
				}
			}
			if mode != "server-after" && mode != "source-after" {
				checkPending()
			}
			var record receiverRecord
			err = readSnapshot(filepath.Join(worker, "receipt.json"), &record, 4096)
			if mode != "worker-after" && !errors.Is(err, os.ErrNotExist) {
				t.Fatal("unexpected Worker evidence", err)
			}
			switch mode {
			case "live-lost", "worker-before":
				// Retain the first page as evidence, never the unproven correction.
				if err := finishContinuationTest(h, s, "interrupted"); err != nil {
					t.Fatal(err)
				}
				s = reopenContinuation(t, h, s)
				checkPending()
				if w := inspectContinuation(t, s); w.Pages[0].Evidence == nil || !w.Pages[0].Evidence.Received {
					t.Fatal("lost original receipt")
				}
				return
			case "native":
				var native receiverInput
				if err := readSnapshot(filepath.Join(worker, "native.json"), &native, 1<<20); err != nil {
					t.Fatal(err)
				}
				record = receiverRecord{Route: native.Route, Target: native.Target, Stage: "accepted", Digest: inputstream.Digest(mustJSON(t, native.Result.Content))}
			case "worker-after":
				if err != nil {
					t.Fatal(err)
				}
				other := route
				for _, field := range []*string{&other.Device, &other.Runtime, &other.Operation, &other.Request} {
					other = route
					*field = rand.Text()
					if err := verifyInputReceipt(h.ctx, s, record, other); !errors.Is(err, ErrIdentity) {
						t.Fatal("accepted wrong operation", err)
					}
				}
				if err := reconcileInputReceipt(h.ctx, s, dir); !errors.Is(err, ErrIdentity) {
					t.Fatal("first receipt settled the correction", err)
				}
				checkPending()
			case "source-after":
				snapshot, err := h.store.LoadRoom()
				proof := snapshot.ReadProofs[s.storage.id.MembershipID]
				page := original.Attempts[1]
				if err != nil || proof.Confirmation.ReadReceipt != page.Proof() || proof.Confirmation.ReadThrough != page.Through ||
					proof.From != page.From || proof.Snapshot != page.Snapshot.Through || !reflect.DeepEqual(proof.Entries, []uint64{2}) {
					t.Fatal("missing source proof", err)
				}
				if err := s.receiveCall(h.ctx, op.Page.Call); err != nil || h.list(t).Revision != snapshot.Revision {
					t.Fatal("source commit repeated on recovery", err)
				}
			}
			if mode == "native" || mode == "worker-after" {
				if err := verifyInputReceipt(h.ctx, s, record, route); err != nil {
					t.Fatal(err)
				}
			}
			// Lose the Server acknowledgement. Only its settled page is
			// necessary now, even if the consumer retained nothing.
			before := h.list(t)
			s = reopenReceiptTurn(t, h, s)
			st, err := s.inputState(h.ctx)
			if err != nil || len(st.Attempts) != 2 || !reflect.DeepEqual(st.Calls, original.Calls) || !st.Attempts[1].Received ||
				st.Attempts[1].Phase != "settled" || s.confirmationError() != nil || before.Members[0].ReadThrough != 2 {
				t.Fatal("missing durable confirmation", err)
			}
			if err := s.receiveCall(h.ctx, op.Page.Call); err != nil {
				t.Fatal(err)
			}
			snapshot, err := h.store.LoadRoom()
			if err != nil || snapshot.Revision != before.Revision || snapshot.LatestSeq != 2 ||
				snapshot.ReadProofs[s.storage.id.MembershipID].Confirmation.ReadReceipt != original.Attempts[1].Proof() {
				t.Fatal("wrong same-page proof or duplicate consumption", err)
			}
			if err := finishContinuationTest(h, s, "interrupted"); err != nil {
				t.Fatal(err)
			}
			w := inspectContinuation(t, reopenContinuation(t, h, s))
			if w.WorkID != first.Target.Work || len(w.Pages) != 2 || w.Closure != nil {
				t.Fatal("changed Work")
			}
			for i, a := range original.Attempts {
				p := w.Pages[i]
				if p.ID != a.ID || !reflect.DeepEqual(p.Locations, a.Entries) || p.Evidence == nil || !p.Evidence.Received ||
					p.Evidence.Proof != a.Proof() || p.Evidence.ResultDigest != a.ResultDigest {
					t.Fatal("wrong Work evidence", i)
				}
			}
		})
	}
}

// Drop the successful correction proof response on the actual TLS link.
// The connector may only retry the same event on the original operation.
func TestInputReceiptCorrectionDisconnect(t *testing.T) {
	var mu sync.Mutex
	var proofs []string
	runRemoteMemberRunningInput(t, "read", func(proxy http.Handler) *httptest.Server {
		return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != link.Prefix+"operation" {
				proxy.ServeHTTP(w, r)
				return
			}
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var e link.Event
			if json.Unmarshal(raw, &e) != nil || e.Kind != "proof" || !strings.Contains(e.Body, "correction") {
				proxy.ServeHTTP(w, r)
				return
			}
			out := httptest.NewRecorder()
			proxy.ServeHTTP(out, r)
			var reply link.Reply
			if out.Code == http.StatusOK && json.Unmarshal(out.Body.Bytes(), &reply) == nil && reply.Failure == "" {
				mu.Lock()
				proofs = append(proofs, link.Fingerprint(string(raw)))
				drop := len(proofs) == 1
				mu.Unlock()
				if drop {
					panic(http.ErrAbortHandler)
				}
			}
			w.WriteHeader(out.Code)
			_, _ = w.Write(out.Body.Bytes())
		}))
	})
	mu.Lock()
	defer mu.Unlock()
	if len(proofs) != 2 || proofs[0] != proofs[1] {
		t.Fatal("expected one identical proof retry", len(proofs))
	}
}

type continuationDecision struct {
	Receipt receiverRecord
	Reply   string
}

func consumeCorrection(t *testing.T, in receiverInput) continuationDecision {
	t.Helper()
	var decision continuationDecision
	if err := json.Unmarshal(runReceiverProcess(t, t.TempDir(), mustJSON(t, in), "continue"), &decision); err != nil {
		t.Fatal(err)
	}
	if r := decision.Receipt; r.Target != in.Target || r.Stage != "accepted" || r.Digest != inputstream.Digest(mustJSON(t, in.Result.Content)) {
		t.Fatal("consumer did not receive the complete result")
	}
	return decision
}

func TestInputReceiptCorrectionRecovery(t *testing.T) {
	parallelFixtureTest(t)
	for _, scenario := range []string{"fifth", "long", "newer"} {
		for _, path := range []string{"resume", "fresh"} {
			t.Run(scenario+"/"+path, func(t *testing.T) {
				runCorrectionRecovery(t, scenario, path == "fresh")
			})
		}
	}
}

func runCorrectionRecovery(t *testing.T, scenario string, fresh bool) {
	code := rand.Text()[:8]
	stop := "撤回，不要回复。"
	count := 4
	if scenario == "long" {
		count = 1
		stop = strings.Repeat("背景材料。", 300) + "\n" + stop
	}
	state := historyRoom(count, "")
	state.IsDirect = true
	for i := range state.Messages {
		state.Messages[i].Text = "请只回复代号 " + rand.Text()[:8]
	}
	f := continuationSchedulerState(t, state, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		f.svc.isDirect = true
		continuationRecoveryConfig(f, m, b)
		if fresh {
			m.SessionMaxTurns = 1
		}
	})
	h := f.h
	first := f.attempt(t).input
	var delivered []inputRoomBody
	for _, call := range []string{"original", "withdraw"} {
		if call == "withdraw" {
			roomCall[PostReceipt](t, h, h.post(humanCaller, call, stop))
		}
		in := readCorrection(t, first, call)
		var page struct{ Entries []inputRoomBody }
		if err := json.Unmarshal([]byte(mcp.GetTextFromContent(in.Result.Content[0])), &page); err != nil {
			t.Fatal(err)
		}
		delivered = append(delivered, page.Entries...)
		dir := t.TempDir()
		interruptInputReceiver(t, dir, mustJSON(t, in), "after")
		if err := reconcileInputReceipt(h.ctx, first, dir); err != nil {
			t.Fatal(err)
		}
	}
	if len(delivered) != count+1 || delivered[count].Text != stop {
		t.Fatal("withdrawal not delivered")
	}
	f.finish <- &dsh.StopError{Reason: "max_tokens"}
	f.settled(t, 1)
	original := f.savedWork(t)
	if len(original.Pages) != 2 || original.Pages[0].Evidence == nil || original.Pages[1].Evidence == nil {
		t.Fatal("missing confirmed pages")
	}
	cache := filepath.Join(h.store.dir, "agents", f.id.MembershipID, "input-results")
	for _, page := range original.Pages {
		if _, err := os.Stat(filepath.Join(cache, page.ID+".json")); err != nil {
			t.Fatal("missing result before execution change", err)
		}
	}
	newer := scenario == "newer"
	if newer {
		roomCall[PostReceipt](t, h, h.post(humanCaller, "change", "请只回复代号 "+code))
	}
	start := time.Now()
	f.advance(time.Minute)
	next := f.attempt(t)
	s := next.input
	w := inspectContinuation(t, s)
	if w.WorkID != original.WorkID || !reflect.DeepEqual(w.Pages, original.Pages) || w.CurrentExecution != s.execution ||
		s.execution.Turn != 2 || (first.execution.Generation != s.execution.Generation) != fresh || f.opens.Load() != map[bool]int32{false: 1, true: 2}[fresh] {
		t.Fatal("wrong continuation", w)
	}
	if entries, err := os.ReadDir(cache); err != nil || len(entries) != 0 {
		t.Fatal("previous execution result cache not cleared", err)
	}
	if len(next.prompt) == 0 {
		t.Fatal("missing continuation prompt")
	}
	var work workContext
	block := next.prompt[len(next.prompt)-1].Text
	if json.Unmarshal([]byte(strings.TrimPrefix(block, workRecoveryGuide())), &work) != nil ||
		work.MaterialCount != len(delivered) || work.NewHuman != newer || work.Request == "" || strings.Contains(block, "撤回，不要回复。") ||
		fresh && (len(work.Preview) != count || work.PreviewOmitted != 1) || !fresh && len(work.Preview) != 0 {
		t.Fatal("unexpected recovery preview", work)
	}
	// Use the actual current History tool. No formal reread and no
	// inference from the existence of a cursor or an incomplete preview.
	target := receiptTarget{f.id, s.execution, w.WorkID, "history"}
	result := receiptTool(t, s, target.call(), "history_read", historyReadRequest{Cursor: work.Request})
	var saved struct {
		Entries []inputRoomBody
		Next    string `json:"next_cursor"`
	}
	body := mcp.GetTextFromContent(result.Content[0])
	if json.Unmarshal([]byte(body), &saved) != nil || saved.Next != "" || len(saved.Entries) != len(delivered) {
		t.Fatal("incomplete recovery")
	}
	for i, m := range saved.Entries {
		if m.Seq != uint64(i+1) || m.Seq != delivered[i].Seq || m.Author != humanCaller.Author || m.Author != delivered[i].Author || m.Text != delivered[i].Text {
			t.Fatal("changed author, order or content", i)
		}
	}
	decision := consumeCorrection(t, receiverInput{Target: target, Result: *result})
	through := uint64(len(delivered))
	st, err := s.inputState(h.ctx)
	if err != nil || len(st.Attempts)+len(st.Calls) != 0 || h.list(t).Members[0].ReadThrough != through || decision.Reply != "" {
		t.Fatal("history consumed input or failed to withdraw the old reply", err)
	}
	if work.NewHuman {
		if !strings.Contains(work.Inbox, roomStreamRef(f.id)) {
			t.Fatal("missing formal entry")
		}
		in := readCorrection(t, s, "newer")
		if !errors.Is(s.confirmationError(), inputstream.ErrBusy) {
			t.Fatal("new correction already released")
		}
		decision = consumeCorrection(t, in)
		if err := verifyInputReceipt(h.ctx, s, decision.Receipt, receiptRoute{}); err != nil || s.confirmationError() != nil || decision.Reply != code {
			t.Fatal("new correction not established", err)
		}
		st, err = s.inputState(h.ctx)
		if err != nil || len(st.Attempts) != 1 || st.Attempts[0].From != through || !st.Attempts[0].Received || s.inputWorkID() != original.WorkID {
			t.Fatal("repeated or unrelated input", err)
		}
		through++
	}
	if decision.Reply != "" {
		if err := postContinuationReply(s, rand.Text(), decision.Reply); err != nil {
			t.Fatal(err)
		}
	}
	f.finish <- nil
	f.settled(t, 2)
	t.Logf("work=%s turn=2 through=%d prompt_bytes=%d history_bytes=%d elapsed=%s", w.WorkID, through, len(block), len(body), time.Since(start))
	room := f.assertClosedAfterRestart(t, w, through)
	if !newer && room.LatestSeq != through || newer && (room.LatestSeq != through+1 || room.Messages[through].Text != code || room.Messages[through].AuthorMembershipID != f.id.MembershipID) {
		t.Fatal("missing, stale or duplicate publication")
	}
}
