package room

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

const taskSetUsage = `Usage: teamx collaboration tasks ACTION [--room ROOM] [--endpoint URL] [flags]
Built-in task sets belong to the current human and source conversation. No repository, execution or startup authorization is involved.
`
const taskMaterialHelp = `Collaboration Lead and Worker: material [--path assets/FILE] writes frozen Markdown or exact attachment bytes. The Worker receives shared and assigned text.
`
const taskDraftHelp = `Source Agent: use the human request sequence and a stable ID.
teamx collaboration tasks create --source-seq 1 --id export-draft` + taskDraftExample
const taskLocalDraftHelp = `New plan for the current request. For revisions use open --edit, then save.
teamx collaboration tasks create` + taskDraftExample
const taskDraftExample = ` --input - <<'JSON'
{"title":"Export","tasks":[{"key":"api","title":"API","body":"Generate CSV.","acceptance":"Preserve column order."},{"key":"verify","title":"Check CSV","body":"Verify headers.","depends_on":["api"],"acceptance":"Empty results include headers."}]}
JSON
List each task once. Preserve source keys. Put acceptance criteria in the acceptance string. Put all direct prerequisites in depends_on (A → B means B lists A). Omit for independent tasks.
The receipt confirms the private card. No lookup or repost needed.
`
const taskReadHelp = `Original private conversation only. Use the follow-up message sequence.
  open --source-seq SEQ`
