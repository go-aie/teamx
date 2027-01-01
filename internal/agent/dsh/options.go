// Package dsh owns one local DSH process and one ACP v1 session.
// It supports normal-session recovery, without a scheduling queue or crash takeover.
package dsh

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/modelrouting"
)

var (
	ErrBusy                  = errors.New("DSH session busy")
	ErrUnavailable           = errors.New("DSH session unavailable")
	ErrTransportClosed       = errors.New("ACP transport EOF")
	ErrLocked                = errors.New("DSH state directory locked")
	ErrRecoveryUnsupported   = errors.New("DSH original session recovery unavailable; require verified normal shutdown and matching backend state")
	ErrUncertain             = errors.New("DSH turn outcome may be uncertain; session disabled")
	ErrProtocol              = errors.New("invalid ACP protocol")
	ErrCancelled             = errors.New("DSH turn cancelled")
	ErrCleanupPending        = errors.New("DSH cleanup remains owned")
	ErrRateLimited           = errors.New("model service rate limited (HTTP 429); wait before retrying")
	ErrQuotaExceeded         = errors.New("model service quota exhausted; check account billing and quota")
	ErrModelNotFound         = errors.New("configured model not found (HTTP 404, model_not_found); check model ID and endpoint")
	ErrModelUnavailable      = errors.New("configured model unavailable (HTTP 503, model_unavailable); no upstream endpoint available; check model availability or retry later")
	ErrContextWindowExceeded = errors.New("model context window exceeded (CONTEXT_WINDOW_EXCEEDED)")
	ErrAuthentication        = errors.New("model service authentication failed (HTTP 401); check API key and endpoint")
	ErrDNS                   = errors.New("model service DNS lookup failed")
	ErrConnection            = errors.New("model service connection failed")
	ErrTLS                   = errors.New("model service TLS verification failed")
	ErrUpstreamTimeout       = errors.New("model service request timed out")
)

// HTTPStatusError retains an upstream HTTP failure when no known provider
// identifier supplies a more specific diagnostic. It excludes response bodies.
type HTTPStatusError struct{ StatusCode int }

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("model request failed (HTTP %d)", e.StatusCode)
}

// ClosedError retains a shutdown/recovery failure after every owned process,
// reader and worker has stopped. It permits an authorized fresh-session reset,
// but never authorizes resuming or retrying the failed original Session.
type ClosedError struct{ Err error }

func (e *ClosedError) Error() string { return e.Err.Error() }
func (e *ClosedError) Unwrap() error { return e.Err }

func CleanupSettled(err error) bool {
	var closed *ClosedError
	return err == nil || (!errors.Is(err, ErrCleanupPending) && errors.As(err, &closed))
}

type Artifact = agent.Artifact

type Options struct {
	Routing          modelrouting.Plugin    `json:"-"`
	Execution        agent.ExecutionFactory `json:"-"`
	ExecutionBinding agent.ExecutionBinding `json:"-"`
	// InputBridge binds each framework tool invocation to an immutable Room turn.
	InputBridge      bool
	DisableSubagents bool
	CapabilityDigest string
	// ObserveActivity is an optional bounded signal; it must not query the Session.
	ObserveActivity func() `json:"-"`
	BinaryPath      string
	// BinaryArgs precede --profile acp, e.g. the absolute CLI JS path for Node.
	// Arguments are passed directly to exec, never through a shell.
	BinaryArgs   []string
	Artifact     Artifact
	Workspace    string
	StateDir     string
	Instructions string
	// ResumeFrozenInstructions explicitly restores the original generation's
	// materialized Instructions during Resume/CheckResumeConfig. The original
	// complete configuration digest must still match. Open always uses Instructions.
	// Callers changing an instruction-only execution contract must rotate instead.
	ResumeFrozenInstructions bool
	Model                    ModelConfig
	// Credential is an immutable per-process binding. Nil retains the legacy
	// environment path; an explicitly empty binding never falls back to it.
	Credential  *Credential `json:"-"`
	Environment []string    `json:"-"` // nil inherits the host; never part of persisted Session identity
	ToolEnv     map[string]string
	// ExecutionToken is ephemeral and never materialized or included in recovery identity.
	ExecutionToken string `json:"-"`
	// MCPServers are ephemeral ACP declarations. Headers never enter backend files.
	MCPServers []MCPHTTPServer `json:"-"`
	Permission PermissionHandler
	Limits     Limits
	// Tests can supply an observer for their own explicitly created PIDs when
	// the host sandbox prohibits process-table access. Never exported as a
	// production option: real sessions must pass the platform observer gate.
	inspect func() (map[int]processIdentity, error)
	probe   *probeOptions
}

