package dsh

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/hostboot"
)

func (ref reference) localExecutionStopped() bool {
	if ref.Execution != nil {
		return false
	}
	sameHost, sameBoot := ref.Boot.CompareCurrent()
	if !sameHost {
		return false
	}
	if !sameBoot {
		return true
	}
	// Only a quiescent native session can be checked on the original boot.
	// A reused PID or process group blocks reset. Never signal a saved PID.
	if ref.IdleGroup <= 1 {
		return false
	}
	table, err := processTable()
	if err != nil || len(table) == 0 {
		return false
	}
	for _, row := range table {
		if row.pid == ref.IdleGroup || row.group == ref.IdleGroup {
			return false
		}
	}
	return true
}

func launchBoot(opts Options) *hostboot.Identity {
	if opts.Execution != nil {
		return nil
	}
	return hostboot.Current()
}

type reference struct {
	CredentialBridge bool                     `json:"credentialBridge,omitempty"` // Read only for pre-gateway sessions.
	IdleGroup        int                      `json:"idleGroup,omitempty"`
	Boot             *hostboot.Identity       `json:"localBoot,omitempty"`
	Execution        *agent.ExecutionIdentity `json:"execution,omitempty"`
	ScriptSHA256     []string                 `json:"scriptSHA256,omitempty"`
	Version          int                      `json:"version"`
	Artifact         Artifact                 `json:"artifact"`
	BinaryPath       string                   `json:"binaryPath"`
	BinaryArgs       []string                 `json:"binaryArgs,omitempty"`
	BinarySHA256     string                   `json:"binarySHA256"`
	AgentInfo        json.RawMessage          `json:"agentInfo"`
	Workspace        string                   `json:"workspace"`
	SessionID        string                   `json:"sessionId"`
	ConfigSHA256     string                   `json:"configSHA256,omitempty"`
	Stopped          bool                     `json:"stopped,omitempty"`
}

func runtimeArtifact(info json.RawMessage) (Artifact, error) {
	var identity struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(info, &identity); err != nil || strings.TrimSpace(identity.Name) == "" ||
		strings.TrimSpace(identity.Version) == "" || len(identity.Name) > 1024 || len(identity.Version) > 1024 {
		return Artifact{}, fmt.Errorf("%w: DSH must advertise its runtime name and version", ErrProtocol)
	}
	return Artifact{Source: identity.Name, Version: identity.Version}, nil
}

