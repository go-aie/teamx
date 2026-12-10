//go:build !linux

package command

import "context"

func Main([]string) bool { return false }
func RunSupervised(context.Context, Launch, Request) Result {
	return Result{ExitCode: -1, Failure: "unsupported_isolation_host", Settled: true}
}
