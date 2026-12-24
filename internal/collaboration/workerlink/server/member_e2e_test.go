//go:build e2e

package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func memberGrant(t *testing.T) (*Proxy, string, string, link.Job) {
	t.Helper()
	b := agent.ExecutionBinding{UserID: "owner", SpaceID: "space", MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "dm", RoomInstance: "one"}, AgentID: "A", MembershipID: "member"}, Generation: "g"}
	scope := link.Scope{Account: b.UserID, Space: b.SpaceID, Execution: true, Member: link.MemberKey(b)}
	p, err := Open(filepath.Join(t.TempDir(), "grant.json"), scope)
	if err != nil {
		t.Fatal(err)
	}
	key, session := rand.Text(), rand.Text()
	if err := p.Allow(link.Fingerprint(key)); err != nil {
		t.Fatal(err)
	}
	job := link.Job{ID: rand.Text(), Member: scope.Member, Binding: b, Call: rand.Text(), Instructions: "DM"}
	return p, key, session, job
}

// Both calls are valid for the same member. Neither has read a page.
// Cancel before claim and verify that only the winner was ever reserved.
func TestMemberLastSlot(t *testing.T) {
	p, key, session, job := memberGrant(t)
	device := link.Fingerprint(key)
	h := link.Hello{Protocol: link.Protocol, Scope: p.current.Scope, Host: "device", OS: "darwin", Arch: "arm64", Adapter: "codex/v1", Capability: link.MemberCapability, MaxWorkers: 1}
	s, code := p.handle(t.Context(), device, "connect", link.Request{Session: session, Hello: &h})
	if code != 200 {
		t.Fatal(code)
	}
	if _, code := p.handle(t.Context(), device, "report", link.Request{Session: session, Revision: s.Revision, Report: &link.Report{Agent: "codex", Version: "0.179.0"}}); code != 200 {
		t.Fatal(code)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	peer := job
	peer.ID, peer.Call = rand.Text(), rand.Text()
	type result struct {
		id  string
		err error
	}
	done := make(chan result, 2)
	gate := make(chan struct{})
	for _, j := range []link.Job{job, peer} {
		go func() {
			<-gate
			_, err := p.Run(ctx, device, j, nil)
			done <- result{j.ID, err}
		}()
	}
	close(gate)
	lost := <-done
	if lost.id == job.ID {
		job = peer
	}
	state, code := p.handle(ctx, device, "sync", link.Request{Session: session, Hello: &h})
	if !errors.Is(lost.err, link.ErrAuthorization) || code != 200 || len(state.Turns) != 1 || state.Turns[0] != (link.Turn{ID: job.ID, Request: link.Digest(job)}) || p.Status().Capacity != 0 {
		t.Fatal("expected one reserved request", lost.err, code)
	}
	cancel()
	if won := <-done; won.id != job.ID || !errors.Is(won.err, context.Canceled) {
		t.Fatal("lost winner", won.err)
	}
	if v := p.Status(); !v.Completed(job.ID, "") || v.Completed(lost.id, "") || v.Pending(lost.id) || v.Capacity != 1 {
		t.Fatal("unclaimed cancellation did not return exactly one slot")
	}
}

// Change authority after the handler accepted the call but before the
// Proxy releases its reply. Cancellation must not erase a committed send.
func TestMemberReplyAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name, kind, tool string
		revoke           bool
	}{
		{"revoke page", "page", "", true}, {"revoke proof", "proof", "", true},
		{"revoke history", "cli", "history_read", true}, {"revoke after publish", "cli", "send", true},
		{"cancel proof", "proof", "", false}, {"cancel after publish", "cli", "send", false},
		{"cancel history", "cli", "history_read", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := tc.kind
			p, key, session, job := memberGrant(t)
			scope := p.current.Scope
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			op := &operation{ctx: ctx, cancel: func(error) { cancel() }, session: session, job: job, receipts: map[string]receipt{}}
			op.handle = func(context.Context, link.Event) (link.Reply, error) {
				calls++
				if !tc.revoke {
					cancel()
				} else if err := p.Revoke(); err != nil {
					t.Fatal(err)
				}
				if kind == "page" {
					return link.Reply{Page: &agent.PageContent{Body: "private"}}, nil
				}
				if tc.tool == "send" {
					return link.Reply{Output: "published"}, nil
				}
				if kind == "cli" {
					return link.Reply{Output: "private"}, nil
				}
				return link.Reply{}, nil
			}
			p.current.Session = session
			p.current.setTurn(job.ID, turn{Claimed: true, Request: link.Digest(job)})
			p.lastSync = time.Now()
			p.work[job.ID] = op
			event := link.Event{Operation: job.ID, ID: rand.Text(), Kind: kind, Call: job.Call}
			if kind == "proof" {
				event.Body = "private"
			}
			if kind == "cli" {
				event.Args = []string{tc.tool}
				event.Input = "private"
			}
			request := func(e link.Event) *httptest.ResponseRecorder {
				data, err := json.Marshal(e)
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest("POST", "https://worker"+link.Prefix+"operation", bytes.NewReader(data))
				req.Header.Set("Authorization", "Bearer "+key)
				req.Header.Set("X-Worker-Session", session)
				rr := httptest.NewRecorder()
				p.ServeHTTP(rr, req)
				return rr
			}
			post := func(e link.Event) {
				rr := request(e)
				if !tc.revoke {
					var reply link.Reply
					want := link.Reply{Failure: context.Canceled.Error()}
					if tc.tool == "send" {
						want = link.Reply{Output: "published"}
					}
					if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &reply) != nil || reply != want {
						t.Fatal("unexpected reply after cancellation")
					}
					return
				}
				if rr.Body.Len() != 0 || rr.Code != 401 {
					t.Errorf("%s after revoke: status=%d bytes=%d", e.Kind, rr.Code, rr.Body.Len())
				}
			}
			exit := link.Event{Operation: job.ID, Kind: "finish", ID: rand.Text(), Request: link.Digest(job), Result: agent.TurnResult{StopReason: "end_turn"}}
			wrong := exit
			wrong.Request = link.Fingerprint("another request")
			if rr := request(wrong); rr.Code != 409 || !p.Status().Pending(job.ID) {
				t.Fatal("accepted exit for a different request")
			}
			post(event)
			if !tc.revoke {
				return
			}
			post(event)
			post(exit)
			post(link.Event{Operation: job.ID, ID: rand.Text(), Kind: "cli", Args: []string{"send"}})
			if calls != 1 || ctx.Err() == nil || !errors.Is(p.WaitSettled(t.Context(), job.ID), link.ErrUnsettled) {
				t.Fatal("revocation lost or confirmed exit")
			}
			restored, err := Open(p.path, scope)
			if err != nil {
				t.Fatal(err)
			}
			if s := restored.Status(); !s.Revoked || !s.Pending(job.ID) || s.Capacity != 0 {
				t.Fatal("lost pending operation")
			}
			if restored.ImportMemberExit(link.Fingerprint(key), scope.Member, wrong) == nil || restored.ImportMemberExit(link.Fingerprint(key), "another generation", exit) == nil || restored.ImportMemberExit("other", scope.Member, exit) == nil || !restored.Status().Pending(job.ID) {
				t.Fatal("accepted unrelated exit evidence")
			}
		})
	}
}
