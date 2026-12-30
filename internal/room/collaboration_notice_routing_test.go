package room

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

func TestCollaborationOperationRoomSurvivesClosedLaunchConversation(t *testing.T) {
	parallelFixtureTest(t)
	m, room, q, r := collaborationOperationActionFixture(t, true)
	m.mu.Lock()
	base, _ := m.readCollaborationLocked(room.RoomIdentity)
	m.mu.Unlock()
	source := base.Scope.Source
	before, err := readPublishedRoom(m.roomDir(source.RoomID), source)
	if err != nil {
		t.Fatal(err)
	}
	if err = mustSourceService(t, m, source).close(t.Context()); err != nil {
		t.Fatal(err)
	}
	req := operationRequest(t, m, q, "authorize_final")
	if req.RoomIdentity != room.RoomIdentity {
		t.Fatal("action routed outside collaboration", req)
	}
	bad := req
	bad.RoomIdentity = source
	if w := managerHTTP(m, "/v1/collaboration/operation", bad); w.Code == 200 {
		t.Fatal("launch conversation accepted later action")
	}
	if w := managerHTTP(m, "/v1/collaboration/operation", req); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if a := r.Snapshot().FinalAuthorization; a == nil || a.Source != room.RoomIdentity {
		t.Fatal("authorization lost exact collaboration Room", a)
	}
	after, err := readPublishedRoom(m.roomDir(source.RoomID), source)
	if err != nil || after.LatestSeq != before.LatestSeq || after.Revision != before.Revision {
		t.Fatal("launch conversation changed", err)
	}
}

func TestCollaborationOperationLegacyNoticeRecoveryStaysInRoom(t *testing.T) {
	parallelFixtureTest(t)
	for _, variant := range []string{"unpublished_notice", "saved_intent", "source_event_gap", "source_event_saved", "room_event_saved"} {
		t.Run(variant, func(t *testing.T) {
			m, room, q, r := collaborationOperationActionFixture(t, true, false)
			m.mu.Lock()
			base, _ := m.readCollaborationLocked(room.RoomIdentity)
			m.mu.Unlock()
			d, e := *base.Scope, r.Snapshot()
			basis, _ := json.Marshal(operationRequest(t, m, q, "authorize_final").Basis)
			n := collaboration.OperationNotice{Source: d.Source, Key: "legacy-notice", Kind: "final_authorization", HumanID: humanCaller.ID, Text: "legacy authorization notice", Basis: string(basis), CreatedAt: time.Now().UTC()}
			if variant != "unpublished_notice" {
				n.Seq = d.SourceSeq
			}
			e.Version = 3
			e.OperationNotices = []collaboration.OperationNotice{n}
			if err := r.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			r = installOperationActionRunner(t, m, room.RoomIdentity, d, e)
			b, _ := json.Marshal(operationRequest(t, m, q, "authorize_final").Basis)
			a := collaboration.NoticeAction{ID: "legacy-authorization", NoticeKey: n.Key, Action: "authorize_final", Basis: string(b), CreatedAt: time.Now().UTC(), Revision: e.Revision, ControlRevision: e.ControlRevision, Text: "我授权本次协作的最终集成任务 #2 合入 main。"}
			if variant != "unpublished_notice" {
				if err := r.SaveNoticeAction(a); err != nil {
					t.Fatal(err)
				}
			}
			expectedRoom := room.RoomIdentity
			if variant == "source_event_gap" || variant == "source_event_saved" || variant == "room_event_saved" {
				eventRoom := room.RoomIdentity
				if variant != "room_event_saved" {
					eventRoom = d.Source
					old := mustSourceService(t, m, d.Source)
					if err := old.close(t.Context()); err != nil {
						t.Fatal(err)
					}
					eventLiveService(t, &eventHarness{m: m, room: roomSummary{RoomIdentity: d.Source}})
					expectedRoom = d.Source
				}
				seq := uint64(0)
				if eventRoom == n.Source {
					seq = n.Seq
				}
				receipt, err := callRoomWrite[PostReceipt](t.Context(), mustSourceService(t, m, eventRoom).room, AppendRoomEvent{RoomIdentity: eventRoom, Event: RoomEvent{ID: a.ID, Kind: "collaboration_final_authorization", OperationID: a.ID, ResultVersion: 1, ResultRef: "assignment:" + e.Assignment.ID, SourceSeq: seq, Actor: Author{Kind: "human", ID: n.HumanID}}, Summary: a.Text, CreatedAt: a.CreatedAt})
				if err != nil {
					t.Fatal(err)
				}
				if variant != "source_event_gap" {
					a.SourceSeq = receipt.Seq
					if err = r.SaveNoticeAction(a); err != nil {
						t.Fatal(err)
					}
				}
			}
			before, err := readPublishedRoom(m.roomDir(d.Source.RoomID), d.Source)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err = m.syncCollaborationOperations(t.Context(), room.RoomIdentity); err != nil {
					t.Fatal(err)
				}
			}
			after, err := readPublishedRoom(m.roomDir(d.Source.RoomID), d.Source)
			if err != nil || after.LatestSeq != before.LatestSeq || after.Revision != before.Revision {
				t.Fatal("legacy recovery wrote to launch conversation", err)
			}
			saved := r.Snapshot()
			for _, notice := range saved.OperationNotices {
				if notice.Key == n.Key && notice.Seq != n.Seq {
					t.Fatal("legacy notice was republished", notice)
				}
			}
			if variant != "unpublished_notice" {
				if saved.FinalAuthorization == nil || saved.FinalAuthorization.Source != expectedRoom || !saved.NoticeActions[0].Done {
					t.Fatal("lost legacy authorization", saved.FinalAuthorization, saved.NoticeActions)
				}
			} else {
				if len(saved.OperationNotices) != 2 || saved.OperationNotices[1].Source != room.RoomIdentity || saved.OperationNotices[1].Seq == 0 {
					t.Fatal("pending notice not routed to collaboration", saved.OperationNotices)
				}
			}
			// Reconstruct the original runner and repeat recovery without duplicate events.
			if err = r.Close(context.Background()); err != nil {
				t.Fatal(err)
			}
			r = installOperationActionRunner(t, m, room.RoomIdentity, d, saved)
			if err = m.syncCollaborationOperations(t.Context(), room.RoomIdentity); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCollaborationOperationControlAuthorizationUsesRoomMessage(t *testing.T) {
	parallelFixtureTest(t)
	m, room, q, r := collaborationOperationActionFixture(t, true, false)
	svc := mustSourceService(t, m, room.RoomIdentity)
	m.mu.Lock()
	svc.collaborationRun = r
	m.mu.Unlock()
	receipt, err := callRoomWrite[PostReceipt](t.Context(), svc.room, PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "room-final-permission", Text: "我授权本次协作合入 main。"})
	if err != nil {
		t.Fatal(err)
	}
	req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller, AssignmentID: q.AssignmentID, OperationID: "room-control-grant", ExpectedRevision: r.Snapshot().Revision, Action: "authorize_final", SourceSeq: receipt.Seq}
	if w := managerHTTP(m, "/v1/collaboration/control", req); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	grant := r.Snapshot().FinalAuthorization
	if grant == nil || grant.Source != room.RoomIdentity || grant.SourceSeq != receipt.Seq {
		t.Fatal("control authorization did not use collaboration message", grant)
	}
}
