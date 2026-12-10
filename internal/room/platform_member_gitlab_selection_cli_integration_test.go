//go:build integration || e2e

package room

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/platform/gitlab"
)

func gitlabSelectionCLIArgs(s platformSelectionView, version uint64) []string {
	return []string{"member", "notifications", "--gitlab-from-selection", s.ID, "--result-version", strconv.FormatUint(s.ResultVersion, 10), "--source-seq", strconv.FormatUint(s.SourceSeq, 10), "--notification-version", strconv.FormatUint(version, 10)}
}
func runGitLabSelectionCLI(t *testing.T, m *roomManager, svc *service, member MemberState, args []string) (platformMemberOperation, error) {
	t.Helper()
	client, endpoint := toolPipeServer(t, m)
	var out bytes.Buffer
	err := runPlatformMemberCLI(t.Context(), args, &out, &out, cliToolEnv(endpoint, svc, member), client)
	var op platformMemberOperation
	if err == nil && json.Unmarshal(out.Bytes(), &op) != nil {
		t.Fatal(out.String())
	}
	return op, err
}
func confirmGitLabSelectionFilter(t *testing.T, m *roomManager, pick platformSelectionRequest, filter *json.RawMessage) platformSelectionView {
	t.Helper()
	started := selectionCall(t, m, "start", pick, false)
	q := selectionQuery(pick, true)
	q.Version = started.Version
	q.Draft = &platformSelectionDraft{ProjectID: 7, ProjectPath: "team/project", EventsFilter: filter}
	edited := selectionCall(t, m, "update", q, true)
	q.Version, q.Draft = edited.Version, nil
	return selectionCall(t, m, "submit", q, true)
}

