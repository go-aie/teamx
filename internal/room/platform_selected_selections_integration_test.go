//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestPlatformSelectionConsumesSelectedAdaptersWithoutFallback(t *testing.T) {
	for _, provider := range []string{"lark", "gitlab", "scion"} {
		t.Run(provider, func(t *testing.T) {
			var m *roomManager
			var req platformSelectionRequest
			switch provider {
			case "lark":
				h, member := platformMemberHarness(t)
				m = h.m
				id, _ := newOpaqueID()
				req = platformSelectionRequest{ServiceInfo: member.ServiceInfo, Caller: member.Caller, OperationID: id, SourceSeq: member.SourceSeq, Input: &platformSelectionInput{Kind: "groups", PlatformID: h.c.ID, PlatformVersion: h.c.Version}}
			case "gitlab":
				m, _, _, _, req = gitlabProjectSelectionFixture(t)
			case "scion":
				m, _, req, _, _ = scionRepositorySelectionFixture(t)
			}
			v := selectionCall(t, m, "start", req, false)
			original := m.platformCatalog
			definitions := original.Definitions()
			called := 0
			entered, release := make(chan struct{}), make(chan struct{})
			factories := []platforms.Factory{}
			for _, definition := range definitions {
				d := definition
				if d.Type.Provider == provider {
					d.Selection.Bind = func(runtime platforms.ConnectionRuntime) platforms.SelectionQueryFunc {
						if !reflect.DeepEqual(runtime.Native, m.connectionProviders[provider].Runtime.Native) {
							t.Fatal("selection bound a second native runtime")
						}
						return func(ctx context.Context, a platforms.SelectionAccess, q platforms.SelectionQuery) (platforms.SelectionQueryResult, error) {
							if !m.mu.TryLock() {
								t.Fatal("selected query holds manager gate")
							}
							m.mu.Unlock()
							if ctx.Err() != nil || a.Account.Identity != v.Account || a.Account.PlatformID != req.Input.PlatformID || a.Account.PlatformVersion != req.Input.PlatformVersion || q.Input != *req.Input || (q.Query != "selected-query" && q.Query != "cancel-query") || q.PageToken != "selected-token" || q.Submit {
								t.Fatal("lost admitted query scope")
							}
							called++
							if q.Query == "cancel-query" {
								close(entered)
								<-release
							}
							return platforms.SelectionQueryResult{Candidates: map[string]string{"selected": provider}}, nil
						}
					}
				}
				factories = append(factories, func() platforms.Definition { return d })
			}
			selected, err := platforms.NewCatalog(factories...)
			if err != nil {
				t.Fatal(err)
			}
			m.platformCatalog = selected
			q := selectionQuery(req, true)
			q.Query, q.PageToken = "selected-query", "selected-token"
			w := managerHTTP(m, "/v1/platforms/selection-interactions/candidates", q)
			if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"selected":"`+provider+`"`)) || called != 1 || m.platformCalls.Len() != 0 {
				t.Fatal("selected query not consumed/settled", w.Code, w.Body.String(), called)
			}
			// Logical cancellation must not release the Call before native work
			// physically returns, even when a provider is slow to observe it.
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() {
				_, err := m.querySelection(ctx, v.platformSelection, v.memberRequest(req.ServiceInfo), "cancel-query", "selected-token", false)
				done <- err
			}()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("selected query did not start")
			}
			cancel()
			select {
			case <-done:
				t.Fatal("cancellation replaced physical settlement")
			default:
			}
			if m.platformCalls.Len() != 1 {
				t.Fatal("cancelled query lost its Call")
			}
			close(release)
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) || m.platformCalls.Len() != 0 {
					t.Fatal("late cancelled result or leaked Call", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("selected query did not settle")
			}
			before, err := os.ReadFile(m.selectionPath(req.OperationID))
			if err != nil {
				t.Fatal(err)
			}
			// Missing native runtime and missing capability both refuse. Neither can
			// revive the old provider-specific Room query or rewrite the saved draft.
			m.platformCatalog = original
			adapter := m.connectionProviders[provider]
			adapter.Runtime = platforms.ConnectionRuntime{}
			m.connectionProviders[provider] = adapter
			for _, missing := range []string{"runtime", "capability"} {
				if missing == "capability" {
					m.platformCatalog = emptyPlatformCatalog()
				}
				w = managerHTTP(m, "/v1/platforms/selection-interactions/candidates", q)
				after, err := os.ReadFile(m.selectionPath(req.OperationID))
				if w.Code < 400 || err != nil || !bytes.Equal(before, after) || m.platformCalls.Len() != 0 || called != 2 {
					t.Fatal("missing selection fell back or changed evidence", missing, w.Code, w.Body.String(), err)
				}
			}
		})
	}
}
