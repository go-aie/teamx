//go:build integration || e2e

package room

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"
)

func TestWorkContinuationSharedPathCost(t *testing.T) {
	if os.Getenv("TEAMX_WORK_COST") != "1" {
		t.Skip("opt-in shared durable-path cost sampling")
	}
	rows := []map[string]any{}
	for _, maintenance := range []bool{false, true} {
		var durations []float64
		var last map[string]any
		for i := range 12 {
			t.Run(map[bool]string{false: "alone", true: "maintenance"}[maintenance]+"/"+string(rune('a'+i)), func(t *testing.T) {
				e, svc, source, members := sharedEventFixtureAt(t, t.TempDir())
				if err := e.m.notifications.Deliver(t.Context(), source.Metadata().Key, source.SubscriptionVersion); err != nil {
					t.Fatal(err)
				}
				s := sharedServiceReader(t, svc, members[0], 1)
				h := &roomHarness{store: svc.store, ctx: t.Context(), id: svc.info.RoomIdentity, addr: svc.room}
				var mu sync.Mutex
				writes := map[string]int{}
				var bytes int64
				rename := svc.store.ops.rename
				svc.store.ops.rename = func(from, to string) error {
					info, err := os.Stat(from)
					if err != nil {
						return err
					}
					if err := rename(from, to); err != nil {
						return err
					}
					mu.Lock()
					writes[filepath.Base(to)]++
					bytes += info.Size()
					mu.Unlock()
					return nil
				}
				stop, done := make(chan struct{}), make(chan error, 1)
				if maintenance {
					go func() {
						for {
							select {
							case <-stop:
								done <- nil
								return
							default:
							}
							if err := maintainSharedAndWait(t.Context(), e.m, svc); err != nil {
								done <- err
								return
							}
						}
					}()
				}
				operations, sharedOperations := s.storage.operations.Load(), svc.store.sharedHandle.Load().operations.Load()
				begin := time.Now()
				s = admitContinuationTest(t, h, s, false)
				readInputStream(t, s, "cost", sharedRef(t, s), 100, true)
				if err := finishContinuationTest(h, s, "completed"); err != nil {
					t.Fatal(err)
				}
				elapsed := time.Since(begin)
				if maintenance {
					close(stop)
					if err := <-done; err != nil {
						t.Fatal(err)
					}
				}
				mu.Lock()
				count := 0
				for _, n := range writes {
					count += n
				}
				last = map[string]any{"member_owner_operations": s.storage.operations.Load() - operations, "shared_owner_operations": svc.store.sharedHandle.Load().operations.Load() - sharedOperations, "snapshots": count, "snapshot_bytes": bytes, "writes": writes}
				mu.Unlock()
				if inspectContinuation(t, s).Closure == nil {
					t.Fatal("normal shared handling did not close")
				}
				durations = append(durations, float64(elapsed.Microseconds())/1000)
			})
		}
		sort.Float64s(durations)
		row := map[string]any{"input": "shared", "maintenance": maintenance, "samples": len(durations), "p50_ms": durations[len(durations)/2], "p95_ms": durations[(len(durations)*95-1)/100], "last_sample": last}
		rows = append(rows, row)
		b, _ := json.Marshal(row)
		t.Log(string(b))
	}
	if out := os.Getenv("TEAMX_WORK_COST_SHARED_REPORT"); out != "" {
		if !filepath.IsAbs(out) {
			t.Fatal("absolute report path required")
		}
		b, err := json.MarshalIndent(rows, "", "  ")
		if err == nil {
			err = os.WriteFile(out, append(b, '\n'), 0600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}