type Credential struct {
	Ref   string `json:"-"`
	Value string `json:"-"`
}

func (o Options) credential() string {
	if o.Credential != nil {
		return o.Credential.Value
	}
	if o.Environment != nil {
		for _, entry := range o.Environment {
			if name, value, ok := strings.Cut(entry, "="); ok && name == o.Model.APIKeyEnv {
				return value
			}
		}
		return ""
	}
	return os.Getenv(o.Model.APIKeyEnv)
}

type ModelConfig agent.ModelConfig

// ModelCompat contains explicit wire dialect choices for this exact model.
// Nil preserves existing adapter defaults; false must survive serialization.
type ModelCompat = agent.ModelCompat

func (m ModelConfig) Clone() ModelConfig { return ModelConfig(agent.ModelConfig(m).Clone()) }

func (m ModelConfig) imageInput() bool { return slices.Contains(m.InputModalities, "image") }

// ModelConfigError identifies a local field constraint without including input
// values. Callers can present authored guidance instead of parsing error text.
type ModelConfigError struct {
	Field, Reason string
	Expected      string // Trusted routing constraint, never a submitted model value.
	message       string
}

func (e *ModelConfigError) Error() string { return e.message }
func modelConfigError(field, reason, message string) error {
	return &ModelConfigError{Field: field, Reason: reason, message: message}
}

func (m ModelConfig) checkConfig() error {
	if m.Compat.SupportsDeveloperRole != nil && m.Protocol != "openai-completions" {
		return modelConfigError("compat.supports_developer_role", "protocol", "model compat.supports_developer_role requires openai-completions")
	}
	seen := map[string]bool{}
	for _, modality := range m.InputModalities {
		if (modality != "text" && modality != "image") || seen[modality] {
			return modelConfigError("input_modalities", "invalid", "model input_modalities accepts unique text and image values only")
		}
		seen[modality] = true
	}
	if len(m.InputModalities) > 0 && !seen["text"] {
		return modelConfigError("input_modalities", "text_required", "model input_modalities must include text")
	}
	if seen["image"] && m.Protocol != "openai-completions" {
		return modelConfigError("input_modalities", "protocol", "model image input requires openai-completions")
	}
	switch m.ReasoningEffort {
	case "", "off", "low", "high", "max":
	case "minimal", "medium", "xhigh":
		if m.deepseek() {
			return modelConfigError("reasoning_effort", "deepseek", "DeepSeek model reasoning_effort must be off, low, high or max")
		}
	default:
		return modelConfigError("reasoning_effort", "invalid", "model reasoning_effort must be off, minimal, low, medium, high, xhigh or max")
	}
	if m.ContextWindow < 0 {
		return modelConfigError("context_window", "positive", "model context_window and max_tokens must be positive when set")
	}
	if m.MaxTokens < 0 {
		return modelConfigError("max_tokens", "positive", "model context_window and max_tokens must be positive when set")
	}
	if m.Protocol == "openai-completions" {
		contextWindow, maxTokens := m.tokenLimits()
		if maxTokens > contextWindow {
			return modelConfigError("max_tokens", "context_window", "model max_tokens must not exceed context_window")
		}
		if compactionHeadroom(contextWindow, maxTokens) <= 0 {
			return modelConfigError("max_tokens", "compaction", "model max_tokens must leave room for input and compaction")
		}
	} else if m.ContextWindow != 0 {
		return modelConfigError("context_window", "protocol", "model context_window requires openai-completions")
	}
	return nil
}

func (m ModelConfig) deepseek() bool {
	return m.Protocol == "deepseek-messages" || strings.HasPrefix(strings.ToLower(m.ModelID), "deepseek-")
}

// OpenAI-compatible model presets and omitted fields use the same limits.
const (
	DefaultContextWindow = 1_000_000
	DefaultMaxTokens     = 32_768
)

