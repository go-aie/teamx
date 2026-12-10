package collaboration

import (
	"context"
	"time"
)

const NoProgressInterval = 10 * time.Minute

// Business progress has its own clock. Heartbeats, observation timestamps and
// backend activity neither reset this interval nor imply a successful task.
func (r *Runner) CheckProgress(ctx context.Context, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := &r.record
	if e.Paused || e.CodingEnded() || e.Delivery != nil && e.TechnicalID == "" || e.LastProgressAt.IsZero() || r.host.Attention == nil {
		return nil
	}
	if !e.ProgressAlertPending && now.Sub(e.LastProgressAt) < NoProgressInterval {
		return nil
	}
	if e.ProgressAlerted && !e.ProgressAlertPending {
		return nil
	}
	if !e.ProgressAlertPending {
		e.ProgressAlertPending = true
		if err := r.save(); err != nil {
			return err
		}
	}
	if err := r.host.Attention(ctx, *e); err != nil {
		return err
	}
	e.ProgressAlertPending = false
	e.ProgressAlerted = true
	return r.save()
}
