package room

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestInputBusinessProjectionConservesEvidence(t *testing.T) {
	v := inputPageContent{remaining: 3, notifications: []inputStreamNotificationEntry{{Item: notification.View{Content: notification.Content{Text: "Do not comment; request cancelled; existing answer ANSWER_SAVED", Structured: true, Sender: &notification.Participant{Name: "saved author", ID: platform.ExternalID{Namespace: "native:private", Value: "author-1"}}, Deleted: true, Truncated: true, MetadataTruncated: true, ContextOnly: true, Action: "revoked", Attachments: []notification.Attachment{{Type: "image", Reference: "attachment.png", Status: "missing"}}}, Provider: "platform", Channel: "todos", Instance: "https://private.example", CreatedAt: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC), ReplyTo: platform.ExternalID{Namespace: "private:coordinate", Value: "parent-1"}}, Source: inputStreamSource{Ref: "src_stable", Version: 7, Status: "mismatch", Reason: "Saved source evidence differs; inspect source_ref", EvidenceSource: "private-internal"}}}, followups: []agentFollowupSummary{{Ref: "unit_stable", Status: "waiting", Summary: "already answered", Questions: []followupQuestionSummary{{Ref: "question", Text: "saved question"}}, Actions: []referenceActionSummary{{ID: "action_stable", Status: "unknown"}}}}, images: []streamImageCoverage{{Source: "src_stable", Status: "omitted", Reason: "image budget"}}}
	b, err := json.Marshal(projectInputBody(v))
	if err != nil {
		t.Fatal(err)
	}
	for _, fact := range []string{"ANSWER_SAVED", "request cancelled", "saved author", "author-1", "2026-11-18", "src_stable", "parent-1", "revoked", "unknown", "action_stable", "image budget", "truncated", "context_only", "todo", "evidence_note"} {
		if !bytes.Contains(b, []byte(fact)) {
			t.Fatal("lost business fact", fact, string(b))
		}
	}
	for _, internal := range []string{"private:coordinate", "native:private", "private.example", "private-internal", "source_version", "structured", "namespace", `"stream"`, `"item"`, `"source"`} {
		if bytes.Contains(b, []byte(internal)) {
			t.Fatal("internal leaked", internal, string(b))
		}
	}
	room := projectInputBody(inputPageContent{room: true, roomEntries: []agentRoomMessage{{Seq: 12, Author: Author{Kind: "human", ID: "user"}, Text: "result", Event: &agentRoomEvent{Kind: "user_selection", Source: 4, Result: "operation/result"}, Source: &agentRoomSource{Provider: "lark", Label: "external conversation"}}}, images: []streamImageCoverage{{Source: "Room #12", SharedSource: "Room #9", Status: "supplied"}}})
	b, _ = json.Marshal(room)
	for _, fact := range []string{"user_selection", "operation/result", "external conversation", "room_seq", "shared_room_seq"} {
		if !bytes.Contains(b, []byte(fact)) {
			t.Fatal(fact, string(b))
		}
	}
	if bytes.Contains(b, []byte("Room #")) {
		t.Fatal("duplicate image coordinate", string(b))
	}
}

func TestInputReceiptCanonicalDigestMatchesRuntime(t *testing.T) {
	data := []byte("{\"remaining_entries\":0,\"entries\":[{\"text\":\"<tag>&     中文\",\"seq\":7}]}")
	digest, err := inputBodyDigest(data)
	if err != nil || digest != "945f363f724118ed6539f230e703d4fb58575c164d461ed400df14ad6380e62b" {
		t.Fatal(digest, err)
	}
}

