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

// Change authority after the handler accepted the call but before the
// Proxy releases its reply. Cancellation must not erase a committed send.
func TestMemberReplyAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		revoke     bool
	}{
		{"revoke page", "page", true}, {"revoke proof", "proof", true},
		{"cancel proof", "proof", false}, {"cancel after publish", "cli", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := tc.kind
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
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			op := &operation{ctx: ctx, cancel: cancel, session: session, job: job, receipts: map[string]receipt{}}
			op.handle = func(context.Context, link.Event) (link.Reply, error) {
				calls++
				if !tc.revoke {
					cancel()
					if kind == "cli" {
						return link.Reply{Output: "published"}, nil
					}
					return link.Reply{}, nil
				}
				if err := p.Revoke(); err != nil {
					t.Fatal(err)
				}
				if kind == "page" {
					return link.Reply{Page: &agent.PageContent{Body: "private"}}, nil
				}
				return link.Reply{}, nil
			}
			p.current.Session = session
			p.current.setTurn(job.ID, turn{Claimed: true})
			p.lastSync = time.Now()
			p.work[job.ID] = op
			event := link.Event{Operation: job.ID, ID: rand.Text(), Kind: kind, Call: job.Call}
			if kind == "proof" {
				event.Body = "private"
			}
			if kind == "cli" {
				event.Args = []string{"send"}
				event.Input = "private"
			}
			post := func(e link.Event) {
				data, err := json.Marshal(e)
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest("POST", "https://worker"+link.Prefix+"operation", bytes.NewReader(data))
				req.Header.Set("Authorization", "Bearer "+key)
				req.Header.Set("X-Worker-Session", session)
				rr := httptest.NewRecorder()
				p.ServeHTTP(rr, req)
				if !tc.revoke {
					var reply link.Reply
					want := link.Reply{Failure: context.Canceled.Error()}
					if kind == "cli" {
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
			post(event)
			if !tc.revoke {
				return
			}
			post(event)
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
		})
	}
}
