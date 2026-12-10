package room

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platforms"

	"github.com/go-aie/teamx/internal/platform/notification"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const platformMemberHelp = `Usage:
  teamx platforms member notifications --platform-id ID --source-seq SEQ --enabled true|false
  teamx platforms member tool --platform-id ID --source-seq SEQ --enabled true|false
  teamx platforms member get --platform-id ID [--platform-version V]
  teamx platforms member notifications --help
  teamx platforms member tool --help
  teamx platforms member status --operation-id ID | --source-seq SEQ

Pure switches need no preliminary get/status, versions or client operation ID.
Tools restore exact saved grants only; initial setup/expanded grants use tool --help.
First enable follows the selected provider prerequisites and defaults in platforms skill.
For source/range/filter edits, see notifications --help. Selection cards use
platforms skill --topic selection. Notification switches use platforms skill
--topic notifications; tool switches, setup and grants use platforms skill --topic tools.
Connection, authorization and complex source edits use complete platforms skill.
`

func platformMemberActionHelp(action string) string {
	switch action {
	case "notifications":
		return `Usage:
  teamx platforms member notifications --platform-id ID --source-seq SEQ --enabled true|false
  teamx platforms member notifications --platform-id ID --source-seq SEQ --platform-version V --notification-version N --operation-id ID [source/range/filter flags]

Pure switches observe current state and recover the original receipt in one call.
Use the original human seq; do not generate an operation ID or first get/status.
First enable follows the selected provider prerequisites in the complete platforms skill.
Existing settings retain sources, filters and
reception start. No source in saved settings requires an explicit source choice.
Historical receipts describe that operation, not necessarily current settings.
Customization requires all three observed fields (notification-version 0 means
absent). Any supplied version/operation-id selects complete mode. Preserve stale
observations on conflict; inspect unknown/partial receipts, never replay them.
Omitted source fields are preserved; first customization enables only requested
sources. Explicit enabled false overrides source enables. Collect all fields for
the same account/source in one operation. A pure switch may restore both sources;
single-source enable must not silently awaken another dormant source.
Independent selected sources accept --notification-channel CHANNEL and
--notification-config JSON in complete mode. Use the exact native schema from
platforms skill; configuration cannot select another account or target.
Only a confirmed selection that supplies a complete native notification config
may bind --selection-operation-id ID and --selection-result-version V, together
with --notification-channel and --notification-config and the original deterministic
application operation ID. These flags do not apply to Scion repository choices,
Lark group ranges, GitLab project patches or account choices. Never combine them
with --enabled or source/range/filter flags. For Scion, use the confirmed repository
in the complete edit command above, without selection binding flags.
Inspect the existing member receipt before retry; selection acknowledgement does
not apply configuration. Invalid parameter combinations save no configuration;
they do not indicate platform downtime. Timeouts and unknown/partial results need
the original receipt and authoritative settings; never replace the ID or replay.
Native scope, filter, ID and first-use rules are in the selected provider's complete platforms skill. Pending/errors use existing settings retry-apply recovery. Tools and external writes are separate.
For pure switch recovery read platforms skill --topic notifications; for a card
read platforms skill --topic selection. Complex edits use complete platforms skill.

Flags:
`
	case "get":
		return "Usage: teamx platforms member get --platform-id ID [--platform-version V]\n\nOmit version to read current verified account/configuration; explicit V must be nonzero and current. This read creates no subscription, receipt or reception start.\n\nFlags:\n"
	case "tool":
		return `Usage:
  teamx platforms member tool --platform-id ID --source-seq SEQ --enabled true|false
  teamx platforms member tool --platform-id ID --platform-version V --operation-id ID --source-seq SEQ --enabled true|false [--binding-revision N] [--action OP ...]

The short switch restores only an exact saved binding and grants, with no get/status
or client operation ID. Retain the original human seq. No saved binding, missing
authorization or a replaced account requires the complete workflow; never infer
defaults or expand the original human request. Disable retains dormant grants
and waits for active calls.
Any explicit version, binding-revision, operation-id or action selects complete
mode, requiring platform-version and operation-id. Initial grants and defaults follow the selected provider; use explicit actions
for a limited grant request when supported.
Preserve stale observations on conflict. Historical receipts describe that step,
not current settings. Unknown results require original status inspection, never
automatic replay. Tool grants do not authorize business writes or notifications.
Read platforms skill --topic tools directly for switches, initial setup, grants
and recovery. Connection/authorization repair uses the complete platforms skill
only when its guidance is missing.

Flags:
`
	case "status":
		return "Usage: teamx platforms member status --operation-id ID | --source-seq SEQ\n\nRead original member configuration receipts; this command never reapplies them.\n\nFlags:\n"

	default:
		return platformMemberHelp
	}
}

