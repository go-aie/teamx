package recipe

import (
	"fmt"
	"go/format"
	"reflect"
	"slices"
	"strings"

	builder "github.com/RussellLuo/gordis/build"
)

func (c Composition) bootPath() string {
	if c.SchemaVersion == 2 {
		return TeamXModule + "/boot/selected"
	}
	return TeamXModule + "/boot"
}

func generate(r BuildRecipe, plan builder.Plan) (builder.Project, error) {
	expected := []string{r.Composition.bootPath(), TeamXModule + "/extension"}
	expected = append(expected, r.Composition.Entries...)
	slices.Sort(expected)
	actual := make([]string, 0, len(plan.Packages))
	for _, p := range plan.Packages {
		wantModule, wantVersion := TeamXModule, r.TeamXVersion
		for _, tool := range r.Tools {
			if tool.Package == p.Path {
				wantModule, wantVersion = tool.Module, tool.Version
			}
		}
		if p.Module != wantModule || p.RequiredVersion != wantVersion {
			return builder.Project{}, fmt.Errorf("unexpected package identity %s", p.Path)
		}
		actual = append(actual, p.Path)
	}
	slices.Sort(actual)
	if !reflect.DeepEqual(actual, expected) {
		return builder.Project{}, fmt.Errorf("resolved package selection differs from recipe")
	}
	var code strings.Builder
	code.WriteString(`package main
import (
 "bytes"
 "encoding/json"
 "errors"
 "fmt"
 "os"
 "reflect"
 "sort"
`)
	if r.Composition.SchemaVersion == 2 {
		fmt.Fprintf(&code, " boot %q\n", r.Composition.bootPath())
	} else {
		fmt.Fprintf(&code, " %q\n", r.Composition.bootPath())
	}
	fmt.Fprintf(&code, " %q\n", TeamXModule+"/extension")
	values := make([]string, 0, len(r.Composition.Entries))
	for i, entry := range r.Composition.Entries {
		fmt.Fprintf(&code, " p%d %q\n", i, entry)
		values = append(values, fmt.Sprintf("p%d.Extension()", i))
	}
	code.WriteString(")\nfunc run() error {\n")
	fmt.Fprintf(&code, " selected, err := extension.Compose(%s)\n if err != nil { return err }\n", strings.Join(values, ", "))
	// The ordinary static check also verifies original linked metadata before
	// delivery. No runtime setter or alternate source of version truth is added.
	expectedVersion := fmt.Sprintf("teamx %s commit=%s dirty=%t\n", r.Metadata.Version, r.Metadata.Commit, r.Metadata.Dirty)
	fields := "Extensions []string `json:\"extensions\"`"
	check := ""
	if r.Composition.SchemaVersion == 2 {
		fields += "; ApplicationPlugins []string `json:\"application_plugins\"`"
		check = fmt.Sprintf("if !reflect.DeepEqual(actual.ApplicationPlugins, []string{%s}) {return fmt.Errorf(\"compiled application plugins differ from recipe\")}\n", quoted(r.Composition.ApplicationPlugins))
	}
	fmt.Fprintf(&code, ` if len(os.Args)==3 && os.Args[1]=="extensions" && os.Args[2]=="check" {
  var version, declarations bytes.Buffer
  if err := boot.Run(selected, []string{"--version"}, &version, os.Stderr); err != nil { return err }
  if version.String()!=%q { return fmt.Errorf("linked TeamX metadata mismatch: %%s", version.String()) }
  if err := boot.Run(selected, os.Args[1:], &declarations, os.Stderr); err != nil { return err }
  var actual struct { %s }
  if err := json.Unmarshal(declarations.Bytes(), &actual); err != nil { return err }
  sort.Strings(actual.Extensions)
  expected := []string{%s}
  if !reflect.DeepEqual(actual.Extensions, expected) { return fmt.Errorf("compiled extensions differ from recipe") }
  %s_, err := os.Stdout.Write(declarations.Bytes())
  return err
 }
 return boot.Run(selected, os.Args[1:], os.Stdout, os.Stderr)
}
func main() {
 if err := run(); err != nil {
  var exit *boot.ExitError
  if errors.As(err, &exit) { os.Exit(exit.Code) }
  fmt.Fprintln(os.Stderr, err)
  os.Exit(1)
 }
}
`, expectedVersion, fields, quoted(extensionNames(r.Normalized)), check)
	raw, err := format.Source([]byte(code.String()))
	if err != nil {
		return builder.Project{}, err
	}
	return builder.Project{Files: map[string][]byte{"main.go": raw}}, nil
}

func quoted(values []string) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, fmt.Sprintf("%q", v))
	}
	return strings.Join(parts, ",")
}

func extensionNames(n Normalized) []string {
	names := append([]string{}, n.Composition.Platforms...)
	if n.ModelRouting != "" {
		names = append(names, n.ModelRouting)
	}
	for _, id := range n.Composition.ApplicationPlugins {
		names = append(names, deliveryDescription.ApplicationPluginEntries[id])
	}
	for _, tool := range n.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}
