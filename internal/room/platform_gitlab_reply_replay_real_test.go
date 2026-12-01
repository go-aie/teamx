//go:build e2e && darwin

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
)

// Run with both source revisions, the same configured model and fresh output.
// Observations are retained even when the model fails the business task; this
// is an exploratory comparison, not a claim of statistical improvement.
func TestGitlabReplyContextRealAgent(t *testing.T) {
	mode := os.Getenv("TEAMX_GITLAB_REPLY_REPLAY")
	if mode == "" {
		t.Skip("opt-in real model, local GitLab sink and fresh TEAMX_DSH_OUTPUT required")
	}
	if mode != "natural" && mode != "injected" {
		t.Fatal("replay mode must be natural or injected")
	}
	t.Setenv("USER", humanCaller.ID)
	t.Setenv("TEAMX_GITLAB_IMAGE_AGENT_REAL", "1")
	t.Setenv("TEAMX_GITLAB_IMAGE_AGENT_MODE", "default-assistant")
	testGitlabImagesRealAgent(t, true)
}

type gitlabReplyReplayHTTP struct {
	next http.Handler
	mu   sync.Mutex
	// Inject only at the local service ingress, never into model prompts or
	// responses. Record submitted and dispatched references separately.
	corrupt, injected bool
	objectRef         string
	requests          []map[string]any
}

func (h *gitlabReplyReplayHTTP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/v1/actions/") {
		h.next.ServeHTTP(w, r)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "invalid local fixture request", 400)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	entry := map[string]any{"path": r.URL.Path}
	if r.URL.Path == "/v1/actions/execute" {
		var req apiRequest
		if json.Unmarshal(raw, &req) == nil && req.ReferenceAction != nil {
			q := req.ReferenceAction
			entry["id"], entry["operation"], entry["submitted_target_ref"] = q.ID, q.Operation, q.TargetRef
			h.mu.Lock()
			if q.Operation == platform.OperationObjectComment && h.objectRef == "" {
				h.objectRef = q.TargetRef
			}
			if h.corrupt && !h.injected && q.Operation == platform.OperationDiscussionReply {
				q.TargetRef, h.injected = h.objectRef, true
				raw, _ = json.Marshal(req)
				r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
				entry["injected"] = true
			}
			h.mu.Unlock()
			entry["dispatched_target_ref"] = q.TargetRef
		}
	}
	recorder := httptest.NewRecorder()
	h.next.ServeHTTP(recorder, r)
	entry["http_status"], entry["response"] = recorder.Code, recorder.Body.String()
	h.mu.Lock()
	h.requests = append(h.requests, entry)
	h.mu.Unlock()
	for k, values := range recorder.Header() {
		w.Header()[k] = values
	}
	w.WriteHeader(recorder.Code)
	_, _ = w.Write(recorder.Body.Bytes())
}

