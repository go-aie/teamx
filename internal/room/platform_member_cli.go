package room

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platforms"

	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const platformMemberHelp = `Usage:
  teamx platforms member notifications --platform-id ID --source-seq SEQ --enabled true|false
  teamx platforms member tool --platform-id ID --source-seq SEQ --enabled true|false
  teamx platforms member get --platform-id ID [--platform-version V]
  teamx platforms member notifications [--provider PROVIDER] --help
  teamx platforms member notifications --help-all
  teamx platforms member tool --help
  teamx platforms member status --operation-id ID | --source-seq SEQ

A lookup uses tools list and does not authorize setup. For plain setup, follow
this member's scope in platforms skill. Tool commands never change notifications.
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
First enable follows platforms skill --provider PROVIDER --topic configuration.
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
Use --provider PROVIDER --help for that platform's registered fields and examples;
--help-all displays every registered parameter. These help options perform no I/O.
Read platforms skill --provider PROVIDER --topic configuration for a self-contained
source-edit workflow. Only complete native config results support selection binding;
partial scope choices use the provider's available CLI convenience or original
complete edit command without binding flags.
Invalid combinations save no configuration. Unknown/partial outcomes require the
original member status and authoritative settings; never replace the ID to replay.
Tools, Workspace and external writes have separate results and authority.

Flags:
`
	case "get":
		return "Usage: teamx platforms member get --platform-id ID [--platform-version V]\n\nOmit version to read current verified account/configuration; explicit V must be nonzero and current. This read creates no subscription, receipt or reception start.\n\nFlags:\n"
	case "tool":
		return `Usage:
  teamx platforms member tool --platform-id ID --platform-version V --operation-id ID --source-seq SEQ --enabled true|false [--binding-revision N] [--action OP ...]
  teamx platforms member tool --platform-id ID --source-seq SEQ --enabled true|false

A tool switch never subscribes this member. Use the original human sequence.
Initial setup: member get with binding_revision=0 and no saved binding requires
complete setup (first line). Do not try the short switch to discover this prerequisite.
Existing saved binding: the short switch (second line) restores its grants only.
A completed setup receipt needs no extra restore under the same human source.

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
	owners := map[string]string{}
	provider := ""
	help, helpAll := false, false
	fromSelection := ""
	fromScionSelection := ""
	fromLarkSelection, larkSelectionMode := "", ""
	fromGitLabSelection := ""
	resultVersion := uint64(0)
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
		writePlatformMemberFlags(stdout, f, owners, provider, helpAll, action, catalog)
	}
	req := platformMemberRequest{}
	in := platformMemberInput{}
	if action != "status" {
		f.StringVar(&in.PlatformID, "platform-id", "", "exact verified connection ID")
		f.Uint64Var(&in.PlatformVersion, "platform-version", 0, "observed connection version")
		req.Input = &in
	}
	if action == "status" || action == "notifications" || action == "tool" {
		f.StringVar(&req.OperationID, "operation-id", "", "stable 32-character hexadecimal configuration operation ID")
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
		if gitlabMemberSelectionApplication(catalog) != nil {
			f.StringVar(&fromGitLabSelection, "gitlab-from-selection", "", "confirmed GitLab project selection ID; requires explicit --notification-version and --result-version; does not enable sources")
		}
		if larkMemberSelectionApplication(catalog) != nil {
			f.StringVar(&fromLarkSelection, "lark-from-selection", "", "confirmed Feishu group selection ID; requires explicit --lark-selection-mode, --notification-version and --result-version")
			f.StringVar(&larkSelectionMode, "lark-selection-mode", "", "add selected groups or replace the complete specified group list; required with --lark-from-selection")
		}
		if scionMemberSelectionApplication(catalog) != nil {
			f.StringVar(&fromScionSelection, "scion-from-selection", "", "confirmed Scion repository selection ID; requires explicit --notification-version and --result-version")
		}
		for _, d := range catalog.Definitions() {
			if d.Selection == nil || d.Selection.ResultOperation != "member" {
				continue
			}
			for _, source := range d.Sources {
				if a := source.Application; a != nil && a.SelectionConfig != nil && a.Settings != nil {
					f.StringVar(&fromSelection, "from-selection", "", "confirmed native notification selection ID; derives the original complete request")
					break
				}
			}
			if f.Lookup("from-selection") != nil {
				break
			}
		}
		if f.Lookup("from-selection") != nil || f.Lookup("scion-from-selection") != nil || f.Lookup("lark-from-selection") != nil || f.Lookup("gitlab-from-selection") != nil {
			f.Uint64Var(&resultVersion, "result-version", 0, "exact confirmed result version for a selection convenience command")
		}
		ref := func() *platforms.SelectionResultReference {
			if in.Selection == nil {
				in.Selection = &platforms.SelectionResultReference{}
			}
			return in.Selection
		}
		f.Func("selection-operation-id", "confirmed complete native config selection ID only; not partial scope patches or account choices", func(v string) error { ref().OperationID = v; return nil })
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
		var err error
		nativeFlags, groupFlags, owners, err = registerPlatformMemberFlags(f, catalog)
		if err != nil {
			return err
		}
		f.Uint64Var(&in.NotificationVersion, "notification-version", 0, "required observed exact subscription version (explicit 0 if absent)")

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
	f.StringVar(&provider, "provider", "", "help only: filter to a selected compiled provider")
	f.BoolVar(&help, "help", false, "show help without credentials or network")
	f.BoolVar(&help, "h", false, "show help")
	f.BoolVar(&helpAll, "help-all", false, "show every registered parameter")
	_ = f.Bool("json", true, "JSON output")
	if err := f.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if provider != "" {
		found := false
		for _, d := range catalog.Definitions() {
			found = found || d.Type.Provider == provider
		}
		if !found {
			return invalidField("provider", "provider is unavailable in this build")
		}
	}
	if f.NArg() != 0 {
		return ErrRequest
	}
	if help || helpAll {
		f.Usage()
		return nil
	}
	providerPresent := false
	f.Visit(func(v *flag.Flag) { providerPresent = providerPresent || v.Name == "provider" })
	if providerPresent {
		return invalidField("provider", "--provider is for help only; writes use the exact platform-id")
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
	scionSelectionMode := present["scion-from-selection"]
	larkSelection := present["lark-from-selection"] || present["lark-selection-mode"]
	gitlabSelection := present["gitlab-from-selection"]
	selectionMode := present["from-selection"] || present["result-version"] && !scionSelectionMode && !larkSelection && !gitlabSelection
	if gitlabSelection {
		for name := range present {
			switch name {
			case "gitlab-from-selection", "result-version", "source-seq", "notification-version", "enabled", "events-enabled", "todos-enabled", "todo-reason", "todo-type", "json":
			default:
				return &requestDiagnostic{cause: ErrRequest, Field: name, Reason: "invalid_combination", Outcome: "not_applied", Message: "--gitlab-from-selection derives the account, project, card event filter and operation ID; retain --notification-version and explicitly request source changes"}
			}
		}
		if !tool.OpaqueID(fromGitLabSelection) {
			return invalidField("gitlab-from-selection", "provide the original confirmed GitLab project selection ID")
		}
		if !present["result-version"] || resultVersion != 1 {
			return invalidField("result-version", "provide the exact immutable result version (1)")
		}
		if req.SourceSeq == 0 {
			return invalidField("source-seq", "provide the original human source sequence")
		}
		if !present["notification-version"] {
			return invalidField("notification-version", "retain the exact member get observation; explicitly supply 0 only if absent")
		}
	}
	if larkSelection {
		for name := range present {
			switch name {
			case "lark-from-selection", "lark-selection-mode", "result-version", "source-seq", "notification-version", "enabled", "group-enabled", "group-at-me", "group-at-all", "private-enabled", "json":
			default:
				return &requestDiagnostic{cause: ErrRequest, Field: name, Reason: "invalid_combination", Outcome: "not_applied", Message: "--lark-from-selection derives the account, selected groups, card message mode and operation ID; use explicit --lark-selection-mode add|replace and retain --notification-version"}
			}
		}
		if !tool.OpaqueID(fromLarkSelection) {
			return invalidField("lark-from-selection", "provide the original confirmed Feishu group selection ID")
		}
		if larkSelectionMode != "add" && larkSelectionMode != "replace" {
			return invalidField("lark-selection-mode", "explicitly choose add or replace; replace requires the complete intended group list, including choices outside the current page")
		}
		if !present["result-version"] || resultVersion != 1 {
			return invalidField("result-version", "provide the exact immutable result version (1)")
		}
		if req.SourceSeq == 0 {
			return invalidField("source-seq", "provide the original human source sequence")
		}
		if !present["notification-version"] {
			return invalidField("notification-version", "retain the exact member get observation; explicitly supply 0 only if absent")
		}
		if larkSelectionMode == "add" && in.Groups != nil && in.Groups.Enabled != nil && !*in.Groups.Enabled {
			return invalidField("group-enabled", "adding groups enables their reception; use replace for an explicit dormant list edit")
		}
	}
	if scionSelectionMode {
		for name := range present {
			switch name {
			case "scion-from-selection", "result-version", "source-seq", "notification-version", "enabled", "scion-object-type", "scion-interval-seconds", "scion-backfill-seconds", "scion-backfill-start", "json":
			default:
				return &requestDiagnostic{cause: ErrRequest, Field: name, Reason: "invalid_combination", Outcome: "not_applied", Message: "--scion-from-selection derives the account, repository and operation ID; supply only --result-version, --source-seq, --notification-version and Scion business options"}
			}
		}
		if !tool.OpaqueID(fromScionSelection) {
			return invalidField("scion-from-selection", "provide the original confirmed Scion repository selection ID")
		}
		if !present["result-version"] || resultVersion != 1 {
			return invalidField("result-version", "provide the exact immutable result version (1)")
		}
		if req.SourceSeq == 0 {
			return invalidField("source-seq", "provide the original human source sequence")
		}
		if !present["notification-version"] {
			return invalidField("notification-version", "retain the exact member get observation; explicitly supply 0 only if absent")
		}
		if present["scion-backfill-seconds"] && present["scion-backfill-start"] {
			return invalidField("scion-backfill-start", "provide only one reception start")
		}
	}
	if selectionMode {
		for name := range present {
			switch name {
			case "from-selection", "result-version", "source-seq", "json":
			default:
				return &requestDiagnostic{cause: ErrRequest, Field: name, Reason: "invalid_combination", Outcome: "not_applied", Message: "--from-selection accepts only --result-version and the original --source-seq; account, observed versions, config and operation ID come from the confirmed result"}
			}
		}
		if !present["from-selection"] || !tool.OpaqueID(fromSelection) {
			return invalidField("from-selection", "provide the original confirmed selection ID")
		}
		if !present["result-version"] || resultVersion != 1 {
			return invalidField("result-version", "provide the exact immutable result version (1)")
		}
		if req.SourceSeq == 0 {
			return invalidField("source-seq", "provide the original human source sequence")
		}
	}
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
	if action == "notifications" && !selectionMode && !scionSelectionMode && !larkSelection && !gitlabSelection {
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
	if gitlabSelection {
		req, err = platformMemberFromGitLabSelection(ctx, client, catalog, req, fromGitLabSelection, resultVersion)
		if err != nil {
			return fmt.Errorf("operation_id=%s source_seq=%d; inspect the original selection and member status; never refresh observations or replay unknown submissions: %w", selectionApplicationID(fromGitLabSelection, resultVersion), req.SourceSeq, err)
		}
	}
	if larkSelection {
		req, err = platformMemberFromLarkSelection(ctx, client, catalog, req, fromLarkSelection, resultVersion, larkSelectionMode)
		if err != nil {
			return fmt.Errorf("operation_id=%s source_seq=%d; inspect the original selection and member status; never refresh observations or replay unknown submissions: %w", selectionApplicationID(fromLarkSelection, resultVersion), req.SourceSeq, err)
		}
	}
	if scionSelectionMode {
		req, err = platformMemberFromScionSelection(ctx, client, catalog, req, fromScionSelection, resultVersion)
		if err != nil {
			return fmt.Errorf("operation_id=%s source_seq=%d; inspect the original selection and member status; never refresh observations or replay unknown submissions: %w", selectionApplicationID(fromScionSelection, resultVersion), req.SourceSeq, err)
		}
	}
	if selectionMode {
		var receipt json.RawMessage
		req, receipt, err = platformMemberFromSelection(ctx, client, catalog, req, fromSelection, resultVersion)
		if err != nil {
			return fmt.Errorf("operation_id=%s source_seq=%d; inspect the original selection and member status; never refresh observations or replay unknown submissions: %w", selectionApplicationID(fromSelection, resultVersion), req.SourceSeq, err)
		}
		if receipt != nil {
			return writeJSON(stdout, receipt)
		}
	}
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
