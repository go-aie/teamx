package room

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
)

func TestInputUpdatesReadOnlyAdmissionAndConsumption(t *testing.T) {
	h, s := unifiedReaderFixture(t, 2)
	a, _, handler := accessFixture(t)
	token, revoke, err := a.issueInputBinding(s)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	query := func(after string) inputUpdate {
		t.Helper()
		w := accessRequest(handler, "POST", "/v1/agent/input-updates", token, "", `{"after_seq":"`+after+`"}`, nil)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var v inputUpdate
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := query("0"); v.Status != "unchanged" {
		t.Fatal("old inputs escaped admission", v)
	}
	receipt := roomCall[PostReceipt](t, h, h.post(humanCaller, "new-human", "只分析，不修改"))
	before, _ := s.inputState(h.ctx)
	for i := 0; i < 2; i++ {
		if v := query("0"); v.Status != "updated" || v.Through != "3" || v.Stream != roomStreamRef(s.storage.id) {
			t.Fatal(v)
		}
	}
	after, _ := s.inputState(h.ctx)
	if !reflect.DeepEqual(before, after) || h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("query consumed or reserved input")
	}
	if v := query("3"); v.Status != "unchanged" {
		t.Fatal(v)
	}
	// An existing fixed page must finish before the following range. The update
	// does not skip old input or change the existing Inbox snapshot.
	page := deliverRoom(t, s, inputstream.ReadRequest{Turn: 1, Stream: roomStreamRef(s.storage.id), ID: "first", Limit: 1})
	if len(page.RoomEntries) != 1 || page.RoomEntries[0].Seq != 1 {
		t.Fatal(page)
	}
	if v := query("0"); v.Status != "updated" {
		t.Fatal(v)
	}
	deliverRoom(t, s, inputstream.ReadRequest{Turn: 1, Stream: roomStreamRef(s.storage.id), ID: "rest", Limit: 20})
	if h.list(t).Members[0].ReadThrough != receipt.Seq {
		t.Fatal("formal read did not consume")
	}
	if v := query("0"); v.Status != "unchanged" {
		t.Fatal("read input reminded again", v)
	}
	roomCall[PostReceipt](t, h, h.post(agentCallerIdentity(s.storage.id), "agent-only", "progress"))
	appendInputEvent(t, h, "event-only", "")
	if v := query("0"); v.Status != "unchanged" {
		t.Fatal("non-user input reminded", v)
	}
}

