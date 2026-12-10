//go:build e2e

package room

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Audit an actual settled DSH Session against a preceding embedded guide.
// Model/runtime/cwd/input contract stay identical. The old Instructions alone
// are supplied by the test hook simulating the preceding service's generator;
// the candidate recovery uses the unmodified production componentOptions path.
func TestPlatformConfigurationFrozenSessionRealDSH(t *testing.T) {
	output := os.Getenv("TEAMX_C4_SESSION_OUTPUT")
	if output == "" {
		t.Skip("explicit model config, prior agent guide and fresh output required")
	}
	config, guidePath := os.Getenv("TEAMX_C4_SESSION_MODEL_CONFIG"), os.Getenv("TEAMX_C4_SESSION_PRIOR_GUIDE")
	if !filepath.IsAbs(output) || !filepath.IsAbs(config) || !filepath.IsAbs(guidePath) {
		t.Fatal("absolute opt-in inputs required")
	}
	if err := os.Mkdir(output, 0700); err != nil {
		t.Fatal(err)
	}
	report := map[string]any{"status": "failed", "scope": "real settled DSH; only embedded agent guide changes", "remote_business_writes": 0}
	defer func() {
		data, _ := json.MarshalIndent(report, "", "  ")
		_ = os.WriteFile(filepath.Join(output, "report.json"), data, 0600)
	}()
	prior, err := os.ReadFile(guidePath)
	if err != nil || len(prior) == 0 || strings.TrimSpace(string(prior)) == strings.TrimSpace(dshAgentGuide) {
		t.Fatal("distinct prior embedded guide required", err)
	}
	// Isolate C2's two platform-guidance paragraphs from unrelated concurrent
	// collaboration wording. All remaining candidate instructions stay equal.
	priorGuide := dshAgentGuide
	for _, prefix := range []string{"For explicit human requests about your own platform settings,", "Plain onboarding to a currently supported platform"} {
		paragraph := func(guide string) string {
			for _, part := range strings.Split(guide, "\n\n") {
				if strings.HasPrefix(part, prefix) {
					return part
				}
			}
			t.Fatal("platform guidance paragraph missing")
			return ""
		}
		priorGuide = strings.Replace(priorGuide, paragraph(dshAgentGuide), paragraph(string(prior)), 1)
	}
	prior = []byte(priorGuide)
	if priorGuide == dshAgentGuide {
		t.Fatal("C2 guidance must differ")
	}
	report["guide_difference"] = "only two C2 platform guidance paragraphs; all other candidate instructions unchanged"
	report["prior_guide_sha256"] = fmt.Sprintf("%x", sha256.Sum256(prior))
	report["candidate_guide_sha256"] = fmt.Sprintf("%x", sha256.Sum256([]byte(dshAgentGuide)))
	cfg, err := loadStartupConfig(config, true)
	if err != nil || cfg.Runtime == nil || cfg.Models == nil {
		t.Fatal("runtime/model required", err)
	}
	entry, err := cfg.Models.resolve(modelSelection{Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := newModelCredentials(filepath.Dir(config))
	if err != nil {
		t.Fatal(err)
	}
	credential, err := credentials.get(entry.CredentialRef)
	if err != nil {
		t.Fatal(err)
	}
	// This fixture uses the legacy environment-style model identity (no managed
	// model snapshot). Keep the same credential value without introducing a
	// managed reference that the service's legacy preflight cannot reconstruct.
	legacyCredential := *credential
	legacyCredential.Ref = ""
	credential = &legacyCredential
	h := newRoomHarnessWithTimeout(t, historyRoom(1, "saved original human message"), nil, 3*time.Minute)
	id := h.memberID("A", "generation-A")
	opts := adapterOptions(h.store, id)
	opts.CLIPath = productionFixtureCLI(t)
	profile := dshProfile{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: output, Model: entry.materialize(), Instructions: "Remember the first private token. Reply only with the requested token. Never use tools, delegate or take actions."}
	backend := dshBackend{store: h.store, profile: profile}
	var originalOptions dsh.Options
	var native *dsh.Session
	backend.open = func(ctx context.Context, component dsh.Options) (dshComponent, error) {
		component.Instructions = strings.Replace(component.Instructions, strings.TrimSpace(dshAgentGuide), strings.TrimSpace(string(prior)), 1)
		component.Credential = credential
		originalOptions = component
		var err error
		native, err = dsh.Open(ctx, component)
		if err != nil {
			return nil, err
		}
		return native, err
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	session, err := backend.OpenSession(ctx, opts)
	if err != nil {
		t.Fatal("preceding service open", err)
	}
	token, _ := newOpaqueID()
	first, runErr := native.Run(ctx, "Remember this private token: "+token+". Reply only with it.")
	closeErr := session.Close(ctx)
	if runErr != nil || closeErr != nil || !strings.Contains(first.Text, token) {
		t.Fatal("prior Session did not settle", runErr, closeErr)
	}
	reference, exists, err := backend.reference(opts)
	if err != nil || !exists {
		t.Fatal("missing original reference", err)
	}
	backendPath := filepath.Join(originalOptions.StateDir, "backend.json")
	readIdentity := func() map[string]any {
		t.Helper()
		data, err := os.ReadFile(backendPath)
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if json.Unmarshal(data, &v) != nil {
			t.Fatal("invalid native reference")
		}
		return v
	}
	original := readIdentity()
	report["original_session_id"], report["generation"] = original["sessionId"], reference.Directory
	if err := dsh.CheckResumeConfig(originalOptions); err != nil {
		t.Fatal("original frozen config rejected", err)
	}
	control, err := dsh.Resume(ctx, originalOptions)
	if err != nil {
		t.Fatal("control resume", err)
	}
	recalled, runErr := control.Run(ctx, "Return the first private token from our preceding conversation; no tool calls.")
	closeErr = control.Close(ctx)
	if runErr != nil || closeErr != nil || !strings.Contains(recalled.Text, token) || readIdentity()["sessionId"] != original["sessionId"] {
		t.Fatal("original frozen Session control failed", runErr, closeErr)
	}
	report["original_config_resume"] = "passed; same native Session and remembered private context"
	homeBefore, _ := os.ReadFile(filepath.Join(originalOptions.StateDir, "home", "AGENTS.md"))
	// Startup admission must agree with the actual recovery below, including
	// conversion through the selected factory's public Launch boundary.
	svc := &service{store: h.store, cliPath: opts.CLIPath, endpoint: "http://127.0.0.1:1", info: ServiceInfo{RoomIdentity: id.RoomIdentity, ServiceEpoch: "candidate"}, inboxMode: "cli", dshProfiles: map[string]dshProfile{"frozen-guide": profile}}
	preflight, err := svc.inspectBackendRecovery(opts, RunnerConfig{Kind: "dsh", Profile: "frozen-guide"}, AgentSnapshot{MemberIdentity: id}, true)
	if err != nil || !preflight.resume || preflight.blocked != "" || preflight.reference.Directory != reference.Directory {
		t.Fatal("candidate startup disagrees with frozen Session recovery", preflight, err)
	}
	report["candidate_startup_preflight"] = "passed; original generation admitted"
	backend.recover = true
	backend.open = func(ctx context.Context, component dsh.Options) (dshComponent, error) {
		component.Credential = credential
		session, err := dsh.Resume(ctx, component)
		if err != nil {
			return nil, err
		}
		native = session
		return session, nil
	}
	recovered, resumeErr := backend.OpenSession(ctx, opts)
	if errors.Is(resumeErr, dsh.ErrRecoveryUnsupported) {
		report["status"], report["blocker"] = "blocked", "candidate recomputes embedded guide; original Session configuration changes"
		t.Fatal("C4 frozen Session gate: guide-only change rejected original Session; original config control passed; no rotation performed")
	}
	if resumeErr != nil {
		if recovered != nil {
			_ = recovered.Close(ctx)
		}
		t.Fatal("candidate recovery", resumeErr)
	}
	defer recovered.Close(context.Background())
	// The candidate's production backend has restored the old guide. Exercise
	// the resumed native Session and verify that its private context survived.
	recalled, runErr = native.Run(ctx, "Return the first private token from our preceding conversation; no tool calls.")
	closeErr = recovered.Close(ctx)
	if runErr != nil || closeErr != nil || !strings.Contains(recalled.Text, token) {
		t.Fatal("candidate lost original private context", runErr, closeErr)
	}
	homeAfter, _ := os.ReadFile(filepath.Join(originalOptions.StateDir, "home", "AGENTS.md"))
	if !bytes.Equal(homeBefore, homeAfter) {
		t.Fatal("candidate rewrote frozen instructions")
	}
	report["original_evidence_preserved"] = true
	if readIdentity()["sessionId"] != original["sessionId"] {
		t.Fatal("candidate replaced original Session")
	}
	report["status"] = "passed"
}
