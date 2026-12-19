package scion

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func ancestryRequest(f *scionPreparationFixture, n int) codeapi.ContainmentRequest {
	q := codeapi.ContainmentRequest{Version: f.q.Base}
	for i := range n {
		q.Required = append(q.Required, codeapi.VersionRef{Repository: q.Version.Repository, ID: fmt.Sprintf("c1%064x", i+1)})
	}
	return q
}

func TestScionContainmentBounded(t *testing.T) {
	f := nativePreparationFixture(t)
	for _, n := range []int{0, 1, 2, 3, 32} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				q := ancestryRequest(f, n)
				want := slices.Clone(q.Required)
				calls := make(chan string, 32)
				var active atomic.Int32
				f.a.run = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
					if active.Add(1) > 2 {
						t.Error("more than two simultaneous reads")
					}
					defer active.Add(-1)
					if dir != "" || len(args) != 6 || args[3] != "merge-base" || args[4] != q.Version.ID {
						return nil, errors.New("unexpected ancestor query")
					}
					calls <- args[5]
					time.Sleep(600 * time.Millisecond)
					return f.run(ctx, dir, args...)
				}
				start := time.Now()
				got, err := f.a.Contains(t.Context(), q)
				if err != nil || !got.Contains || got.Version != q.Version || !slices.Equal(got.Required, want) || !got.ObservedAt.Equal(time.Now()) {
					t.Fatal(got, err)
				}
				if elapsed := time.Since(start); elapsed != time.Duration((n+1)/2)*600*time.Millisecond {
					t.Fatalf("%d queries took %v", n, elapsed)
				}
				close(calls)
				var ids []string
				for id := range calls {
					ids = append(ids, id)
				}
				slices.Sort(ids)
				if len(ids) != n {
					t.Fatal(ids)
				}
				for i, v := range want {
					if ids[i] != v.ID {
						t.Fatal(ids)
					}
				}
			})
		})
	}
}

func TestScionContainmentFailure(t *testing.T) {
	for _, mode := range []string{"missing", "malformed", "unavailable", "cancel", "cancelled_before_start", "invalid", "too_many"} {
		t.Run(mode, func(t *testing.T) {
			f := nativePreparationFixture(t)
			q := ancestryRequest(f, 3)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var calls, active atomic.Int32
			expected, count := error(nil), int32(2)
			switch mode {
			case "cancelled_before_start":
				cancel()
				expected, count = context.Canceled, 0
			case "invalid":
				q.Required[2].Repository.RepositoryID = "other"
				expected, count = codeapi.ErrInvalid, 0
			case "too_many":
				q = ancestryRequest(f, 33)
				expected, count = codeapi.ErrInvalid, 0
			case "unavailable":
				expected = codeapi.ErrUnavailable
			case "malformed":
				expected = taskapi.ErrInvalidResponse
			case "cancel":
				expected = context.Canceled
			}
			f.a.run = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
				started := calls.Add(1)
				active.Add(1)
				defer active.Add(-1)
				if mode == "cancel" {
					if started == 2 {
						cancel()
					}
					select {
					case <-ctx.Done():
					case <-time.After(2 * time.Second):
						t.Error("second read did not start")
					}
					return nil, ctx.Err()
				}
				if args[5] == q.Required[1].ID {
					switch mode {
					case "missing":
						return []byte(`{"schema":"scion.cli.merge-base/v1","bases":[]}`), nil
					case "malformed":
						return []byte(`{"schema":"scion.cli.merge-base/v1"}`), nil
					case "unavailable":
						return nil, codeapi.ErrUnavailable
					}
				}
				return f.run(ctx, dir, args...)
			}
			got, err := f.a.Contains(ctx, q)
			if !errors.Is(err, expected) || got.Contains || active.Load() != 0 || calls.Load() != count {
				t.Fatal(got, err, active.Load(), calls.Load())
			}
			if mode == "missing" && (got.ObservedAt.IsZero() || !slices.Equal(got.Required, q.Required)) {
				t.Fatal(got)
			}
		})
	}
}
