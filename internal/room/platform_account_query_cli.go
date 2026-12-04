package room

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/go-aie/teamx/internal/app/platforms"
)

func runAccountQueryCLI(ctx context.Context, args []string, stdout, stderr io.Writer, env func(string) string, h *http.Client, cmd platforms.QueryCommand) error {
	f := flag.NewFlagSet("platforms "+cmd.Name, flag.ContinueOnError)
	f.SetOutput(stderr)
	f.Usage = func() { _ = writeOutput(stdout, []byte(cmd.Help)); f.PrintDefaults() }
	build := cmd.Configure(f)
	_ = f.Bool("json", true, "JSON output")
	if err := f.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if f.NArg() != 0 || build == nil {
		return ErrRequest
	}
	endpoint := strings.TrimRight(env("TEAMX_ENDPOINT"), "/")
	if endpoint == "" {
		return fmt.Errorf("platform member commands require bound Agent context")
	}
	client := cliClient{endpoint: endpoint, http: h}
	id, err := client.identity(ctx, "", env)
	if err != nil {
		return err
	}
	if id.Caller.Kind != "agent" {
		return ErrIdentity
	}
	var result json.RawMessage
	if err = client.request(ctx, cmd.Path, build(platforms.QueryIdentity{ServiceInfo: id.ServiceInfo, Caller: id.Caller}), &result); err != nil {
		return fmt.Errorf("operation_id= source_seq=0; query member status and get before retry: %w", err)
	}
	return writeJSON(stdout, result)
}
