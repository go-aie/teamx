package room

import (
	"context"
	"errors"
	"flag"
	"io"
	"strings"

	"github.com/go-aie/teamx/internal/app/platforms"
)

// Private Git helper, independent of the agent tools catalog and glab. It never
// prints a token except as the password answer on Git's private askpass pipe.
func runWorkspaceGitCLI(ctx context.Context, args []string, stdout, stderr io.Writer, env func(string) string, catalog *platforms.Catalog) error {
	if env("TEAMX_TOOL_CONTRACT") == sharedToolsContract {
		return hostToolUnavailable("managed_repository")
	}
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		return writeOutput(stdout, []byte("Usage: teamx workspace-git fetch|push|ls-remote [refs] [--prune|--tags|--dry-run|--force-with-lease|--delete|--heads]\nThe service uses the current member Workspace and bound repository. Each command uses the selected backend authorization and is bounded to 5 minutes.\n"))
	}
	if len(args) == 0 {
		return errors.New("usage: teamx workspace-git askpass --binding FILE PROMPT")
	}
	if args[0] == "fetch" || args[0] == "push" || args[0] == "ls-remote" {
		return runToolsCLI(ctx, append([]string{"run", "workspace-git"}, args...), strings.NewReader(""), stdout, stderr, env)
	}
	command, args := args[0], args[1:]
	if command != "askpass" {
		return errors.New("unknown workspace Git helper")
	}
	flags := flag.NewFlagSet("workspace-git askpass", flag.ContinueOnError)
	flags.SetOutput(stderr)
	binding := flags.String("binding", "", "private workspace binding file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("workspace askpass requires one Git prompt")
	}
	app, ok := catalog.AskpassApplication()
	if !ok || app.Askpass == nil {
		return ErrRequest
	}
	answer, err := app.Askpass(ctx, *binding, flags.Arg(0), env)
	if err != nil {
		return err
	}
	return writeOutput(stdout, []byte(answer+"\n"))
}
