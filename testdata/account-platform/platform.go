// Package accountplatform is a controlled native endpoint for P6 acceptance.
// It is deliberately excluded from builtin/platforms.Extensions.
package accountplatform

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/go-aie/teamx/guidance"
	"github.com/go-aie/teamx/platform"
	platforms "github.com/go-aie/teamx/platform/account"
	platformtools "github.com/go-aie/teamx/platform/account"
	"github.com/go-aie/teamx/platform/notification"
)

// Native stands in for a bounded remote/CLI. Tests can block its responses,
// change its subject or reject credentials without mutating service files.
type Native interface {
	Comment(context.Context, platform.CLIProfile, platform.AccountIdentity, platform.TargetActionRequest) (platform.TargetActionResult, error)
	Collect(context.Context, platform.CLIProfile, platform.AccountIdentity) error
	Verify(context.Context, string, platform.CLIProfile) platform.Validation
	Messages(context.Context, platform.CLIProfile, platform.AccountIdentity, platformtools.MessageReadRequest) (json.RawMessage, error)
}

type Endpoint struct{ Provider string }

func (e Endpoint) Verify(ctx context.Context, origin string, p platform.CLIProfile) platform.Validation {
	v := platform.Validation{Status: "failed", CheckedAt: time.Now().UTC(), ErrorCode: "credential_rejected"}
	if ctx.Err() != nil {
		v.ErrorCode = "cancelled"
		return v
	}
	if p.Profile != "alice" && p.Profile != "bob" {
		return v
	}
	v.Status, v.Username, v.ErrorCode = "valid", p.Profile, ""
	v.Account = platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: e.Provider, Instance: origin}, ID: platform.ExternalID{Namespace: "controlled:subject", Value: p.Profile}}
	return v
}

type Query struct {
	Cursor string `json:"cursor,omitempty"`
	Limit  int    `json:"limit"`
}

func (e Endpoint) Messages(ctx context.Context, p platform.CLIProfile, account platform.AccountIdentity, q platformtools.MessageReadRequest) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	v := e.Verify(ctx, account.Instance, p)
	if v.Status != "valid" || v.Account != account {
		return nil, platform.ErrCredential
	}
	if q.Messages == nil || q.MessageID != "" {
		return nil, errors.New("unsupported bounded request")
	}
	var query Query
	dec := json.NewDecoder(strings.NewReader(string(*q.Messages)))
	dec.DisallowUnknownFields()
	if dec.Decode(&query) != nil || dec.Decode(new(any)) != io.EOF || query.Limit < 1 || query.Limit > 3 || query.Cursor != "" && query.Cursor != "page-1" && query.Cursor != "page-2" {
		return nil, &platformtools.Diagnostic{Field: "messages", Message: "invalid bounded query"}
	}
	all := []string{p.Profile + "/one", p.Profile + "/two", p.Profile + "/three"}
	start := 0
	if query.Cursor == "page-1" {
		start = 1
	} else if query.Cursor == "page-2" {
		start = 2
	}
	end := min(len(all), start+query.Limit)
	messages, next := all[start:end], ""
	if end < len(all) {
		next = fmt.Sprintf("page-%d", end)
	}
	return json.Marshal(struct {
		Account  platform.AccountIdentity `json:"account"`
		Messages []string                 `json:"messages"`
		Complete bool                     `json:"complete"`
		Next     string                   `json:"next,omitempty"`
	}{account, messages, next == "", next})
}