func TestGitLabSelectionShortCLIOriginalWireAndSourceSemantics(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		paused, enable, todos, replace bool
		filter                         *json.RawMessage
	}{
		{name: "omitted preserves filter and paused Todos"},
		{name: "explicit empty filter", replace: true, filter: selectionValue(selectionValue(gitlab.EventsFilter{Types: []string{}}))},
		{name: "replace filter preserves live Todos", todos: true, filter: selectionValue(selectionValue(gitlab.EventsFilter{Types: []string{"push"}}))},
		{name: "project keeps paused Events", paused: true},
		{name: "explicitly enable Events only", paused: true, enable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, svc, member, req, pick := gitlabProjectSelectionFixture(t)
			cfg := gitlab.NotificationConfig{Enabled: !tc.paused, PlatformID: req.Input.PlatformID, Target: platformMemberTarget(req.member()), IntervalSeconds: 61, BackfillStart: time.Now().Add(-time.Hour).UTC().Truncate(time.Second), Events: gitlab.EventSettings{Enabled: !tc.paused, Project: "team/project", Filter: gitlab.EventsFilter{Types: []string{"note"}}}, Todos: gitlab.TodoSettings{Enabled: tc.todos, Filter: gitlab.TodosFilter{Reasons: []string{"mentioned"}, Types: []string{"merge_request"}}}}
			if tc.replace {
				cfg.Events.Project = "old/project"
			}
			initial, err := m.configureGitLabNotifications(t.Context(), req.RoomIdentity, 0, cfg)
			if err != nil || len(initial.Errors) != 0 {
				t.Fatal(initial, err)
			}
			// Seed independent durable collector progress before changing desired settings.
			m.mu.Lock()
			events, eventErr := m.currentEventsForTargetLocked(req.RoomIdentity, req.Input.PlatformID, cfg.Target)
			todos, todoErr := m.currentTodosForTargetLocked(req.RoomIdentity, req.Input.PlatformID, cfg.Target)
			if eventErr == nil && events != nil {
				events.ProjectID = 7
				events.Watermark = events.Baseline.Add(time.Minute)
				events.LastFull, events.LastCheck = events.Watermark, events.Watermark
				eventErr = m.notifications.SaveLocked(*events)
			}
			if todoErr == nil && todos != nil {
				todos.LastCheck = todos.Baseline.Add(time.Minute)
				todoErr = m.notifications.SaveLocked(*todos)
			}
			m.mu.Unlock()
			if eventErr != nil || todoErr != nil {
				t.Fatal(eventErr, todoErr)
			}
			observed := gitlabMemberGet(t, m, req)
			s := confirmGitLabSelectionFilter(t, m, pick, tc.filter)
			args := gitlabSelectionCLIArgs(s, initial.Version)
			if tc.enable {
				args = append(args, "--events-enabled", "true")
			}
			var wire []platformMemberRequest
			client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/platforms/member/notifications" {
					data, _ := io.ReadAll(r.Body)
					var v platformMemberRequest
					if json.Unmarshal(data, &v) != nil || bytes.Contains(data, []byte("selection")) {
						t.Error("CLI fields leaked", string(data))
					}
					wire = append(wire, v)
					r.Body = io.NopCloser(bytes.NewReader(data))
				} else if r.URL.Path != "/v1/platforms/selection/status" {
					t.Error("unexpected route", r.URL.Path)
				}
				m.ServeHTTP(w, r)
			}))
			env := cliToolEnv(endpoint, svc, member)
			run := func(args []string) platformMemberOperation {
				t.Helper()
				var out bytes.Buffer
				if err := runPlatformMemberCLI(t.Context(), args, &out, &out, env, client); err != nil {
					t.Fatal(err, out.String())
				}
				var op platformMemberOperation
				if json.Unmarshal(out.Bytes(), &op) != nil || op.Status != "completed" || op.Schema != 1 {
					t.Fatal(out.String())
				}
				return op
			}
			op := run(args)
			full := []string{"member", "notifications", "--platform-id", s.Input.PlatformID, "--platform-version", strconv.FormatUint(s.Input.PlatformVersion, 10), "--notification-version", strconv.FormatUint(initial.Version, 10), "--operation-id", op.ID, "--source-seq", strconv.FormatUint(s.SourceSeq, 10), "--project-id", "7", "--project-path", "team/project"}
			if tc.enable {
				full = append(full, "--events-enabled", "true")
			}
			if tc.filter != nil {
				var f gitlab.EventsFilter
				_ = json.Unmarshal(*tc.filter, &f)
				if len(f.Types) == 0 {
					full = append(full, "--event-type", "")
				}
				for _, typ := range f.Types {
					full = append(full, "--event-type", typ)
				}
			}
			if !reflect.DeepEqual(op, run(full)) || len(wire) != 2 || !reflect.DeepEqual(wire[0], wire[1]) {
				t.Fatal("full and short request differ", wire)
			}
			after := gitlabMemberGet(t, m, req)
			want := cfg.Events.Filter
			if tc.filter != nil {
				want = gitlab.EventsFilter{}
				_ = json.Unmarshal(*tc.filter, &want)
			}
			if after.NotificationVersion != op.Result.Version || after.GitLab.Version != after.NotificationVersion || after.GitLab.Applying || len(after.GitLab.Errors) != 0 || after.GitLab.Pending["events"] || after.GitLab.Pending["todos"] || after.GitLab.Config.Events.Project != "team/project" || after.GitLab.Config.Events.Enabled != (!tc.paused || tc.enable) || !reflect.DeepEqual(after.GitLab.Config.Events.Filter, want) || !reflect.DeepEqual(after.GitLab.Config.Todos, cfg.Todos) || after.GitLab.Config.IntervalSeconds != 61 || !after.GitLab.Config.BackfillStart.Equal(initial.Config.BackfillStart) || after.ToolEnabled {
				t.Fatal("source semantics changed", after)
			}
			if !reflect.DeepEqual(observed.GitLab.Todos, after.GitLab.Todos) {
				t.Fatal("untouched Todos state changed", observed.GitLab.Todos, after.GitLab.Todos)
			}
			m.mu.Lock()
			afterEvents, eventErr := m.currentEventsForTargetLocked(req.RoomIdentity, req.Input.PlatformID, cfg.Target)
			afterTodos, todoErr := m.currentTodosForTargetLocked(req.RoomIdentity, req.Input.PlatformID, cfg.Target)
			m.mu.Unlock()
			if eventErr != nil || todoErr != nil || !reflect.DeepEqual(todos, afterTodos) {
				t.Fatal("independent Todos progress changed", eventErr, todoErr)
			}
			if events != nil && !tc.replace && (afterEvents == nil || events.SubscriptionID != afterEvents.SubscriptionID || !events.Baseline.Equal(afterEvents.Baseline) || !events.Watermark.Equal(afterEvents.Watermark)) {
				t.Fatal("Events progress changed")
			}
			before := after
			if _, err := runGitLabSelectionCLI(t, m, svc, member, append(args, "--todos-enabled", "true")); err == nil || !reflect.DeepEqual(before, gitlabMemberGet(t, m, req)) {
				t.Fatal("changed retry accepted", err)
			}
		})
	}
}

