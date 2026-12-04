package room

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// Fixed schema-1 JSON predates the handler split: reads and round trips must
// preserve fields, omitted provider/result_actor and stable CLI result refs.
func TestPlatformOperationLegacyJSONRoundTrip(t *testing.T) {
	data, err := os.ReadFile("testdata/platform_operation_receipts.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct {
		Name         string          `json:"name"`
		Connection   json.RawMessage `json:"connection"`
		Selection    json.RawMessage `json:"selection"`
		Notification json.RawMessage `json:"notification"`
	}
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, f := range fixtures {
		t.Run(f.Name, func(t *testing.T) {
			m := testManager(t, t.TempDir(), managerTestProfiles(t))
			var op platformConnectOperation
			var selection platformSelection
			var event InboxTaskEvent
			var n platformOperationNotification
			if len(f.Connection) > 0 {
				if err := json.Unmarshal(f.Connection, &op); err != nil {
					t.Fatal(err)
				}
				if err := m.store.save(m.connectPath(op.ID), op, 128<<10); err != nil {
					t.Fatal(err)
				}
				read, err := m.readPlatformConnectLocked(op.ID)
				if err != nil {
					t.Fatal(err)
				}
				assertOperationJSONEqual(t, f.Connection, read)
				event = connectResultEvent(read)
			} else {
				if err := json.Unmarshal(f.Selection, &selection); err != nil {
					t.Fatal(err)
				}
				if err := m.savePlatformSelectionLocked(selection); err != nil {
					t.Fatal(err)
				}
				read, err := m.readPlatformSelectionLocked(selection.ID)
				if err != nil {
					t.Fatal(err)
				}
				assertOperationJSONEqual(t, f.Selection, read)
				event = selectionResultEvent(read)
			}
			if err := json.Unmarshal(f.Notification, &n); err != nil {
				t.Fatal(err)
			}
			if n.Event == nil || !reflect.DeepEqual(*n.Event, event) {
				t.Fatal("stable event/ref changed", n.Event, event)
			}
			if len(f.Connection) > 0 {
				if err := m.saveConnectNotificationLocked(n); err != nil {
					t.Fatal(err)
				}
				read, err := m.readConnectNotificationLocked(op)
				if err != nil {
					t.Fatal(err)
				}
				assertOperationJSONEqual(t, f.Notification, read)
			} else {
				if err := m.saveSelectionNotificationLocked(n); err != nil {
					t.Fatal(err)
				}
				read, err := m.readSelectionNotificationLocked(selection)
				if err != nil {
					t.Fatal(err)
				}
				assertOperationJSONEqual(t, f.Notification, read)
			}
		})
	}
}
func assertOperationJSONEqual(t *testing.T, want []byte, v any) {
	t.Helper()
	got, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if json.Unmarshal(want, &a) != nil || json.Unmarshal(got, &b) != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("JSON contract changed\nwant %s\ngot %s", want, got)
	}
}
func TestPlatformSelectionRejectsForeignDraftFields(t *testing.T) {
	for _, in := range []platformSelectionInput{{Kind: "account"}, {Kind: "groups"}, {Provider: "gitlab", Kind: "account"}, {Provider: "gitlab", Kind: "projects"}, {Provider: "scion", Kind: "account"}, {Provider: "scion", Kind: "repositories"}} {
		t.Run(selectionProvider(in)+"/"+in.Kind, func(t *testing.T) {
			fields := map[string]platformSelectionDraft{
				"chats":      {ChatIDs: []string{"oc_group"}},
				"mode":       {GroupMessageMode: "mentions"},
				"project":    {ProjectID: 7, ProjectPath: "team/project"},
				"filter":     {EventsFilter: selectionValue(selectionValue(gitlab.EventsFilter{Types: []string{"note"}}))},
				"repository": {Repository: selectionValue(&scion.RepositoryEvidence{Name: "Owner/repo", Created: 123})},
				"workspace":  {Workspace: &notificationWorkspaceChoice{Version: 1}},
			}
			for name, d := range fields {
				own := in.Kind == "groups" && (name == "chats" || name == "mode") || in.Kind == "projects" && (name == "project" || name == "filter") || in.Kind == "repositories" && (name == "repository" || name == "workspace")
				if got := selectionTestHandler(t, in).ValidDraft(in, d); got != own {
					t.Fatalf("%s accepted=%v, want %v", name, got, own)
				}
			}
		})
	}
	if selectionTestValidInput(platformSelectionInput{Provider: "unknown", Kind: "account"}) || selectionTestValidDraft(platformSelectionInput{Provider: "unknown", Kind: "account"}, platformSelectionDraft{}) {
		t.Fatal("unknown provider accepted")
	}
}

