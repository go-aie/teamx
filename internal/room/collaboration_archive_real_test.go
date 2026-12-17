//go:build collaboration_real && (darwin || linux)

package room

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/pelletier/go-toml/v2"
)

// Bootstrap only an isolated existing connection. All task execution is then
// performed by the extracted archive process through its public HTTP and UI.
func TestCollaborationArchiveRealEpic(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_ARCHIVE_EPIC") != "1" {
		t.Skip("explicit extracted archive, demo writes and real model opt-in required")
	}
	origin, repo, subject := collaborationRealInputs(t)
	runCollaborationArchiveReal(t, origin, repo, subject, "", false)
}

func TestCollaborationAutoMergePublicDiamond(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_PUBLIC_DIAMOND") != "1" {
		t.Skip("explicit per-run public Scion writes and real model authorization required")
	}
	origin, repo, subject := collaborationRealInputs(t)
	runCollaborationArchiveReal(t, origin, repo, subject, "", true)
}

func runCollaborationArchiveReal(t *testing.T, origin, repo, subject, ca string, code bool) {
	t.Helper()
	output := collaborationRealOutput(t)
	if code {
		t.Cleanup(func() {
			for _, path := range []string{"model-credentials", "data/scion-profiles", "admin-token"} {
				if err := os.RemoveAll(filepath.Join(output, path)); err != nil {
					t.Error("isolated credential cleanup", err)
				}
			}
		})
	}
	release := os.Getenv("TEAMX_COLLABORATION_RELEASE")
	if !filepath.IsAbs(release) {
		t.Fatal("absolute extracted verified archive required")
	}
	for _, name := range []string{"teamx", "dsh", "scn", "teamx-scion"} {
		if info, e := os.Stat(filepath.Join(release, "bin", name)); e != nil || !info.Mode().IsRegular() {
			t.Fatal("archive program missing", name)
		}
	}
	cfg, e := readStartupConfig(os.Getenv("TEAMX_SCION_CONFIG"), true, false)
	if e != nil || cfg.Runtime == nil || cfg.Models == nil {
		t.Fatal("current model configuration required", e)
	}
	originalConfig := cfg.path
	for _, sub := range []string{"model-credentials", "model-validations"} {
		if e = os.Mkdir(filepath.Join(output, sub), 0700); e != nil {
			t.Fatal(e)
		}
		if sub == "model-credentials" {
			for _, entry := range cfg.Models.Entries {
				data, err := os.ReadFile(filepath.Join(filepath.Dir(originalConfig), sub, entry.CredentialRef))
				if err != nil {
					t.Fatal("referenced model credential unavailable")
				}
				if err = os.WriteFile(filepath.Join(output, sub, entry.CredentialRef), data, 0600); err != nil {
					t.Fatal(err)
				}
			}

		}
	}
	dataRoot := filepath.Join(output, "data")
	teams := filepath.Join(release, "share/teamx/teams")
	listen := "127.0.0.1:0"
	remote := false
	timeout := "8m"
	turns := uint64(24)
	cfg.Server.DataDir = &dataRoot
	cfg.Server.TeamsDir = &teams
	cfg.Server.Listen = &listen
	cfg.Server.AccessMode = accessLocal
	cfg.Server.PublicBaseURL = ""
	cfg.Server.TrustedProxies = nil
	gateway := os.Getenv("TEAMX_W3B_GATEWAY")
	if gateway != "" || os.Getenv("TEAMX_W3B_WORKER") != "" {
		// The relay keeps the same upstream through registration and restarts.
		ln, err := net.Listen("tcp4", listen)
		if err != nil {
			t.Fatal(err)
		}
		listen = ln.Addr().String()
		ln.Close()
	}
	if gateway != "" {
		if !regexp.MustCompile(`^https://[a-zA-Z0-9.-]+$`).MatchString(gateway) {
			t.Fatal("expected isolated HTTPS test site")
		}
		remote = true
		cfg.Server.AccessMode = accessProxy
		cfg.Server.PublicBaseURL = gateway
		cfg.Server.TrustedProxies = []string{"127.0.0.1"}
	}
	cfg.Server.RemoteEnabled = &remote
	cfg.Server.WorkspaceRoots = nil
	cfg.Server.DSHTurnTimeout = &timeout
	cfg.Server.SessionMaxTurns = &turns
	cfg.Runtime.DSH.BinaryPath = filepath.Join(release, "bin/dsh")
	cfg.Runtime.DSH.BinaryArgs = nil
	cfg.Runtime.ManagedModels = true
	cfg.Computer = computerConfig{}
	token, e := randomAccessToken()
	if e != nil {
		t.Fatal(e)
	}
	tokenPath := filepath.Join(output, "admin-token")
	if e = os.WriteFile(tokenPath, []byte(token), 0600); e != nil {
		t.Fatal(e)
	}
	cfg.Access = accessConfig{OperatorID: "owner_" + strings.Repeat("e", 32), AdminTokenFile: tokenPath, LoginEnabled: new(true)}
	if cfg.Env == nil {
		cfg.Env = map[string]string{}
	}
	cfg.Env["TEAMX_SCION_BIN"] = filepath.Join(release, "bin/teamx-scion")
	cfg.Env["TEAMX_SCN_BIN"] = filepath.Join(release, "bin/scn")
	if ca != "" {
		cfg.Env["TEAMX_SCION_TLS_CA_FILE"] = ca
		cfg.Env["SSL_CERT_FILE"] = ca
		t.Setenv("SSL_CERT_FILE", ca)
	}
	t.Setenv("TEAMX_SCION_BIN", cfg.Env["TEAMX_SCION_BIN"])
	t.Setenv("TEAMX_SCN_BIN", cfg.Env["TEAMX_SCN_BIN"])
	m, e := newTeamRoomManager(dataRoot, teams, 24, cfg.Runtime)
	if e != nil {
		t.Fatal(e)
	}
	m.config.environment = startupEnvironment(cfg.Env)
	if ca != "" {
		pem, err := os.ReadFile(ca)
		pool := x509.NewCertPool()
		if err != nil || !pool.AppendCertsFromPEM(pem) {
			t.Fatal("isolated CA unavailable")
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
		m.platformHTTP = transport
		defer transport.CloseIdleConnections()
	}
	defer m.close()
	credentials, e := os.ReadFile(os.Getenv("TEAMX_SCION_TEST_CREDENTIALS"))
	if e != nil {
		t.Fatal("existing copied credentials unavailable")
	}
	profileID := strings.Repeat("c", 32)
	credentialPath := filepath.Join(dataRoot, "scion-profiles", profileID, "credentials.json")
	if e = os.MkdirAll(filepath.Dir(credentialPath), 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(credentialPath, credentials, 0600); e != nil {
		t.Fatal(e)
	}
	account := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("d", 32), Provider: "scion", Name: "Isolated archive Epic acceptance", URL: origin, CLIProfile: &platform.CLIProfile{Version: 1, Brand: "scion", Profile: profileID, Executable: cfg.Env["TEAMX_SCION_BIN"], CLIVersion: scion.CLIVersion}})
	account = verifyScion(t, m, account)
	if account.Validation.Account.ID.Value != subject {
		t.Fatal("archive connection subject mismatch")
	}
	if e = m.close(); e != nil {
		t.Fatal(e)
	}
	configPath := filepath.Join(output, "config.toml")
	encoded, e := toml.Marshal(cfg)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(configPath, encoded, 0600); e != nil {
		t.Fatal(e)
	}
	input := map[string]any{"output": output, "release": release, "config": configPath, "token_file": tokenPath, "credentials_file": credentialPath, "origin": origin, "repo": repo, "subject": subject, "account_id": account.ID, "account_version": account.Version, "operator": cfg.Access.OperatorID}
	input["ca_file"] = ca
	input["code_workflow"] = code
	if os.Getenv("TEAMX_COLLABORATION_PUBLIC_DIAMOND") == "1" {
		if !code || ca != "" || os.Getenv("TEAMX_COLLABORATION_M4_MODE") != "" {
			t.Fatal("Public diamond requires public HTTPS code workflow without M4 or isolated Hub")
		}
		var approval struct {
			Origin, Repository, Subject, RunID, Target string
			Approved                                   bool
		}
		raw, err := os.ReadFile(os.Getenv("TEAMX_COLLABORATION_PUBLIC_DIAMOND_APPROVAL"))
		if err != nil || json.Unmarshal(raw, &approval) != nil || !approval.Approved ||
			approval.Origin != origin || approval.Repository != repo || approval.Subject != subject ||
			approval.RunID != filepath.Base(output) || approval.Target != "acceptance/"+approval.RunID ||
			!regexp.MustCompile(`^diamond-[0-9]{8}-[0-9]{2}$`).MatchString(approval.RunID) {
			t.Fatal("Public diamond requires this run's approved exact origin/repository/subject/run ID/acceptance target")
		}
		input["public_diamond"] = map[string]string{"run_id": approval.RunID, "target": approval.Target}
	}
	input["agent_simplification"] = code && os.Getenv("TEAMX_SCION_TEST_AGENT_SIMPLIFICATION") == "1"
	if mode := os.Getenv("TEAMX_COLLABORATION_M4_MODE"); mode != "" {
		if !code || mode != "auto" && mode != "lead_review" {
			t.Fatal("M4 requires a code archive and an explicit supported merge mode")
		}
		input["merge_mode"] = mode
		input["service_reviewed"] = os.Getenv("TEAMX_COLLABORATION_P3V") == "1"
		input["reviewer_credentials"] = os.Getenv("TEAMX_COLLABORATION_M4_REVIEWER_CREDENTIALS")
		input["reviewer_subject"] = os.Getenv("TEAMX_COLLABORATION_M4_REVIEWER")
		input["transport_evidence"] = os.Getenv("TEAMX_COLLABORATION_M4_TRANSPORT_EVIDENCE")
		recovery := os.Getenv("TEAMX_COLLABORATION_M4_RECOVERY")
		if recovery == "" {
			recovery = "crash"
		}
		if recovery == "worker-crash" {
			if ca == "" || mode != "lead_review" || input["service_reviewed"] != true || os.Getenv("TEAMX_COLLABORATION_W2C") != "1" || !filepath.IsAbs(os.Getenv("TEAMX_W3B_WORKER")) || os.Getenv("TEAMX_SCION_TEST_ARCHIVE_PREFLIGHT") == "1" {
				t.Fatal("worker-crash requires the isolated reviewed W2c workflow and an external Worker")
			}
		} else if recovery != "normal" && recovery != "crash" {
			t.Fatal("M4 recovery must be normal, crash or worker-crash")
		}
		input["recovery_mode"] = recovery
	}
	if gateway != "" && (runtime.GOOS != "linux" || os.Getenv("TEAMX_COLLABORATION_W2C") != "1" ||
		input["recovery_mode"] != "normal" || os.Getenv("TEAMX_W3B_WORKER") != "" || os.Getenv("TEAMX_SCION_TEST_ARCHIVE_PREFLIGHT") == "1") {
		t.Fatal("gateway acceptance requires Linux, isolated reviewed W2c, normal restart and a separate Worker")
	}
	if scenario := os.Getenv("TEAMX_COLLABORATION_W2C"); scenario != "" {
		if scenario == "isolated-diamond" {
			if !code || ca == "" || input["merge_mode"] != nil || !regexp.MustCompile(`^diamond-[0-9]{8}-[0-9]{2}$`).MatchString(filepath.Base(output)) {
				t.Fatal("isolated diamond requires disposable HTTPS Hub and a new diamond run directory")
			}
			input["isolated_diamond"] = map[string]string{"run_id": filepath.Base(output), "target": "acceptance/" + filepath.Base(output)}
		} else if scenario != "1" {
			t.Fatal("unknown W2c scenario")
		}
		strict := ca != "" && input["merge_mode"] == "lead_review" && input["service_reviewed"] == true && (input["recovery_mode"] == "normal" || input["recovery_mode"] == "worker-crash")
		if !strict && input["isolated_diamond"] == nil && input["public_diamond"] == nil {
			t.Fatal("W2c needs an approved public diamond or isolated reviewed P3v with normal restart or external Worker crash verification")
		}
		if gateway != "" {
			input["gateway"] = gateway
			arch := os.Getenv("TEAMX_W3B_WORKER_ARCH")
			if arch == "" {
				arch = "arm64"
			}
			system := os.Getenv("TEAMX_W3B_WORKER_OS")
			if system == "" {
				system = "darwin"
			}
			if !(workerlink.Hello{OS: system, Arch: arch, MaxWorkers: 1}).SupportsCodex() {
				t.Fatal("unsupported Codex Worker target", system, arch)
			}
			input["worker_os"] = system
			input["worker_arch"] = arch
		} else {
			for _, key := range []string{"TEAMX_CODEX_BINARY", "TEAMX_CODEX_AUTH"} {
				if !filepath.IsAbs(os.Getenv(key)) {
					t.Fatal("absolute path required", key)
				}
			}
		}
		input["codex_worker"] = true
	}
	input["preflight_only"] = os.Getenv("TEAMX_SCION_TEST_ARCHIVE_PREFLIGHT") == "1"
	encoded, _ = json.MarshalIndent(input, "", "  ")
	inputPath := filepath.Join(output, "input.json")
	if e = os.WriteFile(inputPath, encoded, 0600); e != nil {
		t.Fatal(e)
	}
	cmd := exec.CommandContext(t.Context(), "python3", "testdata/collaboration_archive_real.py", inputPath)
	log, e := cmd.CombinedOutput()
	_ = os.WriteFile(filepath.Join(output, "driver.log"), log, 0600)
	if e != nil {
		t.Fatal("archive Epic failed; inspect preserved driver/report", e)
	}
}
