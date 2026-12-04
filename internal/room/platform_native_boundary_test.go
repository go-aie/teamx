package room

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	"github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	"github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestNativeConnectionCLIUsesSelectedCapabilities(t *testing.T) {
	selected, err := platforms.NewCatalog(gmail.Definition)
	if err != nil {
		t.Fatal(err)
	}
	original, err := platforms.NewCatalog(gitlab.Definition, lark.Definition, scion.Definition)
	if err != nil {
		t.Fatal(err)
	}
	all, err := platforms.NewCatalog(gitlab.Definition, lark.Definition, scion.Definition, gmail.Definition)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		catalog *platforms.Catalog
		native  bool
	}{{"empty", emptyPlatformCatalog(), false}, {"original", original, false}, {"gmail", selected, true}, {"all", all, true}} {
		t.Run(tc.name, func(t *testing.T) {
			text, ok := platformConnectHelpWithCatalog("start", tc.catalog)
			if !ok || strings.Contains(text, "Gmail") != tc.native || strings.Contains(text, "--only-platform") != tc.native {
				t.Fatal("help does not follow selected authorization", text)
			}
			var observed platformConnectRequest
			client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/platforms/connect/start" || json.NewDecoder(r.Body).Decode(&observed) != nil {
					t.Error("invalid connection request")
				}
				_, _ = w.Write([]byte(`{}`))
			}))
			values := helpMemberEnv()
			values["TEAMX_ENDPOINT"] = endpoint
			var out bytes.Buffer
			args := []string{"connect", "start", "--provider", "gmail", "--name", "Gmail", "--operation-id", strings.Repeat("a", 32), "--source-seq", "1", "--application-id", strings.Repeat("b", 32), "--account-username", "person@example.com", "--notifications=false", "--only-platform"}
			err := runPlatformConnectClient(t.Context(), args, &out, &out, func(k string) string { return values[k] }, client, tc.catalog)
			if !tc.native {
				if err == nil || observed.Input != nil {
					t.Fatal("unselected native flags reached HTTP", err)
				}
				return
			}
			if err != nil || observed.Input == nil || observed.Input.ApplicationID != strings.Repeat("b", 32) || observed.Input.AccountUsername != "person@example.com" || observed.Input.Notifications == nil || *observed.Input.Notifications || !observed.Input.OnlyPlatform {
				t.Fatal("native input did not survive CLI framing", err, out.String(), observed)
			}
		})
	}
}

func TestNativeConnectionEvidenceRequiresDeclaredProtocol(t *testing.T) {
	m, _, req, _ := nativeFixture(t)
	op := connectHTTP(t, m, "start", req)
	m.mu.Lock()
	defer m.mu.Unlock()
	op, err := m.readPlatformConnectLocked(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !m.validPlatformConnect(op) {
		t.Fatal("original evidence rejected")
	}
	for _, change := range []func(*platformConnectOperation){
		func(o *platformConnectOperation) { o.Interaction.Kind = "another_authorization" },
		func(o *platformConnectOperation) {
			o.Native.Origin = "https://other.example"
			o.ConfiguredOrigin = o.Native.Origin
		},
		func(o *platformConnectOperation) { o.Input.Origin = "https://other.example" },
	} {
		changed := op
		evidence := *op.Native
		changed.Native = &evidence
		change(&changed)
		if m.validPlatformConnect(changed) {
			t.Fatal("foreign authorization evidence accepted")
		}
	}
	provider := m.connectionProviders["gmail"]
	defer func() { m.connectionProviders["gmail"] = provider }()
	delete(m.connectionProviders, "gmail")
	if m.validConnectProvider(op) {
		t.Fatal("undeclared provider fell through to native validation")
	}
}
