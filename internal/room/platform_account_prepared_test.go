package room

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