func (m ModelConfig) tokenLimits() (contextWindow, maxTokens int) {
	contextWindow, maxTokens = m.ContextWindow, m.MaxTokens
	if contextWindow == 0 {
		contextWindow = DefaultContextWindow
	}
	if maxTokens == 0 {
		maxTokens = DefaultMaxTokens
		// Keep previously valid small windows usable when the new output
		// allowance would leave no room for input and compaction.
		if compactionHeadroom(contextWindow, maxTokens) <= 0 {
			maxTokens = 4096
		}
	}
	return
}

// DSH reserves 64K on top of the completion limit by default. Scale down
// for smaller windows, leaving at least half the remaining budget for
// input so the pressure threshold stays above DSH's 16% retained tail.
func compactionHeadroom(window, output int) int {
	return min(65536, max(1, window/8), (window-output)/2)
}

// DefaultTurnTimeout bounds the entire prompt, including model and tool time.
const DefaultTurnTimeout = 15 * time.Minute

type Limits struct {
	HandshakeTimeout time.Duration
	TurnTimeout      time.Duration

	// CancelTimeout bounds prompt cancellation, protocol close, and natural
	// process-tree exit separately. CleanupTimeout bounds each Close wait.
	CancelTimeout  time.Duration
	CleanupTimeout time.Duration

	WriteTimeout      time.Duration
	PermissionTimeout time.Duration
	FrameBytes        int
	InputBytes        int
	ImageBytes        int // Total raw image bytes per prompt, separate from text.
	TextBytes         int
}

func (l *Limits) defaults() error {
	durations := []struct {
		value    *time.Duration
		fallback time.Duration
	}{
		{&l.HandshakeTimeout, 15 * time.Second}, {&l.TurnTimeout, DefaultTurnTimeout},
		{&l.CancelTimeout, 5 * time.Second}, {&l.CleanupTimeout, 10 * time.Second},
		{&l.WriteTimeout, 2 * time.Second}, {&l.PermissionTimeout, 30 * time.Second},
	}
	for _, d := range durations {
		if *d.value < 0 {
			return errors.New("negative DSH timeout")
		}
		if *d.value == 0 {
			*d.value = d.fallback
		}
	}
	for _, size := range []struct {
		value         *int
		fallback, max int
	}{
		{&l.FrameBytes, 8 << 20, 8 << 20}, {&l.InputBytes, 1 << 20, 1 << 20}, {&l.ImageBytes, 4 << 20, 4 << 20}, {&l.TextBytes, 1 << 20, 1 << 20},
	} {
		if *size.value < 0 || *size.value > size.max {
			return errors.New("invalid DSH size limit")
		}
		if *size.value == 0 {
			*size.value = size.fallback
		}
	}
	return nil
}

type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

type PermissionRequest struct {
	SessionID string `json:"sessionId"`
	ToolCall  struct {
		ToolCallID string `json:"toolCallId"`
	} `json:"toolCall"`
	Options []PermissionOption `json:"options"`
}

// PermissionHandler must return promptly when ctx ends. Only an optionId from
// this request can be selected. Nil, errors, invalid IDs and timeouts cancel.
// A handler that ignores cancellation retains cleanup ownership and the lock.
type PermissionHandler func(context.Context, PermissionRequest) (string, error)

type TurnResult = agent.TurnResult
type ActivityEvent = agent.ActivityEvent
type ToolUpdate = agent.ToolUpdate

// StopError preserves an ACP budget/refusal stop rather than reporting success.
type StopError struct{ Reason string }

func (e *StopError) Error() string { return "DSH stopped: " + e.Reason }

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func managedEnv(name, key string) bool {
	return privateAccessEnv(name) || name == key || strings.HasPrefix(name, "DSH_") || name == "DEEPSEEK_API_KEY" || name == "DEEPSEEK_BASE_URL"
}