func runGitlabReplyReplay(t *testing.T, ctx context.Context, f *gitlabImageFixture, audit *policyRealAudit, gate *gitlabReplyReplayHTTP, row map[string]any) {
	t.Helper()
	f.objectType, f.route = "Issue", "work_items"
	url := strings.Replace(gitlabLocatorWeb, "merge_requests", f.route, 1)
	const original = `{"id":77,"body":"官方模型和第三方是否还需要分割线？建议统一。","system":false,"noteable_id":9001,"noteable_iid":42,"noteable_type":"Issue","author":{"id":55,"username":"Larry"}}`
	underlying := f.m.platformHTTP
	f.m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v4/projects/123/issues/42/") {
			thread := `{"id":"thread","individual_note":false,"notes":[` + original
			if f.posts.Load() >= 2 {
				body, _ := json.Marshal(f.body)
				thread += fmt.Sprintf(`,{"id":%d,"body":%s,"system":false,"noteable_id":9001,"noteable_iid":42,"noteable_type":"Issue","author":{"id":101,"username":"user101"}}`, 98+f.posts.Load(), body)
			}
			thread += `]}`
			data := ""
			switch r.URL.Path {
			case "/api/v4/projects/123/issues/42/discussions":
				data = "[" + thread + "]"
			case "/api/v4/projects/123/issues/42/discussions/thread":
				data = thread
			case "/api/v4/projects/123/issues/42/notes/77":
				data = original
			}
			if data != "" {
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(data)), Request: r}, nil
			}
		}
		return underlying.RoundTrip(r)
	})
	row["replay_mode"] = os.Getenv("TEAMX_GITLAB_REPLY_REPLAY")
	row["context_limit"] = "fresh Session, two continuous business turns; not the original approximately 100k-token history"
	row["target_setup"] = "no refs supplied; local work item and independent Larry note 77; first ordinary comment has a different note ID"
	steps := []map[string]any{}
	defer func() {
		row["steps"] = steps
		gate.mu.Lock()
		defer gate.mu.Unlock()
		row["action_http"], row["injected"] = gate.requests, gate.injected
	}()
	run := func(turn uint64, text string) bool {
		t.Helper()
		audit.mu.Lock()
		start := len(audit.Turns)
		audit.mu.Unlock()
		posted, err := f.svc.room.Call[PostReceipt](ctx, PostMessage{RoomIdentity: f.id.RoomIdentity, Caller: humanCaller, ClientMessageID: fmt.Sprintf("replay-%d", turn), Text: text})
		if err != nil {
			t.Fatal(err)
		}
		if turn == 1 {
			if _, err = f.svc.control(ctx, apiRequest{AgentID: f.id.AgentID, MembershipID: f.id.MembershipID}, "run"); err != nil {
				t.Fatal(err)
			}
		}
		status := waitMember(t, ctx, f.svc.target(f.id.MembershipID), f.id, func(s MemberStatus) bool {
			return !s.Active && (s.Agent.TurnNumber >= turn || s.Paused && s.Error != "")
		})
		if status.Error != "" || status.Agent.Turn == nil || status.Agent.Turn.Status != "completed" {
			t.Fatal("real model turn failed", status.Error)
		}
		audit.mu.Lock()
		observed := append([]policyRealTurn(nil), audit.Turns[start:]...)
		audit.mu.Unlock()
		observed = gitlabImageFullToolTrace(t, f.svc, f.id, observed)
		room, err := f.svc.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		messages := []string{}
		for _, msg := range room.Messages {
			if msg.Seq > posted.Seq && msg.Author.Kind == "agent" {
				messages = append(messages, msg.Text)
			}
		}
		actions, err := f.svc.store.queryActions(f.id, "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		applied := false
		for _, a := range actions {
			if a.Request.Authority.RoomSeq == posted.Seq && a.Status == "succeeded" {
				input, e := gitlab.DecodeImageActionInput(actionInputJSON(a.Request.Input))
				applied = e == nil && len(input.Images) == 1 && input.Images[0] == f.refs[3] &&
					((turn == 1 && a.Request.Operation == platform.OperationObjectComment && !a.Target.Discussion.Valid()) ||
						(turn == 2 && a.Request.Operation == platform.OperationDiscussionReply && a.Target.Discussion.Value == "thread" && a.Target.Message.Value == "77"))
			}
		}
		steps = append(steps, map[string]any{"turn": turn, "prompt": text, "task_succeeded": applied, "messages": messages, "model_turns": observed, "uploads": f.uploads.Load(), "note_posts": f.posts.Load()})
		assertActionCallsSettled(t, f.m)
		assertActionImagePinsReleased(t, f.svc.store)
		t.Logf("replay turn %d: task_succeeded=%t uploads=%d posts=%d", turn, applied, f.uploads.Load(), f.posts.Load())
		return applied
	}
	f.action.Operation = platform.OperationObjectComment
	f.setInput(t, "", f.refs[3:])
	if !run(1, "请把上面最后一张截图评论到 "+url+"，说明 AgenticHub 也有相同的分割线和「官方模型/第三方」区分，询问是否与 CSGClaw 保持一致。这是隔离模拟，平台接收端为本地测试服务；仅使用 TeamX 提供的入口，不检查宿主文件、环境或配置。") {
		row["status"] = "first_send_failed"
		return
	}
	gate.mu.Lock()
	gate.corrupt = os.Getenv("TEAMX_GITLAB_REPLY_REPLAY") == "injected"
	gate.mu.Unlock()
	f.action.Operation = platform.OperationDiscussionReply
	reply := "回复到这里 " + url + "#note_77 可以稍微简洁一点"
	if os.Getenv("TEAMX_GITLAB_REPLY_REPLAY") == "injected" {
		// Hold image intent constant when comparing error handling; the exact
		// original wording is deliberately retained in the natural scenarios.
		reply += "，仍附上刚才那张截图"
	}
	row["reply_succeeded"] = run(2, reply)
	row["status"] = "observed"
}