func TestGitLabSelectionShortCLIStaleAndOldWriter(t *testing.T) {
	for _, oldWriter := range []bool{false, true} {
		t.Run(strconv.FormatBool(oldWriter), func(t *testing.T) {
			m, svc, member, req, pick := gitlabProjectSelectionFixture(t)
			s := chooseGitLabProject(t, m, pick)
			if oldWriter {
				gitlabMemberApply(t, m, "notifications", req)
			} else {
				cfg := gitlab.NotificationConfig{PlatformID: req.Input.PlatformID, Target: platformMemberTarget(req.member()), IntervalSeconds: 60}
				if _, err := m.configureGitLabNotifications(t.Context(), req.RoomIdentity, 0, cfg); err != nil {
					t.Fatal(err)
				}
			}
			before := gitlabMemberGet(t, m, req)
			_, err := runGitLabSelectionCLI(t, m, svc, member, append(gitlabSelectionCLIArgs(s, 0), "--events-enabled", "true"))
			if err == nil || !reflect.DeepEqual(before, gitlabMemberGet(t, m, req)) {
				t.Fatal("stale intent wrote", err)
			}
			if oldWriter && !strings.Contains(err.Error(), req.OperationID) {
				t.Fatal("original ID missing", err)
			}
		})
	}
}

func TestGitLabSelectionShortCLIRejectsInvalidEvidence(t *testing.T) {
	m, svc, member, _, pick := gitlabProjectSelectionFixture(t)
	s := chooseGitLabProject(t, m, pick)
	for _, change := range []string{"waiting", "cancelled", "expired", "version", "source", "member", "room", "actor", "provider", "kind", "empty", "mismatch", "filter"} {
		t.Run(change, func(t *testing.T) {
			data, _ := json.Marshal(s)
			var bad platformSelectionView
			_ = json.Unmarshal(data, &bad)
			switch change {
			case "waiting", "cancelled", "expired":
				bad.Status = change
			case "version":
				bad.ResultVersion++
			case "source":
				bad.SourceSeq++
			case "member":
				bad.MembershipID = "other"
			case "room":
				bad.RoomInstance = strings.Repeat("b", 32)
			case "actor":
				bad.ResultActor.ID = "other-human"
			case "provider":
				bad.Account.Provider = "gmail"
			case "kind":
				bad.Input.Kind = "account"
			case "empty":
				bad.Draft.ProjectID = 0
				bad.Draft.ProjectPath = ""
				bad.Project = nil
			case "mismatch":
				bad.Draft.ProjectPath = "other/project"
			case "filter":
				bad.Draft.EventsFilter = selectionValue(json.RawMessage(`{"types":["invented"]}`))
			}
			client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/platforms/selection/status" {
					t.Error("invalid evidence reached write", r.URL.Path)
				}
				_ = json.NewEncoder(w).Encode(bad)
			}))
			if err := runPlatformMemberCLI(t.Context(), gitlabSelectionCLIArgs(s, 0), io.Discard, io.Discard, cliToolEnv(endpoint, svc, member), client); err == nil {
				t.Fatal("accepted invalid evidence")
			}
		})
	}
}

