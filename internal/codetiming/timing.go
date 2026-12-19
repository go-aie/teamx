// Package codetiming groups opt-in platform timings by dispatcher step.
// Operation labels must be fixed by the caller. Never log argv or errors.
package codetiming

import (
	"context"
	"log/slog"
	"os"
	"time"
)

type key struct{}
type step struct {
	logger    *slog.Logger
	start     time.Time
	verifying bool
}

func Enabled() bool { return os.Getenv("TEAMX_COLLABORATION_TIMING") == "1" }

func Start(ctx context.Context, assignment string, revision uint64, stage string, fields ...any) context.Context {
	if !Enabled() {
		return ctx
	}
	now := time.Now()
	s := step{logger: slog.With("start_ms", now.UnixMilli(), "assignment", assignment, "revision", revision, "stage", stage), start: now}
	s.logger.With(fields...).InfoContext(ctx, "collaboration begin")
	return context.WithValue(ctx, key{}, s)
}

// Cleanup measures local settlement separately from native calls.
func Cleanup(ctx context.Context, start time.Time, err error) {
	if s, ok := ctx.Value(key{}).(step); ok {
		s.logger.InfoContext(ctx, "collaboration cleanup", "offset", start.Sub(s.start), "elapsed", time.Since(start), "failed", err != nil)
	}
}

// Gate identifies a local refusal before platform I/O. Use fixed labels only.
func Gate(ctx context.Context, reason string) {
	if s, ok := ctx.Value(key{}).(step); ok {
		s.logger.InfoContext(ctx, "collaboration gate", "reason", reason)
	}
}

func End(ctx context.Context, err error) {
	EndAt(ctx, time.Now(), err)
}

// EndAt excludes post-step snapshots and diagnostic formatting from elapsed.
func EndAt(ctx context.Context, end time.Time, err error, fields ...any) {
	if s, ok := ctx.Value(key{}).(step); ok {
		s.logger.With(fields...).InfoContext(ctx, "collaboration dispatch", "elapsed", end.Sub(s.start), "failed", err != nil)
	}
}

// Purpose scopes a fixed caller label to one group of platform calls.
// Never pass task, branch, review or account data as the label.
func Purpose(ctx context.Context, label string) context.Context {
	if s, ok := ctx.Value(key{}).(step); ok {
		s.logger = s.logger.With("purpose", label)
		return context.WithValue(ctx, key{}, s)
	}
	return ctx
}

// Verification marks reads made while inspecting an original write receipt.
func Verification(ctx context.Context) context.Context {
	if s, ok := ctx.Value(key{}).(step); ok && !s.verifying {
		s.verifying = true
		return context.WithValue(ctx, key{}, s)
	}
	return ctx
}

func Record(ctx context.Context, kind, operation string, start time.Time, err error) {
	if s, ok := ctx.Value(key{}).(step); ok {
		if s.verifying && kind == "read" {
			kind = "verify"
		}
		s.logger.InfoContext(ctx, "collaboration platform", "kind", kind, "operation", operation, "offset", start.Sub(s.start), "elapsed", time.Since(start), "failed", err != nil)
	}
}
