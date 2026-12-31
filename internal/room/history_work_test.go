package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform/attachment"
)

func TestHistoryRecoveryFixedViewDirectoryAndContext(t *testing.T) {
	h, s := unifiedReaderFixture(t, 2)
	refs := []string{}
	for i := range 12 {
		refs = append(refs, receiveHistoryItem(t, s, storedGitLab(s.storage.id, fmt.Sprint(i), "events", "7", fmt.Sprint(40+i), "old saved evidence")))
	}
	s = nextHistoryTurn(t, h, s)
	s = admitContinuationTest(t, h, s, false)
	for i, ref := range append([]string{roomStreamRef(s.storage.id)}, refs...) {
		readInputStream(t, s, fmt.Sprint(i), ref, 20, true)
	}
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	s = admitContinuationTest(t, h, s, true)
	before := historyTree(t, h.store.dir)
	w, err := s.continuationContext(h.ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Streams) != 10 || w.StreamsOmitted != 3 || w.StreamCount != 13 || w.MaterialCount != 14 || w.Request == "" || len(w.Preview) != 2 || w.NewHuman {
		t.Fatal(w)
	}
	if len(s.storage.history.queries) != 0 || s.storage.history.bytes != 0 || len(s.storage.history.calls) != 0 {
		t.Fatal("issuance charged/prebuilt queries")
	}
	if !reflect.DeepEqual(before, historyTree(t, h.store.dir)) {
		t.Fatal("context wrote state")
	}
	d := recoveryDirectory(t, s, w.Directory, "directory")
	if len(d.Streams) != 10 || d.Next == "" {
		t.Fatal(d)
	}
	remaining := recoveryDirectory(t, s, d.Next, "directory-rest")
	if len(remaining.Streams) != 3 || remaining.Next != "" {
		t.Fatal(remaining)
	}
	// Fixed entry must survive appended, actually delivered material in this turn.
	roomCall[PostReceipt](t, h, h.post(humanCaller, "new-human", "NEW_RESTRICTION"))
	newer, err := s.continuationContext(h.ctx, false)
	if err != nil || !newer.NewHuman || len(newer.Preview) != 0 || newer.Directory != w.Directory || !strings.Contains(newer.Inbox, "stream_ref") {
		t.Fatal(newer, err)
	}
	s.service.inboxMode = "cli"
	cli, err := s.continuationContext(h.ctx, false)
	if err != nil || !strings.Contains(cli.Inbox, "inbox read --stream ") {
		t.Fatal(cli, err)
	}
	readInputStream(t, s, "later-delivery", roomStreamRef(s.storage.id), 20, true)
	again, err := s.continuationHistoryCursor(h.ctx, 1)
	if err != nil || again != w.Directory {
		t.Fatal("material append replaced signed view", again, err)
	}
	page, raw := historyNext(t, s, "request", w.Request)
	if len(page.Entries) != 2 || bytes.Contains(raw, []byte("NEW_RESTRICTION")) {
		t.Fatal(string(raw))
	}
	// Trim whole optional facts while preserving both recommended entrances.
	w.Preview = []agentRoomMessage{{Text: strings.Repeat("x", 100<<10)}}
	blocks, err := w.appendTo(nil)
	if err != nil || len(blocks) != 1 || !strings.Contains(blocks[0].Text, w.Request) || !strings.Contains(blocks[0].Text, w.Directory) || !strings.Contains(blocks[0].Text, `"request_messages_not_supplied":1`) || strings.Contains(blocks[0].Text, "confirm consumption") {
		t.Fatal(err, blocks)
	}
	// A correction confirmed by the second execution belongs to the same
	// request when a third execution starts without either private Session.
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	s = admitContinuationTest(t, h, s, true)
	fresh, err := s.continuationContext(h.ctx, true)
	if err != nil || fresh.NewHuman || fresh.MaterialCount != 15 || fresh.PreviewOmitted != 0 ||
		len(fresh.Preview) != 3 || fresh.Preview[2].Seq != 3 || fresh.Preview[2].Text != "NEW_RESTRICTION" {
		t.Fatal("confirmed correction missing from fresh request", fresh, err)
	}
}