// CheckConfig validates a team runtime without requiring installed artifacts or secrets.
func CheckConfig(opts Options) error {
	if err := checkMCP(opts.MCPServers); err != nil {
		return err
	}
	if err := opts.Model.checkConfig(); err != nil {
		return err
	}
	if !filepath.IsAbs(opts.BinaryPath) || strings.ContainsRune(opts.BinaryPath, 0) {
		return errors.New("absolute binary_path required")
	}
	if (opts.Artifact.Source == "") != (opts.Artifact.Version == "") {
		return errors.New("artifact source and version must be supplied together or omitted")
	}
	if opts.Model.Protocol != "deepseek-messages" && opts.Model.Protocol != "openai-completions" {
		return modelConfigError("protocol", "unsupported", "unsupported DSH model protocol")
	}
	if strings.TrimSpace(opts.Model.ModelID) == "" || len(opts.Model.ModelID) > 1024 {
		return modelConfigError("model_id", "invalid", "invalid model or api_key_env")
	}
	if !envName.MatchString(opts.Model.APIKeyEnv) || strings.HasPrefix(opts.Model.APIKeyEnv, "DSH_") {
		return errors.New("invalid model or api_key_env")
	}
	switch opts.Model.APIKeyEnv {
	case "PATH", "HOME", "PWD", "SHELL", "NODE_OPTIONS", "DEEPSEEK_BASE_URL":
		return errors.New("reserved credential environment name")
	}
	if opts.Model.BaseURL != "" {
		u, err := url.Parse(opts.Model.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return modelConfigError("base_url", "invalid", "invalid model base_url")
		}
	} else if opts.Model.Protocol == "openai-completions" {
		return modelConfigError("base_url", "required", "openai-completions requires base_url")
	}
	for _, arg := range opts.BinaryArgs {
		if strings.ContainsRune(arg, 0) || arg == "--profile" || strings.HasPrefix(arg, "--profile=") || arg == "--patch" || strings.HasPrefix(arg, "--patch=") {
			return errors.New("invalid binary_args")
		}
		if (strings.HasSuffix(arg, ".js") || strings.HasSuffix(arg, ".mjs")) && !filepath.IsAbs(arg) {
			return errors.New("DSH script arguments must be absolute")
		}
	}
	return nil
}

// CheckToolEnv rejects values that would override the backend's managed environment.
func CheckToolEnv(env map[string]string, credential string) error {
	for name, value := range env {
		if !envName.MatchString(name) || strings.ContainsRune(value, 0) || managedEnv(name, credential) {
			return fmt.Errorf("invalid or reserved tool_env name: %s", name)
		}
	}
	return nil
}

func validate(opts Options) (Options, error) {
	if err := opts.checkRouting(); err != nil {
		return opts, err
	}
	var routeErr error
	opts, routeErr = routeEndpoints(opts)
	if routeErr != nil {
		return opts, routeErr
	}
	if err := checkMCP(opts.MCPServers); err != nil {
		return opts, err
	}
	opts.MCPServers = cloneMCP(opts.MCPServers)
	if err := opts.Limits.defaults(); err != nil {
		return opts, err
	}
	for _, p := range []string{opts.BinaryPath, opts.Workspace, opts.StateDir} {
		if !filepath.IsAbs(p) || strings.ContainsRune(p, 0) {
			return opts, errors.New("DSH paths must be absolute")
		}
	}
	bin, err := filepath.EvalSymlinks(opts.BinaryPath)
	if err != nil {
		return opts, err
	}
	info, err := os.Stat(bin)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return opts, errors.New("invalid DSH executable")
	}
	opts.BinaryPath = bin
	workspace, err := filepath.EvalSymlinks(opts.Workspace)
	if err != nil {
		return opts, err
	}
	info, err = os.Stat(workspace)
	if err != nil || !info.IsDir() {
		return opts, errors.New("invalid DSH workspace")
	}
	opts.Workspace = workspace
	opts.StateDir = filepath.Clean(opts.StateDir)
	if (opts.Artifact.Source == "") != (opts.Artifact.Version == "") {
		return opts, errors.New("artifact source and version must be supplied together or omitted")
	}
	if len(opts.Instructions) > opts.Limits.InputBytes {
		return opts, errors.New("DSH instructions too large")
	}
	if opts.Model.Protocol == "" {
		opts.Model.Protocol = "deepseek-messages"
	}
	if err := opts.Model.checkConfig(); err != nil {
		return opts, err
	}
	if opts.Model.Protocol != "deepseek-messages" && opts.Model.Protocol != "openai-completions" {
		return opts, errors.New("unsupported DSH model protocol")
	}
	if strings.TrimSpace(opts.Model.ModelID) == "" || len(opts.Model.ModelID) > 1024 || !envName.MatchString(opts.Model.APIKeyEnv) || strings.HasPrefix(opts.Model.APIKeyEnv, "DSH_") {
		return opts, errors.New("invalid DSH model or credential binding")
	}
	switch opts.Model.APIKeyEnv {
	case "PATH", "HOME", "PWD", "SHELL", "NODE_OPTIONS", "DEEPSEEK_BASE_URL":
		return opts, errors.New("reserved DSH credential environment name")
	}
	if opts.credential() == "" || strings.ContainsRune(opts.credential(), 0) {
		if opts.Credential != nil {
			return opts, errors.New("managed model credential is empty or invalid; enter the API key again")
		}
		return opts, errors.New("DSH credential environment is empty")
	}
	if opts.Model.BaseURL != "" {
		u, err := url.Parse(opts.Model.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return opts, errors.New("invalid DSH base URL")
		}
	} else if opts.Model.Protocol == "openai-completions" {
		return opts, errors.New("openai-completions requires a base URL")
	}
	for name, value := range opts.ToolEnv {
		if !envName.MatchString(name) || strings.ContainsRune(value, 0) || managedEnv(name, opts.Model.APIKeyEnv) {
			return opts, fmt.Errorf("invalid or reserved DSH tool environment name: %s", name)
		}
	}
	for _, arg := range opts.BinaryArgs {
		if strings.ContainsRune(arg, 0) || arg == "--profile" || strings.HasPrefix(arg, "--profile=") || arg == "--patch" || strings.HasPrefix(arg, "--patch=") {
			return opts, errors.New("invalid DSH binary argument")
		}
	}
	// Retain our own copies; callers may reuse their configuration after Open.
	opts.BinaryArgs = append([]string(nil), opts.BinaryArgs...)
	opts.Model = opts.Model.Clone()
	opts.Environment = slices.Clone(opts.Environment)
	if opts.Credential != nil {
		value := *opts.Credential
		opts.Credential = &value
	}
	toolEnv := make(map[string]string, len(opts.ToolEnv))
	for k, v := range opts.ToolEnv {
		toolEnv[k] = v
	}
	opts.ToolEnv = toolEnv
	return opts, nil
}

