package room

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// Register each existing collector independently to retain parameter ownership.
// The Values used for parsing and the help text still come from that collector.
func registerPlatformMemberFlags(f *flag.FlagSet, catalog *platforms.Catalog) (native []func() *notification.RepositoryPatch, groups []func() json.RawMessage, owners map[string]string, err error) {
	owners = map[string]string{}
	for _, d := range catalog.Definitions() {
		add := func(register func(*flag.FlagSet)) {
			local := flag.NewFlagSet(d.Type.Provider, flag.ContinueOnError)
			register(local)
			local.VisitAll(func(v *flag.Flag) {
				if f.Lookup(v.Name) != nil {
					err = fmt.Errorf("duplicate member parameter ownership: --%s", v.Name)
					return
				}
				f.Var(v.Value, v.Name, v.Usage)
				owners[v.Name] = d.Type.Provider
			})
		}
		for _, source := range d.Sources {
			if a := source.Application; a != nil {
				if a.LegacyMember != nil {
					add(func(local *flag.FlagSet) { native = append(native, a.LegacyMember.ConfigureFlags(local)) })
				}
				if a.Range != nil {
					add(func(local *flag.FlagSet) { groups = append(groups, a.Range.ConfigureFlags(local)) })
				}
			}
		}
		if d.NotificationGroup != nil {
			add(func(local *flag.FlagSet) { groups = append(groups, d.NotificationGroup.ConfigureMemberFlags(local)) })
		}
		if err != nil {
			return
		}
	}
	return
}

func writePlatformMemberFlags(out io.Writer, f *flag.FlagSet, owners map[string]string, provider string, all bool, action string, catalog *platforms.Catalog) {
	independent, binding, repositorySelection, rangeSelection, projectSelection := false, false, false, false, false
	for _, d := range catalog.Definitions() {
		if provider != "" && d.Type.Provider != provider {
			continue
		}
		projectSelection = projectSelection || d.NotificationGroup != nil && d.NotificationGroup.SelectionPatch != nil
		for _, source := range d.Sources {
			if a := source.Application; a != nil {
				independent = independent || a.Settings != nil && a.LegacyMember == nil && a.Range == nil
				binding = binding || a.SelectionConfig != nil
				repositorySelection = repositorySelection || a.LegacyMember != nil && a.LegacyMember.SelectionPatch != nil
				rangeSelection = rangeSelection || a.Range != nil && a.Range.SelectionPatch != nil
			}
		}
	}
	for _, d := range catalog.Definitions() {
		if !all && d.Type.Provider != provider {
			continue
		}
		if d.Guidance != nil {
			for _, e := range d.Guidance.MemberExamples {
				if e.Action == action {
					fmt.Fprint(out, e.Markdown())
				}
			}
		}
	}
	groups := []string{"Common", "Observation and operation", "Confirmed selection", "Native config", "Provider fields", "Help and output"}
	for _, group := range groups {
		printed := false
		f.VisitAll(func(v *flag.Flag) {
			g := "Common"
			switch v.Name {
			case "result-version":
				if !all && (provider == "" || !binding && !repositorySelection && !rangeSelection && !projectSelection) {
					return
				}
				g = "Confirmed selection"
			case "from-selection":
				if !all && (provider == "" || !binding) {
					return
				}
				g = "Confirmed selection"
			case "scion-from-selection":
				if !all && (provider != "scion" || !repositorySelection) {
					return
				}
				g = "Confirmed selection"
			case "gitlab-from-selection":
				if !all && (provider != "gitlab" || !projectSelection) {
					return
				}
				g = "Confirmed selection"
			case "lark-from-selection", "lark-selection-mode":
				if !all && (provider != "lark" || !rangeSelection) {
					return
				}
				g = "Confirmed selection"
			case "platform-version", "notification-version", "operation-id", "action", "binding-revision":
				g = "Observation and operation"
			case "notification-channel", "notification-config":
				if !all && (provider == "" || !independent) {
					return
				}
				g = "Native config"
			case "selection-operation-id", "selection-result-version":
				if !all && (provider == "" || !binding) {
					return
				}
				g = "Native config"
			case "provider", "help", "h", "help-all", "json":
				g = "Help and output"
			}
			if owner := owners[v.Name]; owner != "" {
				if !all && (provider == "" || owner != provider) {
					return
				}
				g = "Provider fields"
			}
			if g != group {
				return
			}
			if !printed {
				fmt.Fprintf(out, "\n%s:\n", group)
				printed = true
			}
			name, usage := flag.UnquoteUsage(v)
			fmt.Fprintf(out, "  --%s %s\n      %s\n", v.Name, name, usage)
		})
	}
	if provider == "" && !all {
		fmt.Fprint(out, "\nChoose --provider PROVIDER --help for platform parameters and examples.\nSelected providers:")
		for _, d := range catalog.Definitions() {
			fmt.Fprintf(out, " %s", d.Type.Provider)
		}
		fmt.Fprintln(out)
	}
}