func Profile(provider, account string) platform.CLIProfile {
	return platform.CLIProfile{Version: 1, Executable: "/controlled/" + provider, Profile: account, Brand: "controlled", CLIVersion: "1"}
}
func Declaration(provider string, native Native) platforms.Declaration {
	template := Profile(provider, "")
	d := platforms.Declaration{
		Provider: provider, ToolType: provider + "-reader",
		Guidance: &guidance.Platform{Label: "Controlled account", Summary: "Controlled account updates and managed issue comments", Setup: map[string]string{
			"connect": "Add a connection in Settings, select Controlled account, enter an HTTPS origin and profile alice or bob; save and verify. No login secrets are accepted.",
			"tools":   "After human approval use platforms member tool with the exact platform ID/version, original source sequence and observed binding revision for initial enable. Run only the exact entry from tools list. Use platforms member notifications with the original human source sequence and observed notification version. Config is strict schema 1: platform_id, target, enabled, interval_seconds (1..3600). Short switches restore the exact saved account. Never replay unknown operations.",
		}},
		Connection: &platforms.Connection{ProfileSettings: &platforms.ProfileSettings{Label: "Account profile", Template: template}, Normalize: platforms.NormalizeOrigin,
			ValidProfile: func(_ string, p platform.CLIProfile) bool {
				v := p
				v.Profile = ""
				return v == template && (p.Profile == "alice" || p.Profile == "bob")
			},
			ValidMemberAccount: func(a platforms.Account) bool {
				return a.CLIProfile != nil && a.Identity.Valid() && a.Identity.Provider == provider
			},
			Bind: func() platforms.Runtime {
				return platforms.Runtime{VerifyIdentity: func(ctx context.Context, origin string, p platform.CLIProfile) platform.Validation {
					return native.Verify(ctx, origin, p)
				}, Available: func(platform.CLIProfile) bool { return true }, Messages: native.Messages, Invalidate: func(err error) string {
					if errors.Is(err, platform.ErrCredential) {
						return "credential_rejected"
					}
					return ""
				}}
			},
		},
		Tool: &platforms.Tool{Name: provider + "-reader", Description: "Bounded controlled account messages and managed issue comments", Bind: func(h platformtools.Host) platformtools.ToolRuntime { return runtime{h} }, Guidance: &guidance.Tool{Default: guidance.ToolText{Skill: "Use {{ENTRY}} --help, then {{ENTRY}} read --limit 2. Pass the returned cursor to the same entry. Reads use the selected account. For an explicitly approved issue comment, use {{ENTRY}} actions resolve --request JSON then actions execute --request JSON with the saved target_ref and original human seq. Inspect unknown receipts; never resend."}}},
	}
	d.Guidance.Setup["notifications"] = "Use member get to observe the exact account and notification version. Enable updates for this member through platforms member notifications with the original human approval; interval_seconds is 1..3600. Unknown receipts are read-only: inspect status and saved settings, never resubmit under another ID. Human settings can save, pause or sync the same source."
	d.References = referenceApplication(native)
	d.RecoverNotificationsOnStart = true
	src := source{provider, native}
	d.Sources = []platforms.Source{{ID: SourceID(provider), New: func() notification.Source { return src }, Bind: src.bind, Application: notificationApplication(provider)}}
	c := codec{provider}
	d.Input = &notification.InputCapability{Codec: c, EncodeStoredInput: c.encode, DecodeStoredInput: c.decode}
	return d
}

type runtime struct{ host platformtools.Host }

func (r runtime) Help(args []string) bool {
	return len(args) == 0 || len(args) == 1 && args[0] == "help" || len(args) == 1 && (args[0] == "--help" || args[0] == "-h") || len(args) == 2 && args[0] == "read" && (args[1] == "--help" || args[1] == "-h")
}
func (r runtime) Run(ctx context.Context, entry string, args []string) ([]byte, error) {
	if len(args) == 4 && args[0] == "actions" && args[2] == "--request" {
		if args[1] == "resolve" {
			return r.host.Resolve(ctx, json.RawMessage(args[3]))
		}
		if args[1] == "execute" {
			return r.host.Execute(ctx, json.RawMessage(args[3]))
		}
	}

	if r.Help(args) {
		return []byte(fmt.Sprintf("Usage: %s read [--limit 1..3] [--cursor CURSOR]\n  actions resolve|execute --request JSON\nRead the exact connected account. Actions use TeamX authorization and receipts.\n", entry)), nil
	}
	if len(args) == 0 || args[0] != "read" {
		return nil, &platformtools.Diagnostic{Field: "command", Message: "expected read"}
	}
	fs := flag.NewFlagSet("read", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	q := Query{}
	fs.IntVar(&q.Limit, "limit", 2, "")
	fs.StringVar(&q.Cursor, "cursor", "", "")
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || q.Limit < 1 || q.Limit > 3 {
		return nil, &platformtools.Diagnostic{Field: "messages", Message: "invalid bounded query"}
	}
	body, _ := json.Marshal(q)
	raw := json.RawMessage(body)
	return r.host.Messages(ctx, platformtools.MessageReadRequest{Messages: &raw})
}
