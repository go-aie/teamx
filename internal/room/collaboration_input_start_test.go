package room

import (
	"context"
	"testing"
	"time"

	"github.com/go-aie/actorx"
)

func TestCollaborationLiveWorkerStartsBeforeFirstInputInspection(t *testing.T) {
	parallelFixtureTest(t)
	started := make(chan MemberIdentity, 4)
	m, req, source, tasks := dispatchFixture(t, func(_ *service, id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	})
	inspection := make(chan struct{})
	defer close(inspection)
	factory := m.factory
	m.factory = func(dir, id string, config serviceConfig) (*service, error) {
		svc, err := factory(dir, id, config)
		if err != nil {
			return svc, err
		}
		// Initial actors already exist. Delay only a member added to the live
		// Room, so its directed handoff can arrive before the first input poll.
		create := svc.memberFactory
		svc.memberFactory = func(id MemberIdentity, runner RunnerConfig, saved *AgentSnapshot) actorx.Actor {
			member := create(id, runner, saved).(*MemberAgent)
			inputs := member.Inputs
			member.Inputs = func(ctx context.Context) (unifiedInputStatus, error) {
				select {
				case <-ctx.Done():
					return unifiedInputStatus{}, ctx.Err()
				case <-inspection:
					return inputs(ctx)
				}
			}
			return member
		}
		return svc, nil
	}
	source.mu.Lock()
	source.claims[tasks[1]] = true
	source.mu.Unlock()
	dispatchControl(t, m, req, "dispatch", "first-worker-only", 0)
	select {
	case <-started:
	case <-time.After(12 * time.Second):
		t.Fatal("initial worker did not start")
	}
	source.mu.Lock()
	delete(source.claims, tasks[1])
	source.mu.Unlock()
	dispatchReadyNow(t, m, req)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("live worker required its first input inspection before it could consume the handoff")
	}
}
