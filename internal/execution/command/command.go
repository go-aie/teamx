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
