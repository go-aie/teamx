package boot_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-aie/teamx/boot"
	"github.com/go-aie/teamx/boot/selected"
	"github.com/go-aie/teamx/builtin/application/auth/local"
	"github.com/go-aie/teamx/builtin/application/auth/opencsg"
	gateway "github.com/go-aie/teamx/builtin/application/model-gateway/opencsg"
	builtinplatforms "github.com/go-aie/teamx/builtin/platforms"
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/platform"
)

func TestStaticCheckKeepsEmptySelectionAndStartsNoServices(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", filepath.Join(root, "must-not-be-created"))
	for _, tools := range [][]platform.Tool{nil, {{Name: "local", Executable: "/nonexistent/tool"}}} {
		var selected *extension.Composition
		var err error
		if tools == nil {
			selected, err = extension.Compose()
		} else {
			selected, err = extension.Compose(extension.Extension{Name: "local", Tools: tools})
		}
		if err != nil {
			t.Fatal(err)
		}
		// A caller changing its declaration after Compose cannot change the catalog.
		if len(tools) > 0 {
			tools[0].Name = "mutated"
		}
		var out, stderr bytes.Buffer
		if err := boot.Run(selected, []string{"extensions", "check"}, &out, &stderr); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Tools) != len(tools) || len(tools) > 0 && got.Tools[0].Name != "local" {
			t.Fatal(out.String())
		}
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 0 {
			t.Fatal("static check created runtime files", entries, err)
		}
	}
	var out bytes.Buffer
	if err := boot.Run(nil, []string{"extensions", "check"}, &out, &out); err == nil {
		t.Fatal("missing composition silently selected defaults")
	}
}

func TestRootHelpUsesSelectedComposition(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", filepath.Join(root, "must-not-be-created"))
	t.Setenv("TEAMX_ADMIN_TOKEN_FILE", filepath.Join(root, "must-not-be-read"))
	for _, key := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID", "TEAMX_INPUT_CONTRACT"} {
		t.Setenv(key, "")
	}
	for _, test := range []struct {
		name       string
		extensions []extension.Extension
		want       string
	}{
		{"empty", nil, "Selected platform declarations: none"},
		{"local", []extension.Extension{{Name: "local", Tools: []platform.Tool{{Name: "local", Executable: "/must-not-run"}}}}, "Selected tool declarations: local"},
		{"default", builtinplatforms.Extensions(), "Selected platform declarations: gitlab, gmail, lark, scion"},
	} {
		t.Run(test.name, func(t *testing.T) {
			selected, err := extension.Compose(test.extensions...)
			if err != nil {
				t.Fatal(err)
			}
			for _, member := range []bool{false, true} {
				for _, key := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
					value := ""
					if member {
						value = "bound"
					}
					t.Setenv(key, value)
				}
				var out, stderr bytes.Buffer
				if err := boot.Run(selected, []string{"--help"}, &out, &stderr); err != nil || stderr.Len() != 0 || !strings.Contains(out.String(), test.want) || strings.Contains(out.String(), "extensions check") == member {
					t.Fatal(err, out.String(), stderr.String())
				}
			}
		})
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal("help created runtime files", entries, err)
	}
}

func TestApplicationSelectionAndLegacyBoot(t *testing.T) {
	all := []string{"teamx/auth/local", "teamx/auth/opencsg", "teamx/model-gateway/opencsg"}
	check := func(c *extension.Composition, legacy bool, want []string) {
		t.Helper()
		run := selected.Run
		if legacy {
			run = boot.Run
		}
		var out bytes.Buffer
		if err := run(c, []string{"extensions", "check"}, &out, &out); err != nil {
			t.Fatal(err)
		}
		var got struct {
			IDs []string `json:"application_plugins"`
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.IDs == nil || !slices.Equal(got.IDs, want) {
			t.Fatal(out.String(), err)
		}
	}
	empty, err := extension.Compose()
	if err != nil {
		t.Fatal(err)
	}
	check(empty, true, all)
	check(empty, false, []string{})
	for _, tc := range []struct {
		plugins []extension.Extension
		ids     []string
	}{
		{[]extension.Extension{local.Extension()}, all[:1]},
		{[]extension.Extension{opencsg.Extension()}, all[1:2]},
		{[]extension.Extension{gateway.Extension(), opencsg.Extension(), local.Extension()}, all},
	} {
		c, err := extension.Compose(tc.plugins...)
		if err != nil {
			t.Fatal(err)
		}
		check(c, false, tc.ids)
	}
	renamed := local.Extension()
	renamed.Name = "auth-opencsg"
	for _, bad := range [][]extension.Extension{
		{renamed}, {{Name: "auth-local"}}, {gateway.Extension()}, {local.Extension(), gateway.Extension()},
		{opencsg.Extension(), opencsg.Extension()},
	} {
		if _, err := extension.Compose(bad...); err == nil {
			t.Fatal("invalid application contribution accepted")
		}
	}
}
