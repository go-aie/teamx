package room

import (
	"context"
	"testing"
	"time"
)

func TestCollaborationScopePauseResumesOriginalInput(t *testing.T) {
	parallelFixtureTest(t)
	for _, mode := range []string{"resume", "human-pause", "already-paused"} {
		t.Run(mode, func(t *testing.T) {
			entered := make(chan string, 4)
			m, _, req := collaborationWorkerFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
				if err := collaborationConsumeInput(ctx, s, id); err != nil {
					return err
				}
				a, err := s.store.LoadAgent(id)
				if err != nil {
					return err
				}
				entered <- a.Turn.WorkID
				<-ctx.Done()
				return ctx.Err()
			})
			start := collaborationExecutionOperation(t, m, "start", req)
			var work string
			select {
			case work = <-entered:
			case <-time.After(8 * time.Second):
				t.Fatal("first turn did not start")
			}
			m.mu.Lock()
			svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
			m.mu.Unlock()
			worker := start.Assignment.Worker
			owner := &collaborationWorkerPause{service: func() *service { return svc }, id: worker}
			if mode == "already-paused" {
				if err := svc.pauseCollaborationWorker(t.Context(), worker); err != nil {
					t.Fatal(err)
				}
			}
			if err := owner.pause(t.Context()); err != nil {
				t.Fatal(err)
			}
			if mode == "human-pause" {
				if _, err := svc.control(t.Context(), apiRequest{AgentID: worker.AgentID, MembershipID: worker.MembershipID}, "pause"); err != nil {
					t.Fatal(err)
				}
			}
			err := owner.resume(t.Context())
			if mode == "resume" {
				if err != nil {
					t.Fatal(err)
				}
				select {
				case next := <-entered:
					if next != work {
						t.Fatal("recovery replaced original input work", work, next)
					}
				case <-time.After(8 * time.Second):
					t.Fatal("original input did not resume")
				}
				if err := owner.resume(t.Context()); err == nil {
					t.Fatal("system pause resumed twice")
				}
			} else {
				if err == nil {
					t.Fatal("human pause was overridden")
				}
				v, err := svc.target(worker.MembershipID).Call[MemberStatus](t.Context(), InspectMember{worker})
				if err != nil || !v.Paused || v.Active {
					t.Fatal("worker resumed despite human pause", v, err)
				}
			}
		})
	}
}
