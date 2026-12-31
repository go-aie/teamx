//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/builtin/modelrouting/opencsg"
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/delivery"
	"github.com/go-aie/teamx/internal/modelrouting"
)

// Paid acceptance. Only the driver comes from this checkout. Each profile
// uses a new personal Space, the archived server and its own bundled DSH.
func TestAutoRoutingPackagedGateway(t *testing.T) {
	scope := os.Getenv("TEAMX_AUTO_ROUTING_REAL")
	profiles := []string{"balanced", "economy", "quality"}
	switch scope {
	case "":
		t.Skip("explicit real gateway authorization required")
	case "balanced":
		profiles = profiles[:1]
	case "all":
	default:
		t.Fatal("TEAMX_AUTO_ROUTING_REAL must be balanced or all")
	}
	bundle, plugin, version, key := routedCandidate(t)
	for _, profile := range profiles {
		t.Run(profile, func(t *testing.T) {
			// t.Context is canceled before Cleanup. Allow the service to close
			// the Space normally even when a probe assertion fails.
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			t.Cleanup(cancel)
			root := t.TempDir()
			params := ModelParameters{Protocol: plugin.Protocol, BaseURL: plugin.BaseURL, ModelID: plugin.ModelID, AutoProfile: profile,
				ContextWindow: dsh.DefaultContextWindow, MaxTokens: dsh.DefaultMaxTokens}
			t.Logf("model=%s profile=%s context_window=%d max_tokens=%d", params.ModelID, profile, params.ContextWindow, params.MaxTokens)
			client, stop := startRoutedBundle(t, ctx, bundle, root, "127.0.0.1:0")
			entry := setupRoutedModel(t, ctx, client, plugin, params, key)
			stop()

			checkRoutedReceipt(t, filepath.Join(root, ".teamx"), entry, plugin, version)
			t.Log("verified text, fixed tool round trip, routing association and probe cleanup")
			// Reload the binding and validation without another inference.
			client, stop = startRoutedBundle(t, ctx, bundle, root, "127.0.0.1:0")
			reloaded := readRoutedModel(t, ctx, client, plugin, params)
			if !entry.sameExecution(reloaded) || entry.Revision != reloaded.Revision {
				t.Fatal("model or credential changed after restart")
			}
			stop()
			t.Log("verified restart and credential binding")
		})
	}
}

func routedCandidate(t *testing.T) (string, modelrouting.Plugin, string, string) {
	t.Helper()
	archive, digest := os.Getenv("TEAMX_BUNDLE_ARCHIVE"), os.Getenv("TEAMX_BUNDLE_SHA256")
	config := os.Getenv("TEAMX_AUTO_ROUTING_CONFIG")
	entryID := os.Getenv("TEAMX_AUTO_ROUTING_ENTRY_ID")
	if !filepath.IsAbs(archive) || !filepath.IsAbs(config) || entryID == "" {
		t.Fatal("absolute archive and config paths plus an existing gateway model entry ID required")
	}
	bundle, err := unpackServiceArchive(archive, t.TempDir(), digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifyServiceRelease(bundle); err != nil {
		t.Fatal(err)
	}
	manifest, err := delivery.Read(bundle)
	if err != nil || manifest.Profile != "opencsg" || !delivery.IsProductDefault(manifest.Profile, manifest.Identity()) || manifest.Source.Dirty || manifest.Source.Commit == "" {
		t.Fatal("expected a clean native opencsg product archive", err)
	}
	selected, err := extension.Compose(opencsg.Extension())
	if err != nil {
		t.Fatal(err)
	}
	plugin := extensions.Routing(selected)
	t.Logf("commit=%s sha256=%s composition=%s native=%s node=%s dsh=%s plugin=%s",
		manifest.Source.Commit, digest, manifest.Identity().ID, manifest.Target, manifest.Dependencies["node"].Version, manifest.Dependencies["dsh"].Version, plugin.Digest())

	// Read only the selected binding. Never retarget another gateway's key
	// or inherit the source Space's runtime, environment or platform access.
	source, err := readStartupConfig(config, true, false)
	if err != nil || source.Models == nil {
		t.Fatal("managed model catalog required", err)
	}
	model, err := source.Models.resolve(modelSelection{Mode: "explicit", EntryID: entryID})
	if err != nil || model.Protocol != plugin.Protocol || !modelrouting.MatchBase(model.BaseURL, plugin.BaseURL) {
		t.Fatal("selected model must use the OpenCSG Auto gateway and protocol")
	}
	store := modelCredentials{dir: filepath.Join(filepath.Dir(config), "model-credentials")}
	if info, err := os.Lstat(store.dir); err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		t.Fatal("private model credential directory required")
	}
	key, err := store.get(model.CredentialRef)
	if err != nil {
		t.Fatal(err)
	}
	return bundle, plugin, manifest.Dependencies["dsh"].Version, key.Value
}

func startRoutedBundle(t *testing.T, ctx context.Context, bundle, root, listen string) (cliClient, func()) {
	t.Helper()
	cmd := exec.CommandContext(ctx, filepath.Join(bundle, "start"), "--listen", listen)
	cmd.Dir = root
	cmd.Env = []string{"HOME=" + root, "TMPDIR=" + root, "PATH=/usr/bin:/bin", "SHELL=/bin/sh", "LANG=C.UTF-8"}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := func() {
		if cmd.ProcessState != nil {
			return
		}
		_ = cmd.Process.Signal(os.Interrupt)
		if err := cmd.Wait(); err != nil {
			t.Errorf("bundle shutdown: %v", err)
		}
	}
	t.Cleanup(stop)
	var info serverTestReady
	if err := json.NewDecoder(stdout).Decode(&info); err != nil || !strings.HasPrefix(info.Endpoint, "http://127.0.0.1:") || validateAccessEndpoint(info.Endpoint) != nil {
		t.Fatal("expected local bundle readiness", err)
	}
	client := cliClient{endpoint: info.Endpoint, anonymousHuman: true, http: &http.Client{Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	tokenPath := filepath.Join(root, ".teamx", "auth", "admin-token")
	if _, err := os.Stat(tokenPath); err == nil {
		client.token, err = readAdminToken(tokenPath)
		if err != nil {
			t.Fatal(err)
		}
	}
	return client, stop
}