func (m ModelConfig) webBaseURL() string {
	if m.Protocol != "openai-completions" || m.BaseURL == "" {
		return ""
	}
	return strings.TrimRight(m.BaseURL, "/") + "/tools"
}

func environment(opts Options) []string {
	env := map[string]string{}
	inherited := opts.Environment
	if inherited == nil {
		inherited = os.Environ()
	}
	for _, item := range inherited {
		name, value, _ := strings.Cut(item, "=")
		if opts.probe != nil && !probeAmbientEnv(name) {
			continue
		}
		if name == "DEEPSEEK_API_KEY" && opts.Model.WebTools.Search && opts.Model.webBaseURL() != "" && name != opts.Model.APIKeyEnv {
			continue
		}
		if !strings.HasPrefix(name, "DSH_") && name != "DEEPSEEK_BASE_URL" && !privateAccessEnv(name) {
			env[name] = value
		}
	}
	if opts.Credential != nil {
		env[opts.Model.APIKeyEnv] = opts.Credential.Value
	}
	if opts.probe != nil {
		env["HOME"] = filepath.Join(opts.StateDir, "home")
		env["TMPDIR"] = opts.Workspace
	}
	for name, value := range opts.ToolEnv {
		if name == "PATH" {
			if value != "" {
				value += string(os.PathListSeparator) + env[name]
			} else {
				value = env[name]
			}
		}
		env[name] = value
	}
	if opts.ExecutionToken != "" {
		env["TEAMX_EXECUTION_TOKEN"] = opts.ExecutionToken
		// DSH deliberately scrubs credential-shaped ambient names for shell children.
		// This explicit delegated transport survives that scrub; the CLI consumes it
		// as the same execution token. Never use this path for management credentials.
		env["TEAMX_EXECUTION_AUTH"] = opts.ExecutionToken
	}
	env["DSH_HOME"] = filepath.Join(opts.StateDir, "home")
	env["DSH_AGENTS_HOME"] = filepath.Join(opts.StateDir, "agents")
	env["DSH_PERMISSION_MODE"] = "workspace-write"
	env["DSH_TELEMETRY_DISABLED"] = "1"
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make([]string, 0, len(env))
	for _, name := range names {
		result = append(result, name+"="+env[name])
	}
	return result
}

func privateAccessEnv(name string) bool {
	switch name {
	case "TEAMX_ADMIN_TOKEN", "TEAMX_ADMIN_TOKEN_FILE", "TEAMX_EXECUTION_TOKEN", "TEAMX_EXECUTION_AUTH", "TEAMX_SESSION", "TEAMX_SESSION_COOKIE":
		return true
	}
	return false
}
