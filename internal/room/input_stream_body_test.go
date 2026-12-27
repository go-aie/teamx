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
				res, _, release, err := s.readBoundStream(h.ctx, "read", q, fn)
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
