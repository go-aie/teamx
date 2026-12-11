package lark

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/go-aie/teamx/internal/app/platformtools"
)

type toolRuntime struct{ host platformtools.Host }

func BindTool(host platformtools.Host) platformtools.Runtime { return toolRuntime{host} }

func actionHelp(args []string) (string, bool) {
	if len(args) == 2 && args[0] == "actions" && (args[1] == "--help" || args[1] == "-h") {
		return "", true
	}
	if len(args) == 3 && args[0] == "actions" && (args[1] == "resolve" || args[1] == "execute") && (args[2] == "--help" || args[2] == "-h") {
		return args[1], true
	}
	return "", false
}
func (toolRuntime) Help(args []string) bool {
	_, action := actionHelp(args)
	return len(args) == 0 || len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") || action || len(args) == 2 && (args[0] == "read" || args[0] == "docs") && (args[1] == "--help" || args[1] == "-h") || len(args) == 3 && args[0] == "docs" && args[1] == "fetch" && (args[2] == "--help" || args[2] == "-h")
}
func toolHelp(entry string) string {
	return fmt.Sprintf("Usage:\n  teamx tools run %[1]s read --object REF --target REF [--scope content|context] [--cursor CURSOR] [--json]\n  teamx tools run %[1]s docs fetch --url HTTPS_URL [--json]\n  teamx actions resolve --tool %[1]s --request JSON\n  teamx actions execute --tool %[1]s --request JSON\nRead a saved target on this exact bound account; content is the default scope. Context is bounded to +/-5 minutes and 25 messages per page. Continue with --cursor NEXT and the same entry, object, target and scope when next is present; incomplete without next indicates a limit or failure, not another page. Attachments are not read.\nDocs fetch reads a /docx/ or /wiki/ URL directly on this account, without Inbox or saved refs. Returns Markdown in data.document.content with original reference_map/tips. Full-document read; selection anchors are ignored. complete=false preserves upstream warnings; output_limit returns no partial content. Images, attachments and embedded sheets are not downloaded or expanded. Document permissions are independent of messages; follow next_action on failure without switching accounts.\nUse root actions resolve/execute --help for parameters and examples. Reuse a verified target and valid contract; resolve only when missing, ambiguous or invalidated. Query receipts with teamx actions read --id ID (read-only, including during Session recovery). Nested actions resolve/execute remain available. Arbitrary CLI commands and authentication are unavailable.\n", entry)
}
func invalid(field, message string) error {
	return &platformtools.Diagnostic{Field: field, Reason: "invalid_tool_arguments", Outcome: "not_applied", Message: message,
		Hint: "Correct the named argument using tools run ENTRY --help; no platform call was made. Do not retry unchanged arguments or switch accounts."}
}
func validRef(s string) bool {
	if !strings.HasPrefix(s, "ref_") {
		return false
	}
	b, err := hex.DecodeString(strings.TrimPrefix(s, "ref_"))
	return err == nil && len(b) == sha256.Size && s == strings.ToLower(s)
}
func (r toolRuntime) Run(ctx context.Context, entry string, args []string) ([]byte, error) {
	if len(args) > 4096 {
		return nil, invalid("arguments", "too many arguments (maximum 4096)")
	}
	if r.Help(args) {
		if op, ok := actionHelp(args); ok {
			return []byte(r.host.ActionHelp(entry, op)), nil
		}
		return []byte(toolHelp(entry)), nil
	}
	var result json.RawMessage
	var err error
	switch args[0] {
	case "docs":
		if len(args) < 2 || args[1] != "fetch" {
			return nil, invalid("command", "expected docs fetch --url HTTPS_URL; use --help")
		}
		var q platformtools.DocumentRequest
		f := flag.NewFlagSet("docs fetch", flag.ContinueOnError)
		f.SetOutput(io.Discard)
		f.StringVar(&q.URL, "url", "", "HTTPS /docx/ or /wiki/ URL")
		_ = f.Bool("json", true, "JSON output")
		if f.Parse(args[2:]) != nil || f.NArg() != 0 {
			return nil, invalid("arguments", "docs fetch accepts only --url HTTPS_URL and optional --json")
		}
		if q.URL == "" {
			return nil, invalid("url", "expected docs fetch --url HTTPS_URL")
		}
		result, err = r.host.FetchDocument(ctx, q)
	case "read":
		var q platformtools.ReadRequest
		f := flag.NewFlagSet("read", flag.ContinueOnError)
		f.SetOutput(io.Discard)
		f.StringVar(&q.ObjectRef, "object", "", "object_ref")
		f.StringVar(&q.TargetRef, "target", "", "target_ref")
		f.StringVar(&q.Scope, "scope", "content", "content or context")
		f.StringVar(&q.Cursor, "cursor", "", "continuation")
		_ = f.Bool("json", true, "JSON output")
		if f.Parse(args[1:]) != nil || f.NArg() != 0 {
			return nil, invalid("arguments", "read accepts --object REF --target REF, optional --scope content|context, --cursor CURSOR and --json")
		}
		if !validRef(q.ObjectRef) {
			return nil, invalid("object", "--object requires the exact saved object_ref")
		}
		if !validRef(q.TargetRef) {
			return nil, invalid("target", "--target requires the exact saved target_ref")
		}
		if q.Scope != "content" && q.Scope != "context" {
			return nil, invalid("scope", "--scope must be content or context")
		}
		result, err = r.host.Read(ctx, q)
	case "actions":
		if len(args) < 2 || args[1] != "resolve" && args[1] != "execute" {
			return nil, invalid("command", "expected actions resolve or actions execute; use actions --help")
		}
		f := flag.NewFlagSet("actions "+args[1], flag.ContinueOnError)
		f.SetOutput(io.Discard)
		payload := f.String("request", "", "structured request")
		_ = f.Bool("json", true, "JSON output")
		if err := f.Parse(args[2:]); err != nil {
			return nil, invalid("arguments", "actions resolve/execute accepts --request JSON and optional --json")
		}
		if f.NArg() != 0 {
			return nil, invalid("arguments", "unexpected positional arguments; use --help")
		}
		if !json.Valid([]byte(*payload)) {
			return nil, invalid("request", "--request requires one complete JSON request; use actions resolve/execute --help")
		}
		if args[1] == "resolve" {
			result, err = r.host.Resolve(ctx, json.RawMessage(*payload))
		} else {
			result, err = r.host.Execute(ctx, json.RawMessage(*payload))
		}
	default:
		return nil, invalid("command", "expected read, docs fetch, or actions resolve/execute; use --help")
	}
	if err != nil {
		return nil, err
	}
	return append(result, '\n'), nil
}
