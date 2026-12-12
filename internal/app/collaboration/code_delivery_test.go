package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

type deliveryReviewReads struct {
	codeapi.Reviews
	reads       atomic.Int32
	unavailable atomic.Bool
	entered     chan struct{}
}

func (v *deliveryReviewReads) Read(ctx context.Context, ref codeapi.ReviewRef) (codeapi.ReviewObservation, error) {
	v.reads.Add(1)
	if v.entered != nil {
		close(v.entered)
		<-ctx.Done()
		return codeapi.ReviewObservation{}, ctx.Err()
	}
	if v.unavailable.Load() {
		return codeapi.ReviewObservation{}, errors.New("delivery inspection unavailable")
	}
	return v.Reviews.Read(ctx, ref)
}

// Delivery inspection owns the same cancellable slot as publication/Review.
// Controls must physically join it without saving a delivery or replaying writes.
func TestCodeDeliveryInspectionControlsJoinIO(t *testing.T) {
	for _, action := range []string{"pause", "stop"} {
		t.Run(action, func(t *testing.T) {
			h, reviews, g := reviewFixture(t)
			in := reviewPublish(t, h, "one")
			if err := h.r.Review(t.Context(), "review-one", h.r.Worker(), h.r.Snapshot().Revision, in); err != nil {
				t.Fatal(err)
			}
			probe := &deliveryReviewReads{Reviews: reviews, entered: make(chan struct{})}
			h.r.host.Code.Reviews = probe
			input := deliveryReferences(h, "review-one")
			revision := h.r.Snapshot().Revision
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			result := make(chan error, 1)
			go func() {
				result <- h.r.DeliverReferences(ctx, "delivery-one", "author", revision, "", input)
			}()
			awaitPreparation(t, probe.entered)
			var err error
			if action == "pause" {
				err = h.r.Control(ctx, "pause-delivery", "pause", 0)
			} else {
				err = h.r.Stop(ctx, "stop-delivery")
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = <-result; err == nil {
				t.Fatal("cancelled inspection saved a delivery")
			}
			e := h.r.Snapshot()
			h.r.mu.Lock()
			joined := h.r.preparationDone == nil && h.r.preparationCancel == nil
			h.r.mu.Unlock()
			if !joined || e.Delivery != nil || !e.LocalSettled || h.r.Admitted() || action == "pause" && !e.Paused || action == "stop" && !e.StopRequested {
				t.Fatal("delivery control/settlement lost", e.View())
			}
			if probe.reads.Load() != 1 || g.published.Load() != 1 || reviews.creates.Load() != 1 || reviews.updates.Load() != 0 {
				t.Fatal("delivery inspection repeated native writing")
			}
		})
	}
}

// A host notification error follows a durable delivery. Exact retries, including
// after restart and with unavailable remote reads, re-notify from that receipt.
func TestCodeDeliveryNotificationFailureKeepsOriginalReceipt(t *testing.T) {
	h, reviews, g := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	if err := h.r.Review(t.Context(), "review-one", h.r.Worker(), h.r.Snapshot().Revision, in); err != nil {
		t.Fatal(err)
	}
	probe := &deliveryReviewReads{Reviews: reviews}
	h.r.host.Code.Reviews = probe
	input := deliveryReferences(h, "review-one")
	revision := h.r.Snapshot().Revision
	notificationErr := errors.New("delivery notification unavailable")
	var fail atomic.Bool
	fail.Store(true)
	var notifications atomic.Int32
	h.r.host.DeliveryReady = func(_ context.Context, e Execution) error {
		notifications.Add(1)
		raw, err := os.ReadFile(h.journal)
		var saved Execution
		if err != nil || json.Unmarshal(raw, &saved) != nil || saved.DeliveryID != "delivery-one" || !reflect.DeepEqual(saved.Delivery, e.Delivery) {
			t.Error("delivery notification preceded persistence", err)
		}
		if fail.Load() {
			return notificationErr
		}
		return nil
	}
	if err := h.r.DeliverReferences(t.Context(), "delivery-one", "author", revision, "", input); !errors.Is(err, notificationErr) {
		t.Fatal(err)
	}
	before := h.r.Snapshot()
	if before.DeliveryID != "delivery-one" || len(before.DeliveryVersions) != 1 {
		t.Fatal("notification error lost delivery", before.View())
	}
	probe.unavailable.Store(true)
	fail.Store(false)
	if err := h.r.DeliverRevision(t.Context(), "delivery-one", "author", revision, "", *before.Delivery); err != nil {
		t.Fatal("full receipt retry", err)
	}
	raw, err := os.ReadFile(h.journal)
	var saved Execution
	if err != nil || json.Unmarshal(raw, &saved) != nil {
		t.Fatal("read saved delivery", err)
	}
	old := h.r
	crashMergeRunner(old)
	// This is the publication/Review fixture, without merge/completion services.
	// Restore through the same step-level constructor used by that fixture.
	restored, err := newRunner(old.definition, saved, old.facts, nil, nil, old.host)
	if err != nil {
		t.Fatal(err)
	}
	h.r = restored
	if err := h.r.DeliverReferences(t.Context(), "delivery-one", "author", revision, "", input); err != nil {
		t.Fatal("reference receipt retry after restart", err)
	}
	after := h.r.Snapshot()
	if !reflect.DeepEqual(before.DeliveryVersions, after.DeliveryVersions) || before.AcceptanceEpoch != after.AcceptanceEpoch || notifications.Load() != 3 || probe.reads.Load() != 1 || g.published.Load() != 1 || reviews.creates.Load() != 1 {
		t.Fatal("saved retry changed original delivery or repeated I/O", after.View())
	}
}