const taskLocalOpenHelp = `  open`
const taskReadOptions = ` [--version N] [--task KEY | --path FILE]
Open reads the plan bound at send time. For questions read with --task KEY or --path (existing package path), then answer with send. Check explicit versions with --version. Use --offset NEXT_OFFSET to continue Markdown. Assets return raw bytes. To switch, the human replies to the creation request or names 《exact title》.
`
const taskEditHelp = `  open --edit
Only for requested revisions in the current turn. Edit only the returned copy with native tools. Keep unrelated files intact. If blocked, report the problem with send. Do not create a replacement or edit project files.
  save [--delete PATH ...]
Once all edits succeed, run the save command returned by open this turn. An unchanged save also closes the copy. Remove and list each explicitly requested deletion. Questions and trial edits never authorize save. TeamX shows the result under the revision request. Answer subsequent questions with send. Retry the same input in this turn only.
`
const taskMoreHelp = `For earlier receipts, recovery, multiple requests or several drafts from one request see tasks save --help.
`
const taskRequestHelp = `A published receipt confirms a new version for that request. An unchanged receipt means no new version.
For multiple requests this turn add --source-seq SEQ for the relevant human message. Never use the creation message to open a later revision. For multiple drafts from one request use a distinct stable --id from the first create onward. Never switch between default and named creates for one request.
Across turns use the original --source-seq and unchanged input to check a create or save receipt, including the original ID if supplied and any deletion list. Never retry against a new message.
Inspect unsaved_requests with open --recover OLD_SEQ [--path FILE]. Only on request resume with --edit or discard --recover OLD_SEQ. Compare changed bases before editing.
`
const taskSetHelp = taskSetUsage + taskMaterialHelp + taskDraftHelp + taskReadHelp + "\nLocal DSH: omit --source-seq for a single current request.\n" + taskLocalOpenHelp + taskReadOptions + taskEditHelp + taskRequestHelp + `Human only: specify --room ROOM. Omit --source-seq. Open 任务 in the conversation menu to review.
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

func taskHelpFor(env func(string) string, action string) string {
	if env("TEAMX_ASSIGNMENT_ID") != "" || env("TEAMX_TASK_HELP") == "material" {
		return taskSetUsage + taskMaterialHelp
	}
	if env("TEAMX_AGENT_ID") == "" && env("TEAMX_MEMBERSHIP_ID") == "" {
		return taskSetHelp
	}
	text := taskSetUsage + taskDraftHelp
	switch env("TEAMX_TASK_HELP") {
	case "edit":
		switch action {
		case "create":
			return taskSetUsage + taskLocalDraftHelp + taskMoreHelp
		case "save", "discard":
			return taskSetUsage + taskEditHelp + taskRequestHelp
		case "open":
			return taskSetUsage + taskLocalOpenHelp + taskReadOptions + taskEditHelp + taskMoreHelp
		}
		return taskSetUsage + taskLocalDraftHelp + taskLocalOpenHelp + taskReadOptions + taskEditHelp + taskMoreHelp
	case "read":
		return text + taskReadHelp + taskReadOptions
	default:
		return text
	}
}

func invalidSaveArgs(reason string) error {
	return invalidField("save", "本次命令未发出保存请求。"+reason+"。请按 open --edit 返回的 collaboration tasks save 命令核对参数，无需传目录。如有 --delete 清单请原样保留。")
}

func taskSetCLI(ctx context.Context, args []string, stdin io.Reader, out, stderr io.Writer, env func(string) string) error {
	if len(args) == 0 {
		return writeOutput(out, []byte(taskHelpFor(env, "")))
	}
	// The public CLI already scoped canonical help in localCLIHelp.
	// Direct command dispatch must also support environment-free help.
	if args[0] == "--help" || args[0] == "-h" {
		return writeOutput(out, []byte(taskSetHelp))
	}
	q := taskSetRequest{Action: args[0]}
	flags := flag.NewFlagSet("collaboration tasks", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, taskHelpFor(env, q.Action)) }
	if q.Action == "open" || q.Action == "save" || q.Action == "create" || q.Action == "discard" {
		flags.Bool("json", true, "write JSON")
	}
	endpoint := flags.String("endpoint", env("TEAMX_ENDPOINT"), "TeamX endpoint")
	room := flags.String("room", env("TEAMX_ROOM_ID"), "room")
	flags.StringVar(&q.Operation, "id", "", "operation ID")
	flags.StringVar(&q.ID, "set", "", "task set")
	flags.Uint64Var(&q.Version, "version", 0, "definition version")
	flags.Uint64Var(&q.Expected, "revision", 0, "expected revision")
	flags.Uint64Var(&q.SourceSeq, "source-seq", 0, "human message")
	flags.StringVar(&q.Task, "task", "", "task key")
	flags.StringVar(&q.Reason, "reason", "", "cancellation reason")
	flags.Uint64Var(&q.Recover, "recover", 0, "unsaved request sequence")
	flags.Func("delete", "explicitly deleted package path (repeatable)", func(name string) error {
		q.Delete = append(q.Delete, name)
		return nil
	})
	flags.BoolVar(&q.Edit, "edit", false, "prepare temporary copy")
	flags.IntVar(&q.Offset, "offset", 0, "continuation byte offset")
	flags.StringVar(&q.Path, "path", "", "file in package")
	input := flags.String("input", "", "task plan JSON")
	archive := flags.String("zip", "", "package ZIP")
	if q.Action == "save" {
		// flag otherwise prints the error and full help before the CLI reports it again.
		flags.SetOutput(io.Discard)
		flags.Usage = func() {}
		if err := flags.Parse(args[1:]); err != nil {
			if err == flag.ErrHelp {
				return writeOutput(out, []byte(taskHelpFor(env, q.Action)))
			}
			return invalidSaveArgs(err.Error())
		}
		if flags.NArg() != 0 {
			return invalidSaveArgs("不接受位置参数")
		}
	} else if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	// Reject unrelated save arguments before reading any file or stdin.
	// The editable directory and the operation key are both owned by Room.
	var flagErr error
	flags.Visit(func(f *flag.Flag) {
		switch {
		case q.Action == "save" && f.Name == "source-seq" && q.SourceSeq == 0:
			flagErr = invalidSaveArgs("--source-seq 必须是原改稿消息的正整数序号")
		case f.Name == "source-seq" && q.SourceSeq == 0:
			flagErr = invalidField(f.Name, "use a positive human message sequence or omit the flag")
		case q.Action == "open" && f.Name == "json" && strings.HasPrefix(q.Path, "assets/"):
			flagErr = invalidField("json", "attachments return raw bytes, omit --json")
		case q.Action == "material" && f.Name != "path":
			flagErr = ErrRequest
		case q.Action == "save":
			switch f.Name {
			case "endpoint", "room", "source-seq", "delete", "json":
			default:
				flagErr = invalidSaveArgs("不支持 --" + f.Name)
			}
		}
	})
	if flagErr != nil {
		return flagErr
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
				if q.Action == "create" && q.SourceSeq != 0 {
					return fmt.Errorf("%w. No create request sent. Correct only the plan JSON using tasks create --help. Keep the original --source-seq %d and --id if supplied", err, q.SourceSeq)
				}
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
	if q.Action == "open" && strings.HasPrefix(q.Path, "assets/") || q.Action == "export" || q.Action == "file" || q.Action == "material" {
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