// CheckResume checks durable shutdown evidence without launching a process.
// Resume repeats this check under the directory lock and validates configuration.
func CheckResume(dir string) error {
	lock, err := lockDirectory(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	_, err = recoveryReference(dir)
	return err
}

// CheckReset verifies that the old execution has stopped. Unlike CheckResume,
// it allows discarding an unhealthy Session after an operator reset or a bounded
// service recovery that preserves enabled intent and verifies action outcomes.
func CheckReset(dir string) error {
	lock, err := lockDirectory(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	ref, err := readReference(dir)
	if err == nil && ref.Stopped {
		return nil // Normal shutdown evidence from older versions is sufficient.
	}
	f, openErr := os.Open(filepath.Join(dir, "settled.json"))
	// A reboot only settles native processes. It cannot authorize ACP resume
	// or settle a remote execution, tool outcome or collaboration claim.
	if errors.Is(openErr, os.ErrNotExist) && err == nil && ref.localExecutionStopped() {
		return nil
	}
	if openErr != nil {
		return fmt.Errorf("%w: old execution has no verified settlement", ErrRecoveryUnsupported)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256 {
		return fmt.Errorf("%w: invalid settlement evidence", ErrRecoveryUnsupported)
	}
	var record struct {
		Version int `json:"version"`
	}
	dec := json.NewDecoder(io.LimitReader(f, 256))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&record); err != nil || record.Version != 1 || dec.Decode(new(any)) != io.EOF {
		return fmt.Errorf("%w: invalid settlement evidence", ErrRecoveryUnsupported)
	}
	return nil
}

func recoveryReference(dir string) (reference, error) {
	ref, err := readReference(dir)
	if err == nil && !ref.Stopped {
		return ref, fmt.Errorf("%w: no verified normal shutdown", ErrRecoveryUnsupported)
	}
	return ref, err
}

func readReference(dir string) (reference, error) {
	var ref reference
	f, err := os.Open(filepath.Join(dir, "backend.json"))
	if err != nil {
		return ref, fmt.Errorf("%w: missing backend reference", ErrRecoveryUnsupported)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return ref, fmt.Errorf("%w: oversized or invalid backend reference", ErrRecoveryUnsupported)
	}
	dec := json.NewDecoder(io.LimitReader(f, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ref); err != nil {
		return ref, fmt.Errorf("%w: invalid backend reference", ErrRecoveryUnsupported)
	}
	if dec.Decode(new(any)) != io.EOF || ref.Version != 1 || ref.SessionID == "" || len(ref.SessionID) > 1024 || ref.ConfigSHA256 == "" {
		return ref, fmt.Errorf("%w: no verified normal shutdown", ErrRecoveryUnsupported)
	}
	return ref, nil
}

func configDigest(opts Options) string {
	bridge := ""
	if opts.InputBridge {
		sum := sha256.Sum256(inputBridgePlugin)
		bridge = hex.EncodeToString(sum[:])
	}
	ref := ""
	if opts.Credential != nil {
		ref = opts.Credential.Ref
	}
	data, _ := json.Marshal(struct {
		Routing          string `json:",omitempty"`
		DisableSubagents bool   `json:",omitempty"`
		CapabilityDigest string `json:",omitempty"`
		InputBridge      string `json:",omitempty"`
		Instructions     string
		Model            ModelConfig
		CredentialRef    string          `json:",omitempty"`
		MCPServers       []MCPHTTPServer `json:",omitempty"`
	}{opts.routingDigest(), opts.DisableSubagents, opts.CapabilityDigest, bridge, opts.Instructions, opts.Model, ref, mcpIdentity(opts.MCPServers)})
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

// CheckResumeConfig verifies original-session compatibility without launching or consuming evidence.
func CheckResumeConfig(opts Options) error {
	if err := opts.checkRouting(); err != nil {
		return errors.Join(ErrRecoveryUnsupported, err)
	}
	var err error
	opts, err = routeEndpoints(opts)
	if err != nil {
		return err
	}
	opts.BinaryPath, err = filepath.EvalSymlinks(opts.BinaryPath)
	if err != nil {
		return err
	}
	opts.Workspace, err = filepath.EvalSymlinks(opts.Workspace)
	if err != nil {
		return err
	}
	if opts.Model.Protocol == "" {
		opts.Model.Protocol = "deepseek-messages"
	}
	// prepare canonicalizes this path before materializing bridge paths. The
	// read-only preflight must compare against the same physical directory.
	opts.StateDir, err = filepath.EvalSymlinks(opts.StateDir)
	if err != nil {
		return err
	}
	lock, err := lockDirectory(opts.StateDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	ref, err := recoveryReference(opts.StateDir)
	if err != nil {
		return err
	}
	return checkResumeConfig(&opts, ref, false)
}

func checkResumeConfig(opts *Options, ref reference, upgradeProfile bool) error {
	dir := opts.StateDir
	if opts.ResumeFrozenInstructions {
		// Both callers hold the original directory lock. Load only this
		// generation's existing text; the digest comparison below authenticates
		// it together with the requested model, input bridge and capabilities.
		text, err := readFrozenInstructions(dir, opts.Limits.InputBytes)
		if err != nil {
			return err
		}
		opts.Instructions = text
	}
	scripts, err := scriptDigests(opts.BinaryArgs)
	if err != nil {
		return err
	}
	if (len(ref.ScriptSHA256) > 0 || ref.Execution != nil) && !slices.Equal(scripts, ref.ScriptSHA256) {
		return errors.Join(ErrRecoveryUnsupported, errors.New("DSH script bytes changed"))
	}
	if err := checkExecutionIdentity(*opts, ref.Execution); err != nil {
		return err
	}
	hash, err := executableDigest(opts.BinaryPath)
	if err != nil {
		return err
	}
	if (opts.Artifact != (Artifact{}) && ref.Artifact != opts.Artifact) || ref.BinaryPath != opts.BinaryPath || !slices.Equal(ref.BinaryArgs, opts.BinaryArgs) ||
		ref.BinarySHA256 != hash || ref.Workspace != opts.Workspace || ref.ConfigSHA256 != configDigest(*opts) {
		return fmt.Errorf("%w: backend configuration changed", ErrRecoveryUnsupported)
	}
	if _, err := runtimeArtifact(ref.AgentInfo); err != nil {
		return fmt.Errorf("%w: missing recorded DSH runtime identity", ErrRecoveryUnsupported)
	}
	for _, name := range []string{"home", "agents"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.IsDir() {
			return fmt.Errorf("%w: missing backend history directory", ErrRecoveryUnsupported)
		}
	}
	patch, err := json.MarshalIndent(profile(*opts), "", "  ")
	if err != nil {
		return err
	}
	patchName := filepath.Join("home", "cordis.patch.yml")
	files := map[string][]byte{filepath.Join("home", "AGENTS.md"): []byte(opts.Instructions), patchName: append(patch, '\n')}
	if opts.Model.AutoProfile != "" {
		info, err := os.Lstat(opts.routingPath())
		if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(opts.Routing.Source)) {
			return fmt.Errorf("%w: invalid routing plugin", ErrRecoveryUnsupported)
		}
		files[filepath.Base(opts.routingPath())] = []byte(opts.Routing.Source)
	}
	legacyProfile := false
	for name, expected := range files {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("%w: missing backend configuration", ErrRecoveryUnsupported)
		}
		data, readErr := io.ReadAll(io.LimitReader(f, (1<<20)+1))
		_ = f.Close()
		if readErr == nil && bytes.Equal(data, expected) {
			continue
		}
		if readErr == nil && name == patchName && matchesLegacyProfile(*opts, ref.CredentialBridge, data) {
			legacyProfile = true
			continue
		}
		return fmt.Errorf("%w: materialized backend configuration changed", ErrRecoveryUnsupported)
	}
	if upgradeProfile && legacyProfile {
		return atomicJSON(filepath.Join(dir, "home"), "cordis.patch.yml", profile(*opts))
	}
	return nil
}

// Accept only an exact profile previously generated for these options. Resume
// replaces it before launch, so a retired native plugin is never loaded.
func matchesLegacyProfile(opts Options, bridge bool, data []byte) bool {
	if opts.Model.AutoProfile != "" {
		return false
	}
	matches := func(patches []map[string]any) bool {
		old, err := json.MarshalIndent(patches, "", "  ")
		return err == nil && bytes.Equal(data, append(old, '\n'))
	}
	if bridge {
		patches := modelProfile(opts)
		// SRT channel sessions have a different, incompatible execution policy.
		if _, native := selectedExecution(opts).(nativeExecution); !native || opts.Model.APIKeyEnv != "OPENAI_API_KEY" || !opts.InputBridge {
			return false
		}
		i := slices.IndexFunc(patches, func(p map[string]any) bool { return p["id"] == "acp" && p["inject"] != nil })
		if i < 0 {
			return false
		}
		return matches(slices.Insert(patches, i,
			map[string]any{"id": "credentials", "config": map[string]any{"path": filepath.Join(filepath.Dir(opts.StateDir), "member-credentials.yaml")}},
			map[string]any{"insert": []map[string]any{{"id": "teamx-credential-bridge", "name": filepath.Join(opts.StateDir, "home", "credential_bridge.mjs")}}},
		))
	}
	if opts.Model.WebTools != (agent.WebTools{}) {
		return false
	}
	if opts.Model.Protocol != "openai-completions" {
		return matches(modelProfile(opts))
	}
	// Older profiles with and without compaction used smaller token defaults.
	if opts.Model.ContextWindow == 0 {
		opts.Model.ContextWindow = 65536
	}
	if opts.Model.MaxTokens == 0 {
		opts.Model.MaxTokens = 4096
	}
	return matches(modelProfile(opts)) || matches(baseProfile(opts))
}

func readFrozenInstructions(dir string, limit int) (string, error) {
	if limit <= 0 || limit > 1<<20 {
		limit = 1 << 20
	}
	fail := func() (string, error) {
		return "", fmt.Errorf("%w: frozen Session instructions unavailable or invalid", ErrRecoveryUnsupported)
	}
	home := filepath.Join(dir, "home")
	info, err := os.Lstat(home)
	if err != nil || !info.IsDir() {
		return fail()
	}
	path := filepath.Join(home, "AGENTS.md")
	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return fail()
	}
	f, err := os.Open(path)
	if err != nil {
		return fail()
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return fail()
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(data) > limit {
		return fail()
	}
	return string(data), nil
}

func prepare(opts *Options, resume bool) (*os.File, reference, error) {
	var ref reference
	if err := os.MkdirAll(opts.StateDir, 0700); err != nil {
		return nil, ref, err
	}
	dir, err := filepath.EvalSymlinks(opts.StateDir)
	if err != nil {
		return nil, ref, err
	}
	opts.StateDir = dir
	lock, err := lockDirectory(dir)
	if err != nil {
		return nil, ref, err
	}
	failed := true
	defer func() {
		if failed {
			_ = lock.Close()
		}
	}()
	if resume {
		ref, err = recoveryReference(dir)
		if err != nil {
			return nil, ref, err
		}
		if err := checkResumeConfig(opts, ref, true); err != nil {
			return nil, ref, err
		}
		// Consume settlement evidence before any launch, including failed
		// resumes. A free directory lock alone cannot authorize replacement.
		if err := os.Remove(filepath.Join(dir, "settled.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, ref, err
		}
		// Consume shutdown evidence before any launch. A crash or failed resume
		// cannot be retried by simply observing that the directory lock is free.
		ref.Stopped = false
		ref.IdleGroup = 0
		ref.Boot = launchBoot(*opts)
		if err := atomicJSON(dir, "backend.json", ref); err != nil {
			return nil, ref, err
		}
		failed = false
		return lock, ref, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, ref, err
	}
	for _, entry := range entries {
		if entry.Name() != ".lock" {
			return nil, ref, ErrRecoveryUnsupported
		}
	}
	// A startup marker also prevents silent reuse after a failure before the
	// final backend reference is published. It never contains a PID or secret.
	if err := atomicJSON(dir, "opening.json", map[string]int{"version": 1}); err != nil {
		return nil, ref, err
	}
	for _, name := range []string{"home", "agents"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			return nil, ref, err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "home", "AGENTS.md"), []byte(opts.Instructions), 0600); err != nil {
		return nil, ref, err
	}
	if opts.Model.AutoProfile != "" {
		if err := os.WriteFile(opts.routingPath(), []byte(opts.Routing.Source), 0600); err != nil {
			return nil, ref, err
		}
	}
	if opts.probe != nil {
		if err := os.WriteFile(filepath.Join(dir, "probe.mjs"), probeTool, 0600); err != nil {
			return nil, ref, err
		}
	}
	if opts.InputBridge {
		if directory := filepath.Dir(InputBindingPath(dir, opts.Execution)); directory != dir {
			if err := os.Mkdir(directory, 0700); err != nil {
				return nil, ref, err
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "input_bridge.mjs"), inputBridgePlugin, 0600); err != nil {
			return nil, ref, err
		}
	}
	if err := atomicJSON(filepath.Join(dir, "home"), "cordis.patch.yml", profile(*opts)); err != nil {
		return nil, ref, err
	}
	failed = false
	return lock, ref, nil
}

const modelRequestMaxRetries = 5

func profile(opts Options) []map[string]any {
	patches := modelProfile(opts)
	if opts.ExecutionBinding.Probe || opts.probe != nil {
		return patches
	}
	m := opts.Model
	if m.Protocol == "deepseek-messages" {
		// Never forward a custom Messages endpoint's credential to DeepSeek.
		switch strings.TrimRight(m.BaseURL, "/") {
		case "", "https://api.deepseek.com/anthropic", "https://api.deepseek.com/anthropic/v1":
			return append(patches, map[string]any{"id": "web-search-deepseek", "config": map[string]any{
				"baseURL": "https://api.deepseek.com/anthropic/v1", "apiKeyEnv": m.APIKeyEnv,
			}})
		}
	}
	base := m.webBaseURL()
	if base == "" || m.WebTools == (agent.WebTools{}) {
		return patches
	}
	// DSH prefers its independent Search API on the teamx route.
	config := map[string]any{}
	if m.WebTools.Search {
		config["searchBaseURL"], config["searchApiKeyEnv"] = base, m.APIKeyEnv
	}
	if m.WebTools.Fetch {
		config["fetchBaseURL"], config["fetchApiKeyEnv"] = base, m.APIKeyEnv
		patches = append(patches, map[string]any{"id": "web", "config": map[string]any{"fetchProvider": "deepseek-fetch-api"}})
	}
	return append(patches, map[string]any{"id": "web-deepseek-api", "config": config})
}

func modelProfile(opts Options) []map[string]any {
	patches := baseProfile(opts)
	if opts.Model.Protocol != "openai-completions" {
		return patches
	}
	window, output := opts.Model.tokenLimits()
	headroom := compactionHeadroom(window, output)
	policy := map[string]any{
		"provider": provider(opts.Model), "model": opts.Model.ModelID,
		"headroomTokens": headroom, "maxTokens": min(headroom, output),
	}
	return append(patches, map[string]any{"id": "compaction-basic", "config": map[string]any{
		"modelPolicies": []map[string]any{policy},
	}})
}

func baseProfile(opts Options) []map[string]any {
	acp := map[string]any{"provider": provider(opts.Model), "model": opts.Model.ModelID}
	ready := []string{"acpAppStartup"}
	patches := []map[string]any{
		{"id": "acp", "config": acp},
		{"id": "approval", "config": map[string]any{"policy": "ask"}},
		{"id": "sandbox-policy", "config": map[string]any{"mode": "workspace-write"}},
	}
	if opts.DisableSubagents {
		// Disable the tools at registration, including their native prompt sections.
		for _, id := range []string{"tool-subagent", "tool-subagent-fork", "tool-subagent-control", "tool-workflow", "tool-agent-team"} {
			patches = append(patches, map[string]any{"id": id, "disabled": true})
		}
	}
	if opts.InputBridge {
		ready = append(ready, "teamxInputBridgeReady")
		patches = append(patches,
			map[string]any{"id": "acp", "inject": ready, "config": acp},
			map[string]any{"insert": []map[string]any{{"id": "teamx-input-bridge", "name": filepath.Join(opts.StateDir, "input_bridge.mjs"), "config": inputBridgeConfig(opts)}}},
		)
	}
	if opts.probe != nil {
		ready = append(ready, "teamxProbeReady")
		config := map[string]any{"receipt": opts.probe.receipt, "maxRequests": 4 * (modelRequestMaxRetries + 1)}
		if base := opts.Model.webBaseURL(); base != "" {
			config["webBaseURL"], config["apiKeyEnv"] = base, opts.Model.APIKeyEnv
		}
		patches = append(patches,
			map[string]any{"id": "acp", "inject": ready, "config": acp},
			// Four logical requests, each with the provider's initial attempt and
			// bounded retries. The probe's time and tool-call limits still apply.
			map[string]any{"insert": []map[string]any{{"id": "teamx-probe", "name": filepath.Join(opts.StateDir, "probe.mjs"), "config": config}}},
		)
	}
	if opts.Model.Protocol == "deepseek-messages" {
		config := map[string]any{"apiKeyEnv": opts.Model.APIKeyEnv}
		if opts.Model.ReasoningEffort != "" {
			config["reasoningEffort"] = opts.Model.ReasoningEffort
		}
		if opts.Model.MaxTokens != 0 {
			config["maxTokens"] = opts.Model.MaxTokens
		}
		if opts.Model.BaseURL != "" {
			config["baseURL"] = opts.Model.BaseURL
		}
		return append(patches, map[string]any{"id": "llm-deepseek", "config": config})
	}
	route := openAIRoute(opts.Model)
	patches = append(patches, map[string]any{"id": "llm-deepseek", "disabled": true})
	if opts.Model.AutoProfile == "" {
		return append(patches, map[string]any{"id": "llm-pi-ai", "config": map[string]any{"providers": map[string]any{provider(opts.Model): route}}})
	}
	config := map[string]any{"route": route, "profile": opts.Model.AutoProfile}
	if opts.probe != nil {
		config["probe"] = true
	}
	return append(patches,
		map[string]any{"id": "llm-pi-ai", "disabled": true},
		map[string]any{"insert": []map[string]any{{"id": opts.Routing.ID, "name": opts.routingPath(), "config": config}}},
		map[string]any{"id": "acp", "inject": append(ready, opts.Routing.Ready), "config": acp},
	)
}

func openAIRoute(m ModelConfig) map[string]any {
	contextWindow, maxTokens := m.tokenLimits()
	model := map[string]any{"id": m.ModelID, "contextWindow": contextWindow, "maxTokens": maxTokens}
	if len(m.InputModalities) > 0 {
		model["input"] = slices.Clone(m.InputModalities)
	}
	route := map[string]any{
		"apiKeyEnv": m.APIKeyEnv, "api": "openai-completions", "baseURL": m.BaseURL,
		"models": []map[string]any{model},
		// Retry transient model requests within the same DSH turn. Leave enough
		// time for rate-limit windows to clear without synchronizing callers.
		"retryPolicy": map[string]any{
			"mode": "normal", "maxRetries": modelRequestMaxRetries,
			"backoff": map[string]any{
				"initialDelayMs": 5000, "maxDelayMs": 60000, "jitterRatio": 0.2,
			},
		},
	}
	if effort := m.ReasoningEffort; effort != "" {
		route["reasoning"] = effort
		// DSH requires at least one non-off level even when off is selected.
		efforts := map[string]any{"off": nil, "high": "high"}
		if effort != "off" {
			efforts[effort] = effort
		}
		model["reasoningEfforts"] = efforts
		if m.deepseek() {
			// DeepSeek gateways may think by default: omitting reasoning_effort
			// alone does not disable thinking. Keep their system-role dialect.
			model["compat"] = map[string]any{"thinkingFormat": "deepseek", "supportsDeveloperRole": false}
		}
	}
	if flag := m.Compat.SupportsDeveloperRole; flag != nil {
		compat, _ := model["compat"].(map[string]any)
		if compat == nil {
			compat = map[string]any{}
		}
		compat["supportsDeveloperRole"] = *flag
		model["compat"] = compat
	}
	return route
}

func inputBridgeConfig(opts Options) map[string]any {
	c := map[string]any{"bindingPath": InputBindingPath(opts.StateDir, opts.Execution)}
	if entry, version := runningInputInstallation(opts); entry != "" {
		c["runtimeVersion"] = version
		c["runtimeEntry"] = entry
		c["runtimeSessionPath"] = runtimeSessionPath(opts)
	}
	if _, ok := opts.Execution.(agent.EndpointRouter); ok {
		c["executionProxy"] = true
	}
	return c
}

func runtimeSessionPath(opts Options) string {
	return filepath.Join(filepath.Dir(InputBindingPath(opts.StateDir, opts.Execution)), "runtime-session.json")
}

func provider(model ModelConfig) string {
	if model.Protocol == "deepseek-messages" {
		return "deepseek-official"
	}
	return "teamx"
}

func atomicJSON(dir, name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(append(data, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func executableDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

type configOption struct {
	ID           string        `json:"id"`
	CurrentValue string        `json:"currentValue"`
	Options      []configValue `json:"options"`
}

type configValue struct {
	Value   string        `json:"value"`
	Group   string        `json:"group"`
	Options []configValue `json:"options"`
}

func reasoningValue(options []configOption, effort string) bool {
	var contains func([]configValue) bool
	contains = func(values []configValue) bool {
		for _, value := range values {
			if value.Value == effort || contains(value.Options) {
				return true
			}
		}
		return false
	}
	for _, option := range options {
		if option.ID == "reasoning_effort" {
			return contains(option.Options)
		}
	}
	return false
}

func modelValue(options []configOption, model ModelConfig) (string, error) {
	for _, option := range options {
		if option.ID != "model" {
			continue
		}
		for _, group := range option.Options {
			if group.Group != provider(model) {
				continue
			}
			for _, row := range group.Options {
				var pair []string
				if json.Unmarshal([]byte(row.Value), &pair) == nil && len(pair) == 2 && pair[0] == provider(model) && pair[1] == model.ModelID {
					return row.Value, nil
				}
			}
		}
	}
	return "", fmt.Errorf("configured DSH model is not advertised")
}