func TestPlatformConnectCancellationRetainsSettledNativeEvidence(t *testing.T) {
	m, svc, _, req := connectFixture(t)
	op, session := connectPending(t, m, svc, req)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m.mu.Lock()
	delete(m.profileAuthSessions, session.SessionID)
	call := &platformCall{operationID: op.ID, owner: op.RoomIdentity, platformID: op.PlatformID}
	call.Call = m.platformCalls.Register(call, cancel)
	m.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		<-ctx.Done()
		m.mu.Lock()
		defer m.mu.Unlock()
		defer m.finishPlatformCallLocked(call)
		current, err := m.readPlatformConnectLocked(op.ID)
		if err == nil {
			current.Application.Status, current.Authorization.Status = "applied", "applied"
			current.Account = connectValidation().Account
			err = m.savePlatformConnectLocked(&current)
		}
		done <- err
	}()
	query := req
	query.Input, query.SourceSeq = nil, 0
	result := connectHTTP(t, m, "cancel", query)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if result.Status != "cancelled" || result.ResultVersion != 1 || result.Application.Status != "applied" || result.Authorization.Status != "applied" || result.Account != connectValidation().Account || result.Connection.Status == "connected" {
		t.Fatal("settlement lost evidence", result)
	}
	duplicate := connectHTTP(t, m, "cancel", query)
	if !reflect.DeepEqual(result, duplicate) {
		t.Fatal("duplicate cancel changed settled evidence")
	}
}

func TestPlatformSelectionAgentCancellationRemainsReadable(t *testing.T) {
	for _, unified := range []bool{false, true} {
		t.Run(fmt.Sprint(unified), func(t *testing.T) {
			m, svc, _, connect := connectFixtureWithSource(t, unified, "取消这次账号选择")
			id, _ := newOpaqueID()
			req := platformSelectionRequest{ServiceInfo: svc.info, Caller: connect.Caller, OperationID: id, SourceSeq: connect.SourceSeq, Input: &platformSelectionInput{Kind: "account"}, Draft: &platformSelectionDraft{Name: "原账号"}}
			v := selectionCall(t, m, "start", req, false)
			q := selectionQuery(req, false)
			q.Version = v.Version
			cancelled := selectionCall(t, m, "cancel", q, false)
			status := selectionCall(t, m, "status", selectionQuery(req, false), false)
			if status.Status != "cancelled" || status.ResultActor != (Author{}) || !reflect.DeepEqual(cancelled.platformSelection, status.platformSelection) {
				t.Fatal("Agent cancellation corrupted receipt", status)
			}
			duplicate := selectionCall(t, m, "cancel", q, false)
			if !reflect.DeepEqual(status.platformSelection, duplicate.platformSelection) {
				t.Fatal("Agent cancellation retry changed receipt")
			}
			m.deliverConnectNotifications(t.Context())
			m.mu.Lock()
			n, err := m.readSelectionNotificationLocked(status.platformSelection)
			m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			if unified && (n.RoomEvent == nil || n.RoomEvent.Actor != (Author{Kind: "system", ID: "system"}) || n.RoomEvent.ResultRef != "platforms/selection/"+id || len(n.RoomEvent.Targets) != 0) {
				t.Fatal("automated cancellation event changed protocol", n)
			}
		})
	}
}

func TestPlatformSelectionRejectsForeignReceiptEvidence(t *testing.T) {
	for _, in := range []platformSelectionInput{{Kind: "account"}, {Kind: "groups"}, {Provider: "gitlab", Kind: "account"}, {Provider: "gitlab", Kind: "projects"}, {Provider: "scion", Kind: "repositories"}} {
		h := selectionTestHandler(t, in)
		s := platformSelection{Input: in, Status: "waiting"}
		if selectionProvider(in) != "lark" || in.Kind == "account" {
			s.Chats = selectionChats([]lark.Chat{{ID: "oc_foreign", Mode: "group"}})
			if h.ValidResult(s.evidence()) {
				t.Fatal("foreign chat evidence accepted", in)
			}
		}
		if in.Kind != "projects" {
			s.Chats = nil
			s.Project = selectionValue(&gitlab.Project{ID: 7, Path: "team/project", Name: "Project"})
			if h.ValidResult(s.evidence()) {
				t.Fatal("foreign project evidence accepted", in)
			}
		}
	}
}