// The receiver verifies the JSON values. A remote transfer additionally
// binds the exact delivered bytes and the exact cached envelope.
func TestInputPageEncodingReplayAndTransfer(t *testing.T) {
	const legacy = `{"entries":[{"author":{"id":"user","kind":"human"},"created_at":"2026-10-31T01:00:00Z","seq":1,"text":"\u003cx\u003e\u0026撤回"}],"remaining_entries":0}`
	current := strings.Replace(legacy, `\u003cx\u003e\u0026`, "<x>&", 1)
	digest, err := inputBodyDigest([]byte(legacy))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"legacy", "current"} {
		t.Run(name, func(t *testing.T) {
			h, s := newUnifiedReaderFixture(t, historyRoom(1, "<x>&撤回"), 10*time.Second)
			id := s.storage.id
			q := inputstream.StreamReadRequest{Stream: roomStreamRef(id)}
			s.rememberDirectory(inputstream.Directory{Streams: []inputstream.StreamSummary{{Ref: q.Stream}}})
			want, other := current, legacy
			render := s.renderInputPage
			if name == "legacy" {
				want, other = legacy, current
				render = func(inputstream.ReadAttempt, inputPageContent) (json.RawMessage, error) {
					return json.RawMessage(legacy), nil
				}
			}
			for _, fn := range []inputPageRenderer{render, s.renderInputPage} {
				res, _, release, err := s.readBoundStream(h.ctx, "read", q, fn, roomTextPageBytes)
				if release != nil {
					release()
				}
				if err != nil || mcp.GetTextFromContent(res.Content[0]) != want {
					t.Fatal("page changed", err, res)
				}
			}
			st, err := s.inputState(h.ctx)
			if err != nil || len(st.Attempts) != 1 {
				t.Fatal("page replaced", err)
			}
			a := st.Attempts[0]
			saved, err := s.inputResult(h.ctx, a.ID)
			if err != nil || string(saved) != `{"body":`+want+`}` || inputstream.Digest(saved) != a.ResultDigest {
				t.Fatal("cache changed", err, string(saved))
			}
			if got, ok := savedTextDigest(saved); !ok || got != digest {
				t.Fatal("recovery digest changed")
			}
			if err := s.receiveGroupBodies(h.ctx, "read", []string{digest}); err != nil {
				t.Fatal(err)
			}
			room, err := h.store.LoadRoom()
			if err != nil || room.Members[0].ReadThrough != 1 {
				t.Fatal("missing confirmation", err)
			}
			page := workContinuationPage{Snapshot: a.Snapshot, Through: a.Through, Locations: a.Entries, Evidence: &workPageEvidence{Proof: a.Proof(), ResultDigest: a.ResultDigest}}
			if _, err := s.service.confirmedRoomMessages(room, id, page, true, link.Fingerprint(want)); err != nil {
				t.Fatal(err)
			}
			if _, err := s.service.confirmedRoomMessages(room, id, page, true, link.Fingerprint(other)); err == nil {
				t.Fatal("accepted mixed encodings")
			}
		})
	}
}

