package room

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"
)

// Local fsync/owner costs include root + running checkpoint + input Begin,
// formal delivery with framework receipt, Seal + terminal + closure. Model and
// Session startup are excluded, so network variance cannot hide storage cost.
func TestWorkContinuationNormalPathCost(t *testing.T) {
	if os.Getenv("TEAMX_WORK_COST") != "1" && os.Getenv("TEAMX_WORK_COST_REPORT") == "" {
		t.Skip("opt-in durable-path cost sampling")
	}
	rows := []map[string]any{}
	for _, kind := range []string{"room", "private", "private-three-pages"} {
		for _, maintenance := range []bool{false, true} {
			var durations, starts, reads, ends, queues, locks []float64
			var sample map[string]any
			for n := range 16 {
				t.Run(kind+"/"+map[bool]string{false: "alone", true: "maintenance"}[maintenance]+"/"+string(rune('a'+n)), func(t *testing.T) {
					h, s := unifiedReaderFixture(t, 1)
					ref := roomStreamRef(s.storage.id)
					// Both variants have an actual private record to maintain. It is
					// unread or protected, never artificially declared releasable.
					private := receiveHistoryItem(t, s, storedGitLab(s.storage.id, "cost", "events", "7", "42", "saved cost evidence"))
					if kind == "private-three-pages" {
						for _, key := range []string{"cost2", "cost3"} {
							receiveHistoryItem(t, s, storedGitLab(s.storage.id, key, "events", "7", "42", "saved cost evidence"))
						}
					}
					s = nextHistoryTurn(t, h, s)
					if kind != "room" {
						ref = private
					}
					var mu sync.Mutex
					writes := map[string]int{}
					var bytes int64
					rename := h.store.ops.rename
					h.store.ops.rename = func(from, to string) error {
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
					p := s.storage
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
								if _, err := p.maintain("gitlab", inputSourceInventory{Revision: "cost-maintenance"}, time.Now().Add(30*24*time.Hour)); err != nil {
									done <- err
									return
								}
							}
						}()
					}
					queued := time.Now()
					var queue, lock time.Duration
					if err := p.run(h.ctx, "work_context", func(context.Context) error {
						queue = time.Since(queued)
						begin := time.Now()
						p.store.mu.Lock()
						lock = time.Since(begin)
						p.store.mu.Unlock()
						return nil
					}); err != nil {
						t.Fatal(err)
					}
					operations := s.storage.operations.Load()
					begin := time.Now()
					s = admitContinuationTest(t, h, s, false)
					started := time.Now()
					for page := range map[bool]int{false: 1, true: 3}[kind == "private-three-pages"] {
						readInputStream(t, s, fmt.Sprint(page), ref, 1, true)
					}
					read := time.Now()
					if err := finishContinuationTest(h, s, "completed"); err != nil {
						t.Fatal(err)
					}
					end := time.Now()
					if maintenance {
						close(stop)
						if err := <-done; err != nil {
							t.Fatal(err)
						}
					}
					operations = s.storage.operations.Load() - operations
					mu.Lock()
					count := 0
					for _, n := range writes {
						count += n
					}
					sample = map[string]any{"owner_operations": operations, "snapshots": count, "snapshot_bytes": bytes, "writes": writes}
					mu.Unlock()
					if w := inspectContinuation(t, s); w.Closure == nil {
						t.Fatal("normal path failed to close")
					}
					durations = append(durations, float64(end.Sub(begin).Microseconds())/1000)
					starts = append(starts, float64(started.Sub(begin).Microseconds())/1000)
					reads = append(reads, float64(read.Sub(started).Microseconds())/1000)
					ends = append(ends, float64(end.Sub(read).Microseconds())/1000)
					queues = append(queues, float64(queue.Microseconds())/1000)
					locks = append(locks, float64(lock.Microseconds())/1000)
				})
			}
			percentiles := func(v []float64) map[string]float64 {
				sort.Float64s(v)
				return map[string]float64{"p50_ms": v[len(v)/2], "p95_ms": v[(len(v)*95-1)/100]}
			}
			row := map[string]any{"input": kind, "maintenance": maintenance, "samples": len(durations), "total": percentiles(durations), "start": percentiles(starts), "read": percentiles(reads), "terminal": percentiles(ends), "owner_queue_probe": percentiles(queues), "store_lock_probe": percentiles(locks), "last_sample": sample}
			rows = append(rows, row)
			b, _ := json.Marshal(row)
			t.Log(string(b))
		}
	}
	if out := os.Getenv("TEAMX_WORK_COST_REPORT"); out != "" {
		if !filepath.IsAbs(out) {
			t.Fatal("absolute cost report path required")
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