func TestGitLabSelectionShortCLILostResponsePartialAndRestart(t *testing.T) {
	for _, failure := range []string{"response", "receipt", "collector"} {
		t.Run(failure, func(t *testing.T) {
			m, svc, member, req, pick := gitlabProjectSelectionFixture(t)
			s := chooseGitLabProject(t, m, pick)
			id := selectionApplicationID(s.ID, 1)
			args := append(gitlabSelectionCLIArgs(s, 0), "--events-enabled", "true")
			real := m.store.ops
			m.mu.Lock()
			if failure == "receipt" {
				m.store.ops.rename = func(from, to string) error {
					if to == m.platformMemberPath(id) {
						data, _ := os.ReadFile(from)
						var op platformMemberOperation
						if json.Unmarshal(data, &op) == nil && op.Status == "completed" {
							return os.ErrPermission
						}
					}
					return real.rename(from, to)
				}
			}
			if failure == "collector" {
				m.store.ops.createTemp = func(dir, pattern string) (snapshotFile, error) {
					if dir == m.roomDir(req.RoomID)+"/notifications" {
						return nil, os.ErrPermission
					}
					return real.createTemp(dir, pattern)
				}
			}
			m.mu.Unlock()
			client, endpoint := toolPipeServer(t, m)
			transport := client.Transport
			client.Transport = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
				response, err := transport.RoundTrip(r)
				if err == nil && r.URL.Path == "/v1/platforms/member/notifications" {
					_, _ = io.Copy(io.Discard, response.Body)
					response.Body.Close()
					return nil, io.ErrUnexpectedEOF
				}
				return response, err
			})
			if err := runPlatformMemberCLI(t.Context(), args, io.Discard, io.Discard, cliToolEnv(endpoint, svc, member), client); err == nil || !strings.Contains(err.Error(), id) {
				t.Fatal("missing recovery ID", err)
			}
			m.mu.Lock()
			m.store.ops = real
			m.mu.Unlock()
			var before gitlabMemberViewForTest
			if failure != "receipt" {
				before = gitlabMemberGet(t, m, req)
				if before.NotificationVersion != 1 {
					t.Fatal(before)
				}
			}
			if failure == "collector" && (!before.GitLab.Pending["events"] || before.GitLab.Errors["events"] == "") {
				t.Fatal("lost partial state", before)
			}
			if err := m.close(); err != nil {
				t.Fatal(err)
			}
			reopened := testManager(t, m.store.dir, nil)
			service := eventLiveService(t, &eventHarness{m: reopened, room: roomSummary{RoomIdentity: req.RoomIdentity}})
			req.ServiceInfo = service.info
			current := gitlabMemberGet(t, reopened, req)
			if failure == "receipt" {
				before = current
			}
			op, err := runGitLabSelectionCLI(t, reopened, service, member, args)
			want := "completed"
			if failure != "response" {
				want = "unknown"
			}
			if err != nil || op.ID != id || op.Status != want || !reflect.DeepEqual(current, gitlabMemberGet(t, reopened, req)) || current.NotificationVersion != before.NotificationVersion || !reflect.DeepEqual(current.GitLab.Config, before.GitLab.Config) {
				t.Fatal("replay changed configuration", op, err)
			}
			// A historical receipt must also leave subsequent authoritative edits alone.
			if failure == "response" {
				cfg := current.GitLab.Config
				cfg.IntervalSeconds = 90
				if _, err := reopened.configureGitLabNotifications(t.Context(), req.RoomIdentity, current.NotificationVersion, cfg); err != nil {
					t.Fatal(err)
				}
				later := gitlabMemberGet(t, reopened, req)
				replay, err := runGitLabSelectionCLI(t, reopened, service, member, args)
				if err != nil || !reflect.DeepEqual(op, replay) || !reflect.DeepEqual(later, gitlabMemberGet(t, reopened, req)) {
					t.Fatal("historical retry wrote", err)
				}
			}
		})
	}
}