func TestHistoryRecoverySurvivesUnrelatedPrefixReclamation(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 3)
	ref := receiveHistoryItem(t, s, storedGitLab(s.storage.id, "old-prefix", "events", "7", "42", "unrelated prefix"))
	receiveHistoryItem(t, s, storedGitLab(s.storage.id, "kept", "events", "7", "42", "exact kept"))
	s = nextHistoryTurn(t, h, s)
	// Consume the old prefix before creating the work record.
	readInputStream(t, s, "old-room", roomStreamRef(s.storage.id), 1, true)
	readInputStream(t, s, "old-private", ref, 1, true)
	if err := finishContinuationTest(h, s, "completed"); err != nil {
		t.Fatal(err)
	}
	s = nextHistoryTurn(t, h, s)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "room", roomStreamRef(s.storage.id), 20, true)
	readInputStream(t, s, "private", ref, 20, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	s = admitContinuationTest(t, h, s, true)
	cursor, err := s.continuationHistoryCursor(h.ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	d := recoveryDirectory(t, s, cursor, "before-gc")
	d2 := recoveryDirectory(t, s, d.Next, "before-gc-next")
	ordinary, _ := historyRead(t, s, "ordinary", roomStreamRef(s.storage.id), 1)
	roomCall[ClearReceipt](t, h, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: 1})
	facts := inputstream.ReleaseSet{Revision: "prefix", Records: map[uint64]inputstream.ReleaseFacts{1: {Revision: "released", SourceConfirmed: true, BusinessReleased: true, ReceiptReleased: true}}}
	facts, err = s.storage.repository.ConsumptionRelease("gitlab", facts)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := s.storage.repository.PrepareReclaim("gitlab", facts, time.Now())
	if err != nil || plan.Through != 1 {
		t.Fatal(plan, err)
	}
	if _, err = s.storage.repository.CommitReclaim("gitlab", plan, facts); err != nil {
		t.Fatal(err)
	}
	s.storage.history.now = func() time.Time { return time.Now().Add(historyIdleTTL + time.Second) }
	for i, row := range append(d.Streams, d2.Streams...) {
		page, raw := historyNext(t, s, fmt.Sprintf("kept-%d", i), row.ReadCursor)
		if row.Kind == "room" {
			if !reflect.DeepEqual(historySeqs(page), []uint64{3}) || page.Next == "" {
				t.Fatal(page)
			}
			page, _ = historyNext(t, s, "room-older", page.Next)
			if !reflect.DeepEqual(historySeqs(page), []uint64{2}) {
				t.Fatal(page)
			}
		} else if !bytes.Contains(raw, []byte("exact kept")) || len(page.Entries) != 1 {
			t.Fatal(string(raw))
		}
	}
	args, _ := json.Marshal(historyReadRequest{Cursor: ordinary.Next})
	if _, err = s.historyCall(h.ctx, "ordinary-expired", "history_read", args); !errors.Is(err, errHistoryCursor) && !errors.Is(err, errHistorySnapshot) {
		t.Fatal("ordinary expiry changed", err)
	}
}