// The withdrawal must arrive on the second Call. An interrupted execution
// keeps its first receipt and may not fold a later arrival into this batch.
func TestRoomTextPageBudgetAndContinuation(t *testing.T) {
	parallelFixtureTest(t)
	room := historyRoom(5, strings.Repeat("x", 14000))
	room.Messages[2].Text = "撤回，不要回复。"
	h, s := newUnifiedReaderFixture(t, room, 10*time.Second)
	s = admitContinuationTest(t, h, s, false)
	id := s.storage.id
	q := inputstream.StreamReadRequest{Stream: roomStreamRef(id), Limit: 20}
	exact, err := s.renderInputPage(inputstream.ReadAttempt{Stream: q.Stream}, s.service.roomInputContent(room, id, room.Messages[:2], 3))
	if err != nil {
		t.Fatal(err)
	}
	smaller, err := s.peekRoom(h.ctx, nil, q.Limit)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.fitRoomText(room, &smaller, len(exact)-1); err != nil || len(smaller.Messages) != 1 || smaller.ScannedThrough != 1 || smaller.Remaining != 19 {
		t.Fatal("one byte below the two-entry boundary", err)
	}
	seen := 0
	for i, want := range []int{3, 1, 0} {
		call := []string{"first", "second", "last"}[i]
		r, _, release, err := s.readBoundStream(h.ctx, call, q, s.renderInputPage, len(exact))
		if release != nil {
			release()
		}
		if err != nil {
			t.Fatal(err)
		}
		raw := mcp.GetTextFromContent(r.Content[0])
		var got struct {
			Entries []struct {
				Seq  uint64
				Text string
			}
			Remaining int `json:"remaining_entries"`
		}
		if len(raw) > len(exact) || i == 0 && raw != string(exact) || json.Unmarshal([]byte(raw), &got) != nil || got.Remaining != want || len(got.Entries) != len(room.Messages)-seen-want {
			t.Fatal("wrong page", i, len(raw), got.Remaining)
		}
		if h.list(t).Members[0].ReadThrough != uint64(seen) {
			t.Fatal("advanced before receipt")
		}
		for _, e := range got.Entries {
			if e.Seq != room.Messages[seen].Seq || e.Text != room.Messages[seen].Text {
				t.Fatal("changed or skipped entry", seen)
			}
			seen++
		}
		digest, err := inputBodyDigest([]byte(raw))
		if err != nil || s.receiveGroupBodies(h.ctx, call, []string{digest}) != nil || h.list(t).Members[0].ReadThrough != uint64(seen) {
			t.Fatal("wrong receipt", call, err)
		}
		if i == 0 {
			if err := finishContinuationTest(h, s, "failed"); err != nil {
				t.Fatal(err)
			}
			roomCall[PostReceipt](t, h, h.post(humanCaller, "arrival", "new input"))
			s = admitContinuationTest(t, h, s, true)
		}
	}
	if next := readInputStream(t, s, "new", q.Stream, 0, true); len(next.Entries) != 1 || next.Remaining != 0 || h.list(t).Members[0].ReadThrough != 6 {
		t.Fatal("lost later arrival")
	}
}

func TestRoomOversizedMessageStopsBeforeHandoff(t *testing.T) {
	parallelFixtureTest(t)
	room := historyRoom(3, "ordinary")
	room.Messages[1].Text = strings.Repeat("\x01", maxTextBytes)
	h, s := newUnifiedReaderFixture(t, room, 10*time.Second)
	ref := roomStreamRef(s.storage.id)
	if v := readInputStream(t, s, "first", ref, 0, true); len(v.Entries) != 1 || v.Remaining != 2 {
		t.Fatal("expected only the fitting prefix")
	}
	for _, call := range []string{"oversized", "retry"} {
		r, confirm, release, err := s.readBoundStream(h.ctx, call, inputstream.StreamReadRequest{Stream: ref, Limit: 1}, s.renderInputPage, 64)
		if release != nil {
			release()
		}
		if err == nil || r != nil || confirm != nil || !strings.Contains(err.Error(), "room_message_too_large") || !strings.Contains(err.Error(), "Room #2") {
			t.Fatal("bad rejection", err)
		}
		if err := s.receiveCall(h.ctx, call); err == nil {
			t.Fatal("accepted receipt for a rejected read")
		}
		if err := s.receiveGroupBodies(h.ctx, call, nil); err != nil {
			t.Fatal(err)
		}
	}
	st, err := s.inputState(h.ctx)
	if err != nil || len(st.Attempts) != 1 || !st.Attempts[0].Received || h.list(t).Members[0].ReadThrough != 1 || len(inspectContinuation(t, s).Pages) != 1 || s.finishDelivery() == nil {
		t.Fatal("unread or work boundary lost", err)
	}
}

