package room

import (
	"context"
	"io"
	"net/http"
)

func runPlatformConnectWithClient(ctx context.Context, args []string, stdout, stderr io.Writer, env func(string) string, h *http.Client) error {
	catalog := defaultPlatformCatalog()
	if len(args) > 0 {
		if cmd, ok := catalog.QueryCommand(args[0]); ok {
			return runAccountQueryCLI(ctx, args[1:], stdout, stderr, env, h, cmd)
		}
	}
	return runPlatformConnectClient(ctx, args, stdout, stderr, env, h, catalog)
}

type gitlabProjectsRequest struct {
	ServiceEpoch string `json:"service_epoch"`
	RoomIdentity
	Caller          Caller `json:"caller"`
	PlatformID      string `json:"platform_id"`
	PlatformVersion uint64 `json:"platform_version"`
	Search          string `json:"search,omitempty"`
	Page            int    `json:"page,omitempty"`
}