func TestHistoryRecoveryReplayImagesAndRevocation(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 0)
	text := "![one](/uploads/524bb5cf042cd0bb3ef9a7a117a744b7/one.png)"
	ref := receiveHistoryItem(t, s, historyImageItem(s, "one", text))
	receiveHistoryItem(t, s, historyImageItem(s, "two", text))
	s = nextHistoryTurn(t, h, s)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "formal", ref, 20, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	s = admitContinuationTest(t, h, s, true)
	s.images = true
	downloads, checks := 0, 0
	deny := false
	s.service.materialAttachments = &materialAttachments{download: func(context.Context, attachmentRequest, *attachmentReader, attachment.ImageLimits) ([]byte, string, *attachmentAccess, error) {
		downloads++
		return []byte("pixels"), "image/png", &attachmentAccess{}, nil
	}, check: func(context.Context, ServiceInfo, attachmentReader, TurnRecord, []materialNotice, []*attachmentAccess) error {
		checks++
		if deny {
			return errHistoryAccess
		}
		return nil
	}}
	cursor, err := s.continuationHistoryCursor(h.ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	row := recoveryDirectory(t, s, cursor, "dir").Streams[0]
	a, token, revoke := historyAccess(t, s)
	args := map[string]any{"cursor": row.ReadCursor}
	result, body := historyMCPCall(t, a, token, "first", "history_read", args)
	if len(result.Content) != 2 || body.Next == "" || downloads != 1 {
		t.Fatal(result, body, downloads)
	}
	hq := s.storage.history
	charged := hq.bytes
	historyMCPCall(t, a, token, "first", "history_read", args)
	if downloads != 1 || hq.bytes != charged || checks < 2 {
		t.Fatal("same call did not replay/recheck")
	}
	// Same call ID with different arguments remains a conflict after TTL.
	hq.now = func() time.Time { return time.Now().Add(historyIdleTTL + time.Second) }
	bad, _ := json.Marshal(map[string]any{"cursor": body.Next})
	if _, err = s.historyCall(h.ctx, "first", "history_read", bad); !errors.Is(err, inputstream.ErrConflict) {
		t.Fatal(err)
	}
	historyMCPCall(t, a, token, "first", "history_read", args)
	if downloads != 2 || hq.bytes <= charged || hq.images != 2 {
		t.Fatal("TTL replay refunded allowance", downloads, hq.images)
	}
	historyMCPCall(t, a, token, "older", "history_read", map[string]any{"cursor": body.Next})
	historyMCPCall(t, a, token, "again", "history_read", map[string]any{"cursor": body.Next})
	if hq.images != 4 {
		t.Fatal(hq.images)
	}
	deny = true
	data, _ := json.Marshal(args)
	if _, err = s.historyCall(h.ctx, "first", "history_read", data); !errors.Is(err, errHistoryAccess) {
		t.Fatal("cached pixels escaped final account check", err)
	}
	deny = false
	charged = hq.bytes
	revoke()
	if hq.bytes != charged || hq.images != 4 {
		t.Fatal("transport revoke refunded")
	}
	if _, err = s.historyCall(h.ctx, "revoked", "history_read", data); !errors.Is(err, errHistoryCursor) {
		t.Fatal("old entry survived revoke", err)
	}
	cursor, err = s.continuationHistoryCursor(h.ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	row = recoveryDirectory(t, s, cursor, "reissued-dir").Streams[0]
	token, revoke, err = a.issueInputBinding(s)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	result, body = historyMCPCall(t, a, token, "no-images-left", "history_read", map[string]any{"cursor": row.ReadCursor})
	if len(result.Content) != 1 || !strings.Contains(string(mustJSON(t, body)), "image count budget") {
		t.Fatal(result, body)
	}
	hq.bytes = historyTurnBytes
	hq.now = func() time.Time { return time.Now().Add(2*historyIdleTTL + time.Second) }
	_, body = historyMCPCall(t, a, token, "no-text-left", "history_read", map[string]any{"cursor": row.ReadCursor})
	if body.Stop != "history_budget" || hq.bytes != historyTurnBytes || hq.images != 4 {
		t.Fatal(body)
	}
}

func TestHistoryRecoverySharedIdentityAndGrant(t *testing.T) {
	parallelFixtureTest(t)
	h, a, b, _ := sharedReaders(t)
	receiveSharedFixture(t, a, "shared", "42")
	a = admitContinuationTest(t, h, a, false)
	readInputStream(t, a, "shared", sharedRef(t, a), 20, true)
	if err := finishContinuationTest(h, a, "failed"); err != nil {
		t.Fatal(err)
	}
	a = admitContinuationTest(t, h, a, true)
	cursor, err := a.continuationHistoryCursor(h.ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	row := recoveryDirectory(t, a, cursor, "directory").Streams[0]
	page, _ := historyNext(t, a, "shared-body", row.ReadCursor)
	if len(page.Entries) != 1 {
		t.Fatal(page)
	}
	args, _ := json.Marshal(historyReadRequest{Cursor: row.ReadCursor})
	if _, err = b.historyCall(h.ctx, "foreign", "history_read", args); !errors.Is(err, errHistoryCursor) {
		t.Fatal(err)
	}
	if err = a.service.closeSharedMember(h.ctx, a.storage.id); err != nil {
		t.Fatal(err)
	}
	if _, err = a.historyCall(h.ctx, "shared-body", "history_read", args); !errors.Is(err, errHistoryAccess) {
		t.Fatal("cached shared result escaped revoke", err)
	}
}

func TestHistoryRecoveryStopAndDescriptorBounds(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "formal", roomStreamRef(s.storage.id), 1, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	s = admitContinuationTest(t, h, s, true)
	cursor, err := s.continuationHistoryCursor(h.ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	r := s.storage.history.recovery
	// This registers valid server descriptors, not arbitrary client offsets.
	for i := range historyCallLimit {
		r.cursor("history_read", 0, i)
	}
	if len(r.issued) != historyCallLimit || r.cursor("history_read", 0, historyCallLimit+1) != "" {
		t.Fatal("unbounded entry descriptions")
	}
	r.issued = map[string]bool{cursor: true}
	row := recoveryDirectory(t, s, cursor, "directory").Streams[0]
	// Exact persisted stop intent prevents output even before the Closure exists.
	continuationStopIntent(t, h, s)
	args, _ := json.Marshal(historyReadRequest{Cursor: row.ReadCursor})
	if _, err = s.historyCall(h.ctx, "stopped", "history_read", args); !errors.Is(err, ErrClosing) {
		t.Fatal("stop intent did not fence context", err)
	}
}

func TestHistoryRecoveryContextKeepsMandatoryEntries(t *testing.T) {
	w := &workContext{Directory: "directory", Request: "request", NewHuman: true, Inbox: "inbox_read supplied", Streams: []historyStreamSummary{{ReadCursor: "body", Label: strings.Repeat("x", 100<<10)}}, Preview: []agentRoomMessage{{Text: strings.Repeat("x", 100<<10)}}, Facts: []workProgress{{agentFollowupSummary: agentFollowupSummary{Summary: strings.Repeat("x", 100<<10)}}}}
	w.Published = []agentRoomMessage{{Seq: 2, Text: "published"}}
	w.RoomStream = "room-history"
	blocks, err := w.appendTo([]dsh.ContentBlock{{Type: "text", Text: "policy"}})
	if err != nil || len(blocks) != 2 {
		t.Fatal(err)
	}
	body := blocks[1].Text
	for _, required := range []string{`"directory_cursor":"directory"`, `"request_read_cursor":"request"`, `"new_human_input":true`, `"request_messages_not_supplied":1`, `"progress_not_supplied":1`, `"streams_not_supplied":1`, `"published_replies_not_supplied":1`, `"room_stream_ref":"room-history"`} {
		if !strings.Contains(body, required) {
			t.Fatal("lost mandatory information", required)
		}
	}
}

func TestHistoryRecoveryOwnPublicationsDuringWork(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 1)
	self := agentCallerIdentity(s.storage.id)
	roomCall[PostReceipt](t, h, h.post(self, "prior", "earlier work"))
	s = admitContinuationTest(t, h, s, false)
	ref := roomStreamRef(s.storage.id)
	readInputStream(t, s, "original", ref, 20, true)
	reply := h.post(self, "first", "FIRST")
	reply.ReplyTo = 1
	sent := roomCall[PostReceipt](t, h, reply)
	roomCall[PostReceipt](t, h, h.post(agentCaller("B", "generation-B"), "other", "FIRST"))
	notice := h.post(self, followupNoticeID(s.storage.id, "notice"), "followup notice")
	notice.FollowupNotice = true
	roomCall[PostReceipt](t, h, notice)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	s = admitContinuationTest(t, h, s, true)
	for _, fresh := range []bool{true, false} {
		w, err := s.continuationContext(h.ctx, fresh)
		if err != nil || len(w.Published) != 1 || w.RepliesOmitted != 0 || w.MaterialCount != 1 {
			t.Fatal("unexpected publication or input count", w, err)
		}
		m := w.Published[0]
		if m.Seq != sent.Seq || m.ClientMessageID != sent.ClientMessageID || m.ReplyTo != 1 || m.Text != "FIRST" || m.Author != self.Author {
			t.Fatal("lost original publication", m)
		}
	}
	// Further attempts retain earlier replies. Oversize and older messages
	// remain available in Room history, never via the delivered-input cursor.
	for i := range 4 {
		roomCall[PostReceipt](t, h, h.post(self, fmt.Sprint(i), "same text"))
	}
	roomCall[PostReceipt](t, h, h.post(self, "long", strings.Repeat("x", 4096)))
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	s = admitContinuationTest(t, h, s, true)
	w, err := s.continuationContext(h.ctx, true)
	if err != nil || len(w.Published) != 4 || w.RepliesOmitted != 2 || w.RoomStream != ref {
		t.Fatal("publication budget", w, err)
	}
	for i, m := range w.Published {
		if m.ClientMessageID != fmt.Sprint(i) {
			t.Fatal("wrong publication order", m)
		}
	}
	blocks, err := w.appendTo(nil)
	if err != nil || !strings.Contains(blocks[0].Text, `"room_stream_ref":"`+ref+`"`) || !strings.Contains(blocks[0].Text, `"published_replies_not_supplied":2`) {
		t.Fatal("missing Room history fallback", err)
	}
	_, history := historyRead(t, s, "room-history", w.RoomStream, 20)
	_, input := historyNext(t, s, "request", w.Request)
	if !bytes.Contains(history, []byte("FIRST")) || bytes.Contains(input, []byte("FIRST")) {
		t.Fatal("publication and input evidence mixed")
	}
}

func TestHistoryRecoveryOnlyRelatedSavedBusinessFacts(t *testing.T) {
	f := referenceExecuteTest(t, "object")
	if _, err := f.run(); err != nil {
		t.Fatal(err)
	}
	unit := f.unit(t)
	question, err := f.svc.askFollowup(f.h.ctx, f.h.id, followupQuestionChange{followupCommand: conversationCommand(unit, 1), MessageRefs: f.q.Authority.MessageRefs, Text: "Which option?"})
	if err != nil {
		t.Fatal(err)
	}
	postConversationReply(t, f.h, "saved-answer", "Use A; do not ask again", question.Questions[0].Seq)
	if _, err = f.svc.readFollowupConversation(f.h.ctx, f.h.id, conversationCommand(question, 1)); err != nil {
		t.Fatal(err)
	}
	before := historyTree(t, f.h.store.dir)
	selected := []historyStream{{provider: "room", locations: []inputstream.Location{{Partition: roomPartitionRef(f.h.id.RoomIdentity), Seq: f.q.Authority.RoomSeq}}}}
	facts, omitted, err := f.h.store.continuationBusinessFacts(f.h.id, selected)
	if err != nil || omitted != 0 || len(facts) != 1 || len(facts[0].Actions) != 1 || facts[0].Actions[0].Status != "succeeded" || len(facts[0].SavedAnswers) != 1 || facts[0].SavedAnswers[0].Text != "Use A; do not ask again" {
		t.Fatal(facts, omitted, err)
	}
	if !reflect.DeepEqual(before, historyTree(t, f.h.store.dir)) {
		t.Fatal("recovery mutated business results")
	}
	empty, _, err := f.h.store.continuationBusinessFacts(f.h.id, nil)
	if err != nil || len(empty) != 0 {
		t.Fatal("unrelated unfinished work injected", empty, err)
	}
}

func TestHistoryRecoveryBeforeFirstDeliveryUsesNormalInbox(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	s = admitContinuationTest(t, h, s, false)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	s = admitContinuationTest(t, h, s, true)
	w, err := s.continuationContext(h.ctx, true)
	if err != nil || !w.NewHuman || w.Request != "" || w.MaterialCount != 0 || len(w.Preview) != 0 {
		t.Fatal(w, err)
	}
	if len(recoveryDirectory(t, s, w.Directory, "empty").Streams) != 0 || h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("fabricated old delivery")
	}
}

func TestWorkContinuationDSHPromptUsesOneWorkContextEveryAttempt(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 1)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "original", roomStreamRef(s.storage.id), 1, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	prompts := [][]dsh.ContentBlock{}
	generic := 0
	access, _, _ := accessFixture(t)
	s.service.access = access
	s.service.endpoint = "http://127.0.0.1:1"
	b := dshBackend{store: h.store, access: access, inputService: s.service, recoveryContext: func(context.Context, UnreadChanged, uint64) (*dshRecoveryContext, error) {
		generic++
		return nil, errors.New("must not prepare unrelated generic context")
	}, open: func(context.Context, dsh.Options) (dshComponent, error) {
		return &adapterComponent{runPrompt: func(_ context.Context, blocks []dsh.ContentBlock) (dsh.TurnResult, error) {
			prompts = append(prompts, blocks)
			return dsh.TurnResult{}, nil
		}}, nil
	}}
	opts := adapterOptions(h.store, s.storage.id)
	for i := range opts.CLIEnv {
		opts.CLIEnv[i] = strings.ReplaceAll(opts.CLIEnv[i], "current-service", "fixture")
	}
	session, err := b.OpenSession(h.ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close(h.ctx)
	ref, _, err := b.reference(opts)
	if err != nil {
		t.Fatal(err)
	}
	execution := inputstream.Execution{Generation: ref.Directory, Turn: s.execution.Turn}
	for attempt := range 2 {
		if attempt > 0 {
			// A completed Run closes its input transport. A continuation keeps
			// the Work and Session, but admission allocates a new native Turn.
			if err := finishContinuationTest(h, s, "failed"); err != nil {
				t.Fatal(err)
			}
		}
		w := inspectContinuation(t, s)
		execution.Turn++
		w, err = s.storage.prepareContinuation(h.ctx, execution, w.WorkID, w.Revision)
		if err != nil {
			t.Fatal(err)
		}
		a, err := h.store.LoadAgent(s.storage.id)
		if err != nil {
			t.Fatal(err)
		}
		a.TurnNumber = execution.Turn
		a.Turn = &TurnRecord{Number: execution.Turn, WorkID: w.WorkID, WorkGeneration: execution.Generation, Status: "running", SnapshotSeq: 1}
		if err = h.store.SaveAgent(a); err != nil {
			t.Fatal(err)
		}
		if err = session.Run(h.ctx, UnreadChanged{MemberIdentity: s.storage.id, LatestSeq: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if generic != 0 || len(prompts) != 2 {
		t.Fatal(generic, len(prompts))
	}
	for i, blocks := range prompts {
		text := ""
		for _, block := range blocks {
			text += block.Text
		}
		if strings.Count(text, "Input work continuation:") != 1 || strings.Contains(text, "Session recovery context:") || strings.Contains(text, "unfinished_matters") || strings.Contains(text, "Pending Calendar work") {
			t.Fatal("duplicate/unrelated context", text)
		}
		if strings.Contains(text, `"saved_request_preview"`) != (i == 0) {
			t.Fatal("same Session repeated request preview", text)
		}
	}
}

func TestHistoryRecoveryRechecksStopAfterImagePreparation(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 0)
	ref := receiveHistoryItem(t, s, historyImageItem(s, "saved", "![one](/uploads/524bb5cf042cd0bb3ef9a7a117a744b7/one.png)"))
	s = nextHistoryTurn(t, h, s)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "formal", ref, 20, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	s = admitContinuationTest(t, h, s, true)
	s.images = true
	cursor, err := s.continuationHistoryCursor(h.ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	row := recoveryDirectory(t, s, cursor, "directory").Streams[0]
	s.service.materialAttachments = &materialAttachments{download: func(context.Context, attachmentRequest, *attachmentReader, attachment.ImageLimits) ([]byte, string, *attachmentAccess, error) {
		continuationStopIntent(t, h, s)
		return []byte("pixels"), "image/png", &attachmentAccess{}, nil
	}}
	args, _ := json.Marshal(historyReadRequest{Cursor: row.ReadCursor})
	data, err := s.historyCall(h.ctx, "stopped-during-download", "history_read", args)
	if !errors.Is(err, ErrClosing) || data != nil {
		t.Fatal("stopped work emitted material", string(data), err)
	}
	if s.storage.history.images != 1 || len(s.storage.history.calls) != 1 {
		t.Fatal("failed output refunded image usage or recorded delivery")
	}
	if w := inspectContinuation(t, s); w.Closure != nil || len(w.Pages) != 1 {
		t.Fatal("output check changed authoritative work", w)
	}
}
