package room

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func TestPreparedTaskSourcePermissionKeepsSafeDomainError(t *testing.T) {
	m, req, _ := collaborationMembersFixture(t)
	calls := 0
	m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 403, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"PERMISSION_DENIED","message":"private native detail"}}`))}, nil
	})
	w := managerHTTP(m, "/v1/collaboration/create", req)
	var failure apiError
	if w.Code != 403 || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Code != "task_permission_denied" || strings.Contains(w.Body.String(), "private") || calls != 1 {
		t.Fatal("task permission was lost, leaked or retried", w.Code, w.Body.String(), calls)
	}
}

func TestScionScopeVerification(t *testing.T) {
	m, req, dir := collaborationMembersFixture(t)
	scionConsumerIsolation(t, m, filepath.Join(dir, "scn"))
	b := scionConsumerTaskBinding(t, m, req)
	scope := taskapi.Scope{Root: req.Root, Limit: 2}
	run, transport := m.config.commandExecution, m.platformHTTP
	versions, identities, requests := 0, 0, 0
	m.config.commandExecution = func(ctx context.Context, r command.Request) command.Result {
		switch {
		case len(r.Args) == 1 && r.Args[0] == "--version":
			versions++
		case len(r.Args) > 1 && r.Args[1] == "whoami":
			identities++
		default:
			t.Fatal("unexpected native task command", r.Args)
		}
		return run(ctx, r)
	}
	read := func(afterRoot func(), deny bool) (taskapi.Observation, error) {
		t.Helper()
		versions, identities, requests = 0, 0, 0
		m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
			requests++
			if requests == 2 && deny {
				return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			}
			response, err := transport.RoundTrip(r)
			if requests == 1 && afterRoot != nil {
				afterRoot()
			}
			return response, err
		})
		return b.ReadScope(t.Context(), scope)
	}
	if obs, err := read(nil, false); err != nil || len(obs.Tasks) != 2 || obs.Truncated || requests != 2 || versions != 1 || identities != 1 {
		t.Fatal("root and descendants", err, len(obs.Tasks), requests, versions, identities)
	}
	if obs, err := read(nil, true); !errors.Is(err, taskapi.ErrPermissionDenied) || len(obs.Tasks) != 0 || requests != 2 || versions != 1 || identities != 1 {
		t.Fatal("new read must verify again and honor denial", err, requests, versions, identities)
	}
	profile := b.account.CLIProfile.Profile
	if obs, err := read(func() { scionWriteCredential(t, m, profile, "bob") }, false); err == nil || len(obs.Tasks) != 0 || requests != 1 || identities != 2 {
		t.Fatal("changed credentials reached descendants", err, requests, identities)
	}
	scionWriteCredential(t, m, profile, "alice")
	remove := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		plan, err := m.platforms.Plan(registry.Request{ID: req.PlatformID, Version: b.account.PlatformVersion}, true)
		if err == nil {
			_, err = m.platforms.Commit(plan)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if obs, err := read(remove, false); err == nil || len(obs.Tasks) != 0 || requests != 1 || identities != 1 {
		t.Fatal("removed account reached descendants", err, requests, identities)
	}
}

func TestPreparedAccountQueryRetainsCallAndCredentialsUntilHTTPSettles(t *testing.T) {
	testPreparedAccountHTTPSettlement(t, false)
}
func TestScionIsolatedPreparedAccountHTTPSettlement(t *testing.T) {
	testPreparedAccountHTTPSettlement(t, true)
}
func testPreparedAccountHTTPSettlement(t *testing.T, isolated bool) {
	m, req, dir := collaborationMembersFixture(t)
	private, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(private, 0700); err != nil {
		t.Fatal(err)
	}
	if isolated {
		scionConsumerIsolation(t, m, filepath.Join(dir, "scn"))
	}
	if isolated {
		private = m.config.platformTempRoot
	} else {
		m.config.platformTempRoot = private
	}
	started, released := make(chan struct{}), make(chan struct{})
	canceled := make(chan struct{})
	unblocked := false
	defer func() {
		if !unblocked {
			close(released)
		}
	}()
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		stop := context.AfterFunc(r.Context(), func() { close(canceled) })
		defer stop()
		if r.Header.Get("Authorization") != "Bearer alice" {
			t.Error("prepared account changed")
		}
		close(started)
		<-released // Intentionally does not settle merely because ctx was canceled.
		data, err := os.ReadFile(filepath.Join(dir, "show.json"))
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	var binding *collaborationTaskBinding
	if isolated {
		binding = scionConsumerTaskBinding(t, m, req)
	}
	go func() {
		if isolated {
			_, err := binding.ReadScope(ctx, taskapi.Scope{Root: req.Root, Limit: 2})
			result <- err
		} else {
			_, err := m.createCollaboration(ctx, req)
			result <- err
		}
	}()
	select {
	case <-started:
	case err := <-result:
		t.Fatal("prepared request failed before HTTP", err)
	case <-time.After(5 * time.Second):
		t.Fatal("prepared request never reached HTTP")
	}
	entries, err := os.ReadDir(private)
	if err != nil || len(entries) != 1 {
		t.Fatal("private preparation directory missing", err)
	}
	credential := filepath.Join(private, entries[0].Name(), "scion-credentials.json")
	if info, err := os.Stat(credential); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("prepared credential missing before cancellation", err)
	}
	cancel()
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("parent Call did not cancel HTTP")
	}
	if m.platformCalls.Len() != 1 {
		t.Fatal("Call released before HTTP settled")
	}
	if _, err := os.Stat(credential); err != nil {
		t.Fatal("credential removed before HTTP settled", err)
	}
	select {
	case err := <-result:
		t.Fatal("query returned before physical settlement", err)
	default:
	}
	close(released)
	unblocked = true
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("canceled facts were committed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("prepared request failed to settle")
	}
	if m.platformCalls.Len() != 0 {
		t.Fatal("settled Call remained active")
	}
	if _, err := os.Stat(credential); !os.IsNotExist(err) {
		t.Fatal("prepared credential survived physical completion", err)
	}
}
