package room

import (
	"reflect"
	"testing"
	"time"
)

func TestWorkContinuationMetadataDoesNotRefreshInputProjection(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "original", roomStreamRef(s.storage.id), 20, true)
	state, err := s.inputState(h.ctx)
	if err != nil || len(state.Attempts) != 1 {
		t.Fatal(state, err)
	}
	before := historyTree(t, h.store.dir)
	projection := s.storage.projection.Load()
	if err := s.recordContinuationPage(h.ctx, state.Attempts[0]); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, historyTree(t, h.store.dir)) || projection != s.storage.projection.Load() {
		t.Fatal("duplicate page rewrote snapshots or rebuilt input projection")
	}
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	if err := h.store.saveScheduling(memberScheduling{Version: schedulingVersion, MemberIdentity: s.storage.id, Enabled: true, Used: s.execution.Turn}); err != nil {
		t.Fatal(err)
	}
	before = historyTree(t, h.store.dir)
	projection = s.storage.projection.Load()
	old := s.storage.continuation.Load()
	if err := h.store.grantInputWork(h.ctx, s.storage.id, old, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	if projection != s.storage.projection.Load() || old == s.storage.continuation.Load() {
		t.Fatal("work-only update rebuilt input projection or failed to publish work")
	}
	changed := 0
	for path, hash := range historyTree(t, h.store.dir) {
		if before[path] != hash {
			changed++
			if path != "/agents/generation-A/continuation.json" {
				t.Fatal("metadata update touched unrelated state", path)
			}
		}
	}
	if changed != 1 {
		t.Fatal("expected one small metadata commit", changed)
	}
}
