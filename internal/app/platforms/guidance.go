package platforms

import (
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/go-aie/teamx/guidance"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// GuidanceLimit matches the existing Markdown resource transports. Never return
// a clipped procedure that looks complete to its reader.
const GuidanceLimit = 64 << 10

func validateText(text string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("declared guidance is empty")
	}
	if len(text) > GuidanceLimit {
		return fmt.Errorf("guidance exceeds output limit")
	}
	rest := strings.ReplaceAll(text, "{{ENTRY}}", "")
	if strings.Contains(rest, "{{") {
		return fmt.Errorf("unsupported guidance placeholder")
	}
	return nil
}

func validateToolGuidance(g *guidance.Tool) error {
	if g == nil {
		return nil
	}
	variants := []guidance.ToolText{g.Default}
	if g.Restricted != nil {
		variants = append(variants, *g.Restricted)
	}
	for _, v := range variants {
		if v.Skill == "" && len(v.Topics) == 0 && v.Workflow == "" && len(v.ActionHelp) == 0 {
			return fmt.Errorf("empty tool guidance variant")
		}
		for _, text := range []string{v.Skill, v.Workflow} {
			if text != "" {
				if err := validateText(text); err != nil {
					return err
				}
			}
		}
		for key, text := range v.Topics {
			if !tool.ValidName(key) {
				return fmt.Errorf("invalid guidance topic %q", key)
			}
			if err := validateText(text); err != nil {
				return fmt.Errorf("topic %s: %w", key, err)
			}
		}
		for key, text := range v.ActionHelp {
			if key != "resolve" && key != "execute" {
				return fmt.Errorf("invalid action help %q", key)
			}
			if err := validateText(text); err != nil {
				return err
			}
		}
	}
	return nil
}

func validatePlatformGuidance(d Definition) error {
	if d.Guidance == nil {
		return nil
	}
	g := d.Guidance
	for _, e := range g.MemberExamples {
		if e.Action != "notifications" && e.Action != "tool" || e.Action == "notifications" && len(d.Sources) == 0 || e.Action == "tool" && d.Tool == nil {
			return fmt.Errorf("unsupported member example action %q", e.Action)
		}
		if err := validateText(e.Summary); err != nil {
			return err
		}
		if len(e.Args) == 0 || len(e.Args)%2 != 0 || len(e.Command()) > GuidanceLimit {
			return fmt.Errorf("invalid member example argv")
		}
		for i, arg := range e.Args {
			if strings.ContainsAny(arg, "\r\n") || i%2 == 0 && (!strings.HasPrefix(arg, "--") || strings.ContainsAny(arg, " =")) {
				return fmt.Errorf("invalid member example argument")
			}
		}
	}
	for _, text := range []string{g.Label, g.Summary} {
		if text != "" && (strings.TrimSpace(text) == "" || len(text) > 1024 || strings.ContainsAny(text, "\r\n") || strings.Contains(text, "{{")) {
			return fmt.Errorf("invalid platform summary")
		}
	}
	if g.Onboarding != nil {
		if d.Connection == nil || g.Label == "" || g.Summary == "" {
			return fmt.Errorf("onboarding requires a connection and platform summary")
		}
		for _, text := range []string{g.Onboarding.Label, g.Onboarding.Request} {
			if strings.TrimSpace(text) == "" || len(text) > 1024 || strings.ContainsAny(text, "\r\n") || strings.Contains(text, "{{") {
				return fmt.Errorf("invalid onboarding text")
			}
		}
	}
	if len(g.Setup) == 0 && g.Label == "" && g.Summary == "" {
		return fmt.Errorf("empty platform guidance")
	}
	for task, text := range d.Guidance.Setup {
		allowed := false
		switch task {
		case "connect", "selection":
			allowed = d.Connection != nil
		case "notifications":
			allowed = len(d.Sources) > 0
		case "tools":
			allowed = d.Tool != nil
		case "configuration":
			allowed = d.Connection != nil || len(d.Sources) > 0
		}
		if !allowed {
			return fmt.Errorf("unsupported setup task %q", task)
		}
		if err := validateText(text); err != nil {
			return err
		}
		if strings.Contains(text, "{{ENTRY}}") {
			return fmt.Errorf("setup guidance has no tool entry")
		}
	}
	return nil
}

