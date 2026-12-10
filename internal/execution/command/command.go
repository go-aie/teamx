// Package command describes a synchronous, explicitly selected command backend.
// Admission, credentials and business outcomes belong to the caller.
package command

import (
	"context"
	"io"
)

type Request struct {
	Executable                       string
	Args                             []string
	Directory                        string
	Environment                      []string
	ReadPaths, WritePaths, Endpoints []string
	Stdin                            io.Reader
	Stdout, Stderr                   io.Writer
}

type Result struct {
	ExitCode int    `json:"exit_code"`
	Signal   string `json:"signal,omitempty"`
	Failure  string `json:"failure,omitempty"`
	Settled  bool   `json:"settled"`
}

// Run returns only after processes, proxies and I/O have actually settled.
// Losing settlement evidence must retain the original caller and its resources.
type Run func(context.Context, Request) Result

// Observation belongs to the existing preparation owner. It contains no command,
// arguments or credentials. Receipt is a host-only settlement file.
type Observation struct {
	Phase     string `json:"phase"`
	PID       int    `json:"pid,omitempty"`
	BootID    string `json:"boot_id,omitempty"`
	StartTime string `json:"start_time,omitempty"`
	Receipt   string `json:"receipt,omitempty"`
}

type observerKey struct{}
type Observer func(Observation) error

func WithObserver(ctx context.Context, observer Observer) context.Context {
	return context.WithValue(ctx, observerKey{}, observer)
}

func observe(ctx context.Context, o Observation) error {
	if fn, ok := ctx.Value(observerKey{}).(Observer); ok {
		return fn(o)
	}
	return nil
}

func Observed(ctx context.Context) bool { _, ok := ctx.Value(observerKey{}).(Observer); return ok }