func runPlatformMemberCLIWithCatalog(ctx context.Context, args []string, stdout, stderr io.Writer, env func(string) string, h *http.Client, catalogs ...*platforms.Catalog) error {
	var catalog *platforms.Catalog
	if len(catalogs) > 0 {
		catalog = catalogs[0]
	}
	if len(args) > 0 {
		if cmd, ok := catalog.QueryCommand(args[0]); ok {
			return runAccountQueryCLI(ctx, args[1:], stdout, stderr, env, h, cmd)
		}
	}
	var nativeFlags []func() *notification.RepositoryPatch
	var groupFlags []func() json.RawMessage
	action := args[0]
	args = args[1:]
	if action == "member" {
		if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
			return writeOutput(stdout, []byte(platformMemberHelp))
		}
		action, args = args[0], args[1:]
		if action != "get" && action != "notifications" && action != "tool" && action != "status" {
			return ErrRequest
		}
	}
	f := flag.NewFlagSet("platforms "+action, flag.ContinueOnError)
	f.SetOutput(stderr)
	f.Usage = func() {
		_ = writeOutput(stdout, []byte(platformMemberActionHelp(action)))
		f.PrintDefaults()
	}
	req := platformMemberRequest{}
	in := platformMemberInput{}
	if action != "status" {
		f.StringVar(&in.PlatformID, "platform-id", "", "exact verified connection ID")
		f.Uint64Var(&in.PlatformVersion, "platform-version", 0, "observed connection version")
		req.Input = &in
	}
	if action == "status" || action == "notifications" || action == "tool" {
		f.StringVar(&req.OperationID, "operation-id", "", "stable configuration operation ID")
		f.Uint64Var(&req.SourceSeq, "source-seq", 0, "original human Room message sequence")
	}
	if action == "notifications" || action == "tool" {
		// A value is required so omitted and explicit false remain distinct.
		f.Func("enabled", "true or false", func(s string) error {
			if s != "true" && s != "false" {
				return ErrRequest
			}
			v, err := strconv.ParseBool(s)
			in.Enabled = &v
			return err
		})
	}
	if action == "notifications" {
		ref := func() *platforms.SelectionResultReference {
			if in.Selection == nil {
				in.Selection = &platforms.SelectionResultReference{}
			}
			return in.Selection
		}
		f.Func("selection-operation-id", "confirmed complete native config selection ID only; not Scion/Lark/GitLab patches or account choices", func(v string) error { ref().OperationID = v; return nil })
		f.Func("selection-result-version", "exact immutable selection result version", func(v string) error { n, e := strconv.ParseUint(v, 10, 64); ref().ResultVersion = n; return e })
		settings := func() *memberNotificationSettings {
			if in.Notification == nil {
				in.Notification = &memberNotificationSettings{}
			}
			return in.Notification
		}
		f.Func("notification-channel", "selected independent source channel (complete mode)", func(v string) error { settings().Channel = v; return nil })
		f.Func("notification-config", "strict selected-source config JSON; use platforms skill for its schema (complete mode)", func(v string) error {
			if len(v) > 32<<10 || !json.Valid([]byte(v)) {
				return ErrRequest
			}
			settings().Config = json.RawMessage(v)
			return nil
		})
		for _, d := range catalog.Definitions() {
			for _, source := range d.Sources {
				if source.Application != nil && source.Application.LegacyMember != nil {
					collect := source.Application.LegacyMember.ConfigureFlags(f)
					nativeFlags = append(nativeFlags, collect)
				}
			}
		}
		for _, d := range catalog.Definitions() {
			if d.NotificationGroup != nil {
				groupFlags = append(groupFlags, d.NotificationGroup.ConfigureMemberFlags(f))
			}
		}
		f.Uint64Var(&in.NotificationVersion, "notification-version", 0, "required observed exact subscription version (explicit 0 if absent)")
		for _, d := range catalog.Definitions() {
			for _, source := range d.Sources {
				if source.Application != nil && source.Application.Range != nil {
					groupFlags = append(groupFlags, source.Application.Range.ConfigureFlags(f))
				}
			}
		}

	}
	if action == "tool" {
		f.Func("action", "selected action to add in complete mode; repeat; omitted in complete mode adds defaults", func(op string) error { in.Actions = append(in.Actions, op); return nil })
		f.Func("binding-revision", "optional observed exact binding revision; explicit 0 means never configured", func(s string) error {
			v, err := strconv.ParseUint(s, 10, 64)
			if err == nil {
				in.ExpectedBindingRevision = &v
			}
			return err
		})
	}
	_ = f.Bool("json", true, "JSON output")
	if err := f.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	for _, collect := range groupFlags {
		if err := json.Unmarshal(collect(), &in); err != nil {
			return ErrRequest
		}
	}

	for _, collect := range nativeFlags {
		if patch := collect(); patch != nil {
			in.Scion = patch
		}
	}

	if f.NArg() != 0 {
		return ErrRequest
	}
	present := map[string]bool{}
	f.Visit(func(f *flag.Flag) { present[f.Name] = true })
	if action == "tool" {
		full := present["platform-version"] || present["binding-revision"] || present["operation-id"] || present["action"]
		if full {
			for _, name := range []string{"platform-version", "operation-id"} {
				if !present[name] {
					return invalidField(name, "complete tool mode requires --platform-version and --operation-id")
				}
			}
		} else {
			if in.Enabled == nil {
				return invalidField("enabled", "short tool command requires explicit --enabled true|false")
			}
			req.ObserveCurrent = true
		}
	}
	if action == "notifications" {
		if err := validatePlatformMemberSelectionInput(in); err != nil {
			return err
		}
		if in.Selection != nil {
			for name := range present {
				switch name {
				case "platform-id", "platform-version", "notification-version", "operation-id", "source-seq", "selection-operation-id", "selection-result-version", "notification-channel", "notification-config", "json":
				default:
					return invalidMemberSelectionCombination(name)
				}
			}
		}
		full := present["platform-version"] || present["notification-version"] || present["operation-id"]
		if full {
			for _, name := range []string{"platform-version", "notification-version", "operation-id"} {
				if !present[name] {
					return invalidField(name, "complete mode requires --platform-version, --notification-version (explicit 0 if absent), and --operation-id")
				}
			}
		} else {
			for name := range present {
				if name != "platform-id" && name != "source-seq" && name != "enabled" && name != "json" {
					return invalidField(name, "source/range/filter edits require complete observed versions and operation ID")
				}
			}
			if in.Enabled == nil {
				return invalidField("enabled", "short notification command requires explicit --enabled true|false")
			}
			req.ObserveCurrent = true
		}
	}
	if action == "get" {
		if present["platform-version"] && in.PlatformVersion == 0 {
			return invalidField("platform-version", "explicit platform version must be nonzero; omit to read current state")
		}
		req.ObserveCurrent = !present["platform-version"]
	}
	endpoint := strings.TrimRight(env("TEAMX_ENDPOINT"), "/")
	if endpoint == "" {
		return fmt.Errorf("platform member commands require bound Agent context")
	}
	client := cliClient{endpoint: endpoint, http: h}
	identity, err := client.identity(ctx, "", env)
	if err != nil {
		return err
	}
	if identity.Caller.Kind != "agent" {
		return ErrIdentity
	}
	req.ServiceInfo, req.Caller = identity.ServiceInfo, identity.Caller
	path := "/v1/platforms/member/" + action
	var result json.RawMessage // Preserve uint64 source sequences and revisions exactly.
	var wire any = req
	if req.ObserveCurrent {
		// Only the short form crosses HTTP: zero observed versions must be absent,
		// while complete requests keep explicit notification_version=0.
		wire = struct {
			platformMemberRequest
			Input struct {
				PlatformID string `json:"platform_id"`
				Enabled    *bool  `json:"enabled,omitempty"`
			} `json:"input"`
		}{platformMemberRequest: req, Input: struct {
			PlatformID string `json:"platform_id"`
			Enabled    *bool  `json:"enabled,omitempty"`
		}{in.PlatformID, in.Enabled}}
	}
	if err := client.request(ctx, path, wire, &result); err != nil {
		if action == "get" {
			return fmt.Errorf("platform_id=%s; inspect the exact platform connection: %w", in.PlatformID, err)
		}
		if req.ObserveCurrent && (action == "notifications" || action == "tool") {
			return fmt.Errorf("platform_id=%s source_seq=%d; inspect member status by the original source-seq; never automatically retry conflicts or unknown submissions: %w", in.PlatformID, req.SourceSeq, err)
		}
		return fmt.Errorf("operation_id=%s source_seq=%d; query member status and get before retry: %w", req.OperationID, req.SourceSeq, err)
	}
	return writeJSON(stdout, result)
}