func cloneToolText(v guidance.ToolText) guidance.ToolText {
	v.Topics, v.ActionHelp = maps.Clone(v.Topics), maps.Clone(v.ActionHelp)
	return v
}
func cloneToolGuidance(g *guidance.Tool) *guidance.Tool {
	if g == nil {
		return nil
	}
	v := guidance.Tool{Default: cloneToolText(g.Default)}
	if g.Restricted != nil {
		r := cloneToolText(*g.Restricted)
		v.Restricted = &r
	}
	return &v
}
func clonePlatformGuidance(g *guidance.Platform) *guidance.Platform {
	if g == nil {
		return nil
	}
	v := *g
	v.Setup = maps.Clone(g.Setup)
	v.MemberExamples = slices.Clone(g.MemberExamples)
	for i := range v.MemberExamples {
		v.MemberExamples[i].Args = slices.Clone(v.MemberExamples[i].Args)
	}
	if g.Onboarding != nil {
		o := *g.Onboarding
		v.Onboarding = &o
	}
	return &v
}

// Skill is a compatibility discovery marker, never a path used for reading.
func deriveSkill(t *Tool) {
	t.Definition.Skill = ""
	if t.Guidance != nil && t.Guidance.Default.Skill != "" {
		t.Definition.Skill = "skills/" + t.Definition.Name + "/SKILL.md"
	}
}

func (c *Catalog) ToolGuidance(name string) (*guidance.Tool, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Tool != nil && d.Tool.Definition.Name == name {
				g := cloneToolGuidance(d.Tool.Guidance)
				return g, g != nil
			}
		}
		for _, t := range c.tools {
			if t.Definition.Name == name {
				g := cloneToolGuidance(t.Guidance)
				return g, g != nil
			}
		}
	}
	return nil, false
}
func (c *Catalog) PlatformGuidance(provider string) (*guidance.Platform, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider {
				g := clonePlatformGuidance(d.Guidance)
				return g, g != nil
			}
		}
	}
	return nil, false
}

func (c *Catalog) ToolText(name string, restricted bool) (guidance.ToolText, bool) {
	g, ok := c.ToolGuidance(name)
	if !ok {
		return guidance.ToolText{}, false
	}
	if restricted && g.Restricted != nil {
		return *g.Restricted, true
	}
	return g.Default, true
}

func (c *Catalog) ReadToolSkill(name, entry, topic string, restricted bool) ([]byte, error) {
	v, ok := c.ToolText(name, restricted)
	if !ok {
		return nil, fmt.Errorf("%w: entry has no declared guidance", fs.ErrNotExist)
	}
	text := v.Skill
	if topic != "" {
		text = v.Topics[topic]
	}
	if text == "" {
		return nil, fmt.Errorf("%w: undeclared skill topic %q; available topics: %s; omit --topic only when a complete Skill is declared", fs.ErrNotExist, topic, strings.Join(slices.Sorted(maps.Keys(v.Topics)), ", "))
	}
	text = tool.RenderEntry(text, entry)
	if len(text) > GuidanceLimit {
		return nil, fmt.Errorf("guidance exceeds output limit")
	}
	return []byte(text), nil
}

// ReadPlatformSkill composes shared rules once. Unfiltered setup returns the
// shared workflow and provider routes, not every provider's complete procedure.
// Disabled maps contain deployment reasons, not account readiness.
func (c *Catalog) ReadPlatformSkill(topic string, disabled map[string]string) ([]byte, error) {
	return c.ReadPlatformSkillForProvider(topic, "", disabled)
}

func (c *Catalog) ReadPlatformSkillForProvider(topic, provider string, disabled map[string]string) ([]byte, error) {
	if provider != "" {
		found := false
		for _, d := range c.Definitions() {
			found = found || d.Type.Provider == provider
		}
		if !found {
			return nil, fmt.Errorf("provider %q is unavailable in this build", provider)
		}
	}
	base, err := tool.ReadPlatformSkill(topic)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.Write(base)
	routes := provider == "" && (topic == "" || topic == "configuration")
	if c != nil {
		for _, d := range c.definitions {
			if provider != "" && d.Type.Provider != provider {
				continue
			}
			g := d.Guidance
			if g == nil {
				continue
			}
			if reason := disabled[d.Type.Provider]; reason != "" {
				fmt.Fprintf(&out, "\n## %s unavailable\n\n%s\n", d.Type.Provider, reason)
				continue
			}
			if routes {
				fmt.Fprintf(&out, "\n## %s\n\n%s\nRead this provider's complete setup before configuring: `teamx platforms skill --provider %s --topic configuration`. Reuse it once read; no preliminary guide is required for a known provider.\n", d.Type.Provider, g.Summary, d.Type.Provider)
				continue
			}
			tasks := []string{topic}
			if topic == "" || topic == "configuration" {
				tasks = []string{"connect", "notifications", "tools", "selection", "configuration"}
			}
			for _, task := range tasks {
				if text := g.Setup[task]; text != "" {
					out.WriteString("\n")
					out.WriteString(text)
					out.WriteString("\n")
				}
				for _, example := range g.MemberExamples {
					if example.Topic() == task {
						out.WriteString(example.Markdown())
					}
				}
			}
		}
	}
	if out.Len() > GuidanceLimit {
		return nil, fmt.Errorf("guidance exceeds output limit; use platforms skill --provider PROVIDER --topic configuration for the exact selected provider")
	}
	return out.Bytes(), nil
}

