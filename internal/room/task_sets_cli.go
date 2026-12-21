package room

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

const taskSetHelp = `Usage: teamx collaboration tasks ACTION [--room ROOM] [--endpoint URL] [flags]
Built-in task sets belong to the current human and source conversation. No repository, execution or startup authorization is involved.
Collaboration Lead and Worker: material [--path assets/FILE] writes frozen Markdown or exact attachment bytes. The Worker receives shared and assigned text.
Source Agent: create only, using the original visible human message and a stable operation ID. The returned task_set, version, count and digest confirm the saved draft. Do not call list or get before or after creating it. Only the human can inspect or edit drafts. TeamX shows the requester a private card automatically. No card call or full plan repost is needed. Answer requested questions without disclosing private details in a shared Room.
teamx collaboration tasks create --source-seq 1 --id export-draft --input - <<'JSON'
{"title":"Export","tasks":[{"key":"api","title":"API","body":"Generate CSV."},{"key":"verify","title":"Check CSV","body":"Verify headers.","depends_on":["api"],"acceptance":"Empty results include headers."}]}
JSON
Human only: specify --room ROOM. Omit --source-seq. Open 任务 in the conversation menu to review.
  list
  get --set SET
  create --id ID (--input PLAN.json|- | --zip PACKAGE.zip)
  update --set SET --revision REV (--input PLAN.json|- | --zip PACKAGE.zip)
  file --set SET --version VERSION --path tasks/001.md
  export --set SET --version VERSION > package.zip
  copy --set SET --version VERSION --id ID
  complete --set SET --revision REV --task KEY
  cancel --set SET --revision REV --task KEY --reason TEXT
  archive --set SET --revision REV
--input reads the task_plan object itself. An update replaces the whole package, including assets. ZIP root contains README.md, tasks/*.md and optional assets/. File and export write exact bytes to stdout. version identifies immutable content, revision includes manual changes. After a lost create/copy reply reuse the same ID and content. For other changes read get before retrying. Never overwrite a conflicting revision.
`

func taskSetCLI(ctx context.Context, args []string, stdin io.Reader, out, stderr io.Writer, env func(string) string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return writeOutput(out, []byte(taskSetHelp))
	}
	q := taskSetRequest{Action: args[0]}
	flags := flag.NewFlagSet("collaboration tasks", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, taskSetHelp) }
	endpoint := flags.String("endpoint", env("TEAMX_ENDPOINT"), "TeamX endpoint")
	room := flags.String("room", env("TEAMX_ROOM_ID"), "room")
	flags.StringVar(&q.Operation, "id", "", "operation ID")
	flags.StringVar(&q.ID, "set", "", "task set")
	flags.Uint64Var(&q.Version, "version", 0, "definition version")
	flags.Uint64Var(&q.Expected, "revision", 0, "expected revision")
	flags.Uint64Var(&q.SourceSeq, "source-seq", 0, "human message")
	flags.StringVar(&q.Task, "task", "", "task key")
	flags.StringVar(&q.Reason, "reason", "", "cancellation reason")
	flags.StringVar(&q.Path, "path", "", "file in package")
	input := flags.String("input", "", "task plan JSON")
	archive := flags.String("zip", "", "package ZIP")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if q.Action == "material" {
		invalid := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "path" {
				invalid = true
			}
		})
		if invalid {
			return ErrRequest
		}
	}
	if flags.NArg() != 0 || *input != "" && *archive != "" {
		return ErrRequest
	}
	if *input != "" || *archive != "" {
		path, limit := *input, int64(taskSetRequestLimit)
		if *archive != "" {
			path, limit = *archive, localtasks.MaxArchiveBytes
		}
		if path != "-" {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			stdin = f
		}
		data, err := io.ReadAll(io.LimitReader(stdin, limit+1))
		if err != nil {
			return err
		}
		if int64(len(data)) > limit {
			return invalidField("input", "task package too large")
		}
		if *archive != "" {
			q.ZIP = data
		} else {
			if err := decodeRequestJSON(string(data), &q.Plan); err != nil {
				return err
			}
		}
	}
	if *endpoint == "" {
		*endpoint = "http://127.0.0.1:8088"
	}
	c := cliClient{endpoint: *endpoint, http: &http.Client{}}
	id, err := c.identity(ctx, *room, env)
	if err != nil {
		return err
	}
	q.Caller, q.ServiceInfo = id.Caller, id.ServiceInfo
	if q.Action == "export" || q.Action == "file" || q.Action == "material" {
		var f taskSetFile
		if err := c.request(ctx, taskSetsPath, q, &f); err != nil {
			return err
		}
		return writeOutput(out, f.Data)
	}
	var response json.RawMessage
	if err := c.request(ctx, taskSetsPath, q, &response); err != nil {
		return err
	}
	return writeOutput(out, response)
}