func TestInputUpdatesCredentialsValidationAndRevocation(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	a, admin, handler := accessFixture(t)
	token, revoke, err := a.issueInputBinding(s)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	cookie := accessLogin(t, handler, admin)
	execution, release, err := a.issueExecution(executionBinding{ServiceInfo: s.service.info, Caller: agentCallerIdentity(s.storage.id)})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	session, _ := issueInboxCredential(t, a, s.service, s.storage.id, false)
	for _, wrong := range []string{"", admin, execution, session} {
		if w := accessRequest(handler, "POST", "/v1/agent/input-updates", wrong, "", `{"after_seq":"0"}`, cookie); w.Code != 401 {
			t.Fatal("accepted wrong credential", w.Code)
		}
	}
	for _, body := range []string{`{}`, `{"after_seq":0}`, `{"after_seq":"-1"}`, `{"after_seq":"+1"}`, `{"after_seq":"01"}`, `{"after_seq":"18446744073709551616"}`, `{"after_seq":"0","turn":2}`, `{"after_seq":"0"} {}`} {
		if w := accessRequest(handler, "POST", "/v1/agent/input-updates", token, "", body, nil); w.Code != 400 {
			t.Fatal(body, w.Code, w.Body.String())
		}
	}
	if w := accessRequest(handler, "GET", "/v1/agent/input-updates", token, "", "", nil); w.Code != http.StatusMethodNotAllowed {
		t.Fatal(w.Code)
	}
	if w := accessRequest(handler, "POST", "/v1/agent/input-updates", token, "https://foreign.example", `{"after_seq":"0"}`, nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	revoke()
	if w := accessRequest(handler, "POST", "/v1/agent/input-updates", token, "", `{"after_seq":"0"}`, nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	ctx, cancel := context.WithCancel(h.ctx)
	s.executionContext = ctx
	fresh, releaseFresh, err := a.issueInputBinding(s)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseFresh()
	cancel()
	if w := accessRequest(handler, "POST", "/v1/agent/input-updates", fresh, "", `{"after_seq":"0"}`, nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestInputUpdatesExecutionAndMembershipFences(t *testing.T) {
	for _, kind := range []string{"turn", "generation", "member", "service", "non-unified"} {
		t.Run(kind, func(t *testing.T) {
			h, s := unifiedReaderFixture(t, 1)
			a, _, handler := accessFixture(t)
			token, revoke, err := a.issueInputBinding(s)
			if err != nil {
				t.Fatal(err)
			}
			defer revoke()
			switch kind {
			case "turn":
				snapshot, _ := h.store.LoadAgent(s.storage.id)
				snapshot.Turn.Number++
				snapshot.TurnNumber++
				if err := h.store.SaveAgent(snapshot); err != nil {
					t.Fatal(err)
				}
			case "generation":
				// The production validate function checks the durable Session reference.
				s.validate = func(context.Context) error { return ErrIdentity }
			case "member":
				state, _ := h.store.LoadRoom()
				state.Members = state.Members[1:]
				if err := h.store.SaveRoom(state); err != nil {
					t.Fatal(err)
				}
			case "service":
				s.service.restarting.Store(true)
			case "non-unified":
				s.unified = false
			}
			w := accessRequest(handler, "POST", "/v1/agent/input-updates", token, "", `{"after_seq":"0"}`, nil)
			if w.Code != 403 {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}

func TestInputUpdatesRevocationCancelsAdmittedQuery(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	a, _, handler := accessFixture(t)
	token, revoke, err := a.issueInputBinding(s)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	entered := make(chan struct{})
	s.validate = func(ctx context.Context) error { close(entered); <-ctx.Done(); return ctx.Err() }
	response := make(chan int, 1)
	go func() {
		w := accessRequest(handler, "POST", "/v1/agent/input-updates", token, "", `{"after_seq":"0"}`, nil)
		response <- w.Code
	}()
	select {
	case <-entered:
	case <-h.ctx.Done():
		t.Fatal(h.ctx.Err())
	}
	revoked := make(chan struct{})
	go func() { revoke(); close(revoked) }()
	select {
	case <-revoked:
	case <-h.ctx.Done():
		t.Fatal("revocation retained an admitted update query")
	}
	select {
	case code := <-response:
		if code != 403 {
			t.Fatal(code)
		}
	case <-h.ctx.Done():
		t.Fatal(h.ctx.Err())
	}
}

func TestInputUpdatesExcludeImportedHumanBodies(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	roomCall[PostReceipt](t, h, h.post(humanCaller, "human-new", "real user"))
	state, err := h.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	state.Messages[1].Source = &IntegrationSource{}
	if v, err := s.inputUpdates(state, 0); err != nil || v.Status != "unchanged" {
		t.Fatal("imported human body entered reminders", v, err)
	}
	state.Messages[1].Source = nil
	if v, err := s.inputUpdates(state, 0); err != nil || v.Through != "2" {
		t.Fatal(v, err)
	}
	state.Members[0].ReadThrough = 2
	if v, err := s.inputUpdates(state, 0); err != nil || v.Status != "unchanged" {
		t.Fatal("settled read entered reminders", v, err)
	}
}

func TestInputUpdatesSlowBodyRevocation(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	a, _, _ := accessFixture(t)
	token, revoke, err := a.issueInputBinding(s)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	server := httptest.NewUnstartedServer(a.wrap(http.NotFoundHandler()))
	a.internal = "http://" + server.Listener.Addr().String()
	a.public = a.internal
	server.Start()
	defer server.Close()
	entered := make(chan struct{})
	s.validate = func(context.Context) error { close(entered); return nil }
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// The body remains incomplete. Revocation must not wait for a client to
	// finish sending JSON or for the HTTP server's global connection timeout.
	_, err = fmt.Fprintf(conn, "POST /v1/agent/input-updates HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nContent-Length: 200\r\nContent-Type: application/json\r\n\r\n{", server.Listener.Addr(), token)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-h.ctx.Done():
		t.Fatal(h.ctx.Err())
	}
	done := make(chan struct{})
	go func() { revoke(); close(done) }()
	select {
	case <-done:
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("slow body prevented binding revocation")
	}
}

func TestInputUpdatesDeadlineKeepsBindingUsable(t *testing.T) {
	_, s := unifiedReaderFixture(t, 1)
	a, _, handler := accessFixture(t)
	token, revoke, err := a.issueInputBinding(s)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	s.validate = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	w := accessRequest(handler, "POST", "/v1/agent/input-updates", token, "", `{"after_seq":"0"}`, nil)
	if w.Code != 503 {
		t.Fatal("query deadline treated as revoked identity", w.Code, w.Body.String())
	}
	s.validate = func(ctx context.Context) error { return ctx.Err() }
	w = accessRequest(handler, "POST", "/v1/agent/input-updates", token, "", `{"after_seq":"0"}`, nil)
	if w.Code != 200 {
		t.Fatal("timeout revoked execution", w.Code, w.Body.String())
	}
}