func TestRoomReplyWaitsForCompleteInput(t *testing.T) {
	parallelFixtureTest(t)
	h, s := newUnifiedReaderFixture(t, historyRoom(3, strings.Repeat("x", 14000)), 10*time.Second)
	id := s.storage.id
	ref := roomStreamRef(id)
	caller := agentCallerIdentity(id)
	h.store.mcpOperations.inboxes = map[MemberIdentity]*mcpInboxSession{id: {service: s.service, id: id, input: s}}
	post := func(key string) (PostReceipt, error) {
		msg := h.post(caller, key, "reply")
		msg.localInput = s.service.localReplyInput(caller)
		return h.addr.Call[PostReceipt](h.ctx, msg)
	}
	blocked := func() {
		t.Helper()
		if _, err := post("blocked"); err == nil || !strings.Contains(err.Error(), "room_input_pending") {
			t.Fatal("published with unread input", err)
		}
	}
	readInputStream(t, s, "first", ref, 0, true)
	blocked()
	readInputStream(t, s, "rest", ref, 0, true)
	sent, err := post("original")
	if err != nil || sent.Seq != 4 {
		t.Fatal("reply after last page", sent, err)
	}
	roomCall[PostReceipt](t, h, h.post(humanCaller, "supplement", "撤回"))
	blocked()
	if retry, err := post("original"); err != nil || retry != sent {
		t.Fatal("retry lost original receipt", retry, err)
	}
}

func TestRoomRejectsMismatchedRenderedPage(t *testing.T) {
	parallelFixtureTest(t)
	h, s := unifiedReaderFixture(t, 2)
	q := inputstream.StreamReadRequest{Stream: roomStreamRef(s.storage.id), Limit: 1}
	for _, change := range []string{"remaining", "sequence", "text"} {
		render := func(a inputstream.ReadAttempt, p inputPageContent) (json.RawMessage, error) {
			switch change {
			case "remaining":
				p.remaining = 0
			case "sequence":
				p.roomEntries[0].Seq++
			case "text":
				p.roomEntries[0].Text = "shortened"
			}
			return s.renderInputPage(a, p)
		}
		r, _, release, err := s.readBoundStream(h.ctx, change, q, render, roomTextPageBytes)
		if release != nil {
			release()
		}
		if err == nil || r != nil {
			t.Fatal("handed off mismatched page", change)
		}
	}
	if v := readInputStream(t, s, "retry", q.Stream, 0, true); len(v.Entries) != 2 || v.Remaining != 0 {
		t.Fatal("lost input after failed preparation")
	}
}