// ActionGuidance uses only the selected declarations; the generic command
// contract is supplied by the CLI. name empty aggregates root help.
func (c *Catalog) ActionGuidance(name, entry, op string, restricted bool) string {
	if c == nil {
		return ""
	}
	var out strings.Builder
	appendTool := func(t Tool) {
		if name != "" && t.Definition.Name != name {
			return
		}
		v, ok := c.ToolText(t.Definition.Name, restricted)
		if !ok {
			return
		}
		text := tool.RenderEntry(v.ActionHelp[op], entry)
		if text != "" {
			out.WriteString("\n")
			out.WriteString(text)
			out.WriteString("\n")
		}
	}
	for _, d := range c.definitions {
		if d.Tool != nil {
			appendTool(*d.Tool)
		}
	}
	for _, t := range c.tools {
		appendTool(t)
	}
	return out.String()
}

type NotificationSettingsView struct {
	Label       string `json:"label"`
	Channel     string `json:"channel"`
	MinInterval int    `json:"min_interval"`
	MaxInterval int    `json:"max_interval"`
	Config      any    `json:"config"`
}

// AccountSetup identifies the entry point for a new account. Existing accounts
// and authorization repairs follow the provider workflow.
type AccountSetup string

const AccountSetupConnect AccountSetup = "connect"

type GuidanceView struct {
	AccountSetup         AccountSetup               `json:"account_setup,omitempty"`
	Authorization        bool                       `json:"authorization,omitempty"`
	NotificationSettings []NotificationSettingsView `json:"notification_settings,omitempty"`
	ProfileSettings      *ProfileSettings           `json:"profile_settings,omitempty"`
	Provider             string                     `json:"provider"`
	Label                string                     `json:"label"`
	Summary              string                     `json:"summary"`
	Allowed              bool                       `json:"allowed"`
	Reason               string                     `json:"reason,omitempty"`
	Tasks                []string                   `json:"tasks"`
	Onboarding           *guidance.Onboarding       `json:"onboarding,omitempty"`
}

func (c *Catalog) GuidanceViews(disabled map[string]string) []GuidanceView {
	out := []GuidanceView{}
	if c == nil {
		return out
	}
	for _, d := range c.definitions {
		g := clonePlatformGuidance(d.Guidance)
		v := GuidanceView{Provider: d.Type.Provider, Label: d.Type.Provider, Allowed: disabled[d.Type.Provider] == "", Reason: disabled[d.Type.Provider], Tasks: []string{}}
		if v.Allowed && d.Connection != nil && d.Connection.Authorization != nil {
			v.Authorization = true
		}
		if v.Allowed && d.Connection != nil && d.Connection.ProfileSettings != nil {
			s := *d.Connection.ProfileSettings
			v.ProfileSettings = &s
		}
		if v.Allowed {
			if d.supportsConnect() {
				v.AccountSetup = AccountSetupConnect
			}
			for _, source := range d.Sources {
				if a := source.Application; a != nil && a.Settings != nil && a.Settings.Polling != nil {
					p := a.Settings.Polling
					v.NotificationSettings = append(v.NotificationSettings, NotificationSettingsView{Label: p.Label, Channel: source.ID.Channel, MinInterval: p.MinInterval, MaxInterval: p.MaxInterval, Config: a.Settings.Defaults("", notification.Target{})})
				}
			}
		}
		if g != nil {
			if g.Label != "" {
				v.Label = g.Label
			}
			v.Summary = g.Summary
			v.Tasks = slices.Sorted(maps.Keys(g.Setup))
			if v.Allowed {
				v.Onboarding = g.Onboarding
			}
		}
		out = append(out, v)
	}
	return out
}