// The saved prefix, not the number of calls or the latest Room sequence,
// selects the next range. Reopen both stores between two verified pieces.
func TestRoomTextSegmentsRequireOrderedReceipts(t *testing.T) {
	parallelFixtureTest(t)
	room := historyRoom(2, "next")
	prefix := strings.Repeat("\x01", 30) + "撤"
	room.Messages[0].Text = prefix + "回，不要回复。" + strings.Repeat("🌍\u2028\x02", 8)
	h, s := newUnifiedReaderFixture(t, room, 10*time.Second)
	id := s.storage.id
	q := inputstream.StreamReadRequest{Stream: roomStreamRef(id), Limit: 1}
	first := s.service.roomInputContent(room, id, room.Messages[:1], 2)
	first.roomEntries[0].Text = prefix
	first.part = &roomTextPart{Number: 1}
	raw, err := s.renderInputPage(inputstream.ReadAttempt{Stream: q.Stream}, first)
	if err != nil {
		t.Fatal(err)
	}
	budget := len(raw) + 1 // One byte into the next three-byte character.
	read := func(call string) string {
		t.Helper()
		r, _, release, err := s.readBoundStream(h.ctx, call, q, s.renderInputPage, budget)
		if release != nil {
			release()
		}
		if err != nil {
			t.Fatal(err)
		}
		return mcp.GetTextFromContent(r.Content[0])
	}
	var combined string
	for i, call := range []string{"first", "last"} {
		body := read(call)
		var got struct {
			Entries   []inputRoomBody
			Remaining int `json:"remaining_entries"`
		}
		if len(body) > budget || json.Unmarshal([]byte(body), &got) != nil || len(got.Entries) != 1 || got.Remaining != 2-i {
			t.Fatal("wrong segment page", i, got.Remaining)
		}
		m := got.Entries[0]
		if m.Seq != 1 || m.Part == nil || m.Part.Number != i+1 || m.Part.Final != (i == 1) || i == 0 && m.Text != prefix {
			t.Fatal("wrong segment", i, m.Part)
		}
		combined += m.Text
		digest, err := inputBodyDigest([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if s.receiveGroupBodies(h.ctx, call, []string{inputstream.Digest([]byte("file preview"))}) == nil || read(call+"-retry") != body || h.list(t).Members[0].ReadThrough != 0 {
			t.Fatal("missing receipt did not preserve the exact page")
		}
		if i == 1 {
			state, err := s.inputState(h.ctx)
			if err != nil {
				t.Fatal(err)
			}
			a := state.Attempts[len(state.Attempts)-1]
			for _, change := range []func(*inputstream.TextSegment){
				func(p *inputstream.TextSegment) { p.Start++ },
				func(p *inputstream.TextSegment) { p.Start-- },
				func(p *inputstream.TextSegment) { p.Number++ },
				func(p *inputstream.TextSegment) { p.Previous = "other" },
				func(p *inputstream.TextSegment) { p.Digest = digest },
			} {
				bad := a
				part := *a.Segment
				change(&part)
				bad.Segment = &part
				roomError[ReadConfirmation](t, h, ConfirmInputRead{MemberIdentity: id, Attempt: bad}, ErrConflict)
			}
		}
		for range 2 {
			if err := s.receiveGroupBodies(h.ctx, call, []string{digest}); err != nil || h.list(t).Members[0].ReadThrough != uint64(i) {
				t.Fatal("wrong receipt", i, err)
			}
		}
		if i == 0 {
			roomCall[PostReceipt](t, h, h.post(humanCaller, "later", "later input"))
			validate := s.validate
			s = reopenContinuation(t, h, s)
			s, err = newInputSession(h.ctx, s.service, s.storage, s.execution.Generation, s.execution.Turn, false, validate)
			if err != nil {
				t.Fatal(err)
			}
			if read(call) != body {
				t.Fatal("changed replay after restart")
			}
		}
	}
	if combined != room.Messages[0].Text {
		t.Fatal("original not recovered")
	}
	if v := readInputStream(t, s, "next", q.Stream, 0, true); len(v.Entries) != 1 || v.Remaining != 0 || h.list(t).Members[0].ReadThrough != 2 {
		t.Fatal("snapshot changed")
	}
	if v := readInputStream(t, s, "later", q.Stream, 0, true); len(v.Entries) != 1 || v.Remaining != 0 || h.list(t).Members[0].ReadThrough != 3 {
		t.Fatal("lost later input")
	}
}

func TestRoomPartialMessageCannotAuthorizeReplacementSession(t *testing.T) {
	parallelFixtureTest(t)
	h, s := newUnifiedReaderFixture(t, historyRoom(1, strings.Repeat("\x01", 7000)), 10*time.Second)
	s = admitContinuationTest(t, h, s, false)
	stream := roomStreamRef(s.storage.id)
	if v := readInputStream(t, s, "first", stream, 0, true); v.Remaining != 1 {
		t.Fatal("incomplete message is not pending")
	}
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	if h.store.continuationStatus(s.storage.id).confirmedRoomEnd {
		t.Fatal("partial message authorized work")
	}
	s = admitContinuationTest(t, h, s, true)
	w, err := s.continuationContext(h.ctx, true)
	if err != nil || w == nil || !w.NewHuman || w.MaterialCount != 0 || w.Request != "" || len(w.Preview) != 0 {
		t.Fatal("partial message appeared as delivered", w, err)
	}
	r, _, release, err := s.readBoundStream(h.ctx, "replacement", inputstream.StreamReadRequest{Stream: stream}, s.renderInputPage, roomTextPageBytes)
	if release != nil {
		release()
	}
	if err == nil || !strings.Contains(err.Error(), "room_segment_unavailable") || r != nil || h.list(t).Members[0].ReadThrough != 0 || s.finishDelivery() == nil {
		t.Fatal("released a suffix without its prefix", err)
	}
}
