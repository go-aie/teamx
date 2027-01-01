package room

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/go-aie/teamx/internal/app/deployment"
	"github.com/go-aie/teamx/internal/modelrouting"
	"github.com/pelletier/go-toml/v2"
)

// Startup settings stay outside Room snapshots. Only the resolved runtime is frozen.
type startupConfig struct {
	login            deployment.Selection
	routing          modelrouting.Plugin
	execution        agent.ExecutionFactory // selected at deployment assembly, never decoded from Space settings
	executionBinding agent.ExecutionBinding
	spaceID          string // Runtime-only Computer namespace; empty preserves legacy identity.
	singleRoomDir    string // Resolved explicit single-Room root; not a TOML option.
	installationID   string // Deployment identity; never part of user configuration.
	path             string
	source           []byte
	file             os.FileInfo
	Server           struct {
		WorkspaceRoots       *[]string           `toml:"workspace_roots"`
		TimeZone             *string             `toml:"time_zone"`
		PublicBaseURL        string              `toml:"public_base_url"`
		TrustedProxies       []string            `toml:"trusted_proxies"`
		Listen               *string             `toml:"listen"`
		RemoteEnabled        *bool               `toml:"remote_enabled"`
		AccessMode           string              `toml:"access_mode"`
		DataDir              *string             `toml:"data_dir"`
		TeamsDir             *string             `toml:"teams_dir"`
		MaxTurns             *uint64             `toml:"max_turns"` // Retired; decoded only to report the replacement.
		SessionMaxTurns      *uint64             `toml:"session_max_turns"`
		MergeWindow          *string             `toml:"merge_window"`
		DSHTurnTimeout       *string             `toml:"dsh_turn_timeout"`
		InboxExpireAfterDays *int                `toml:"inbox_expire_after_days"`
		InboxSkipExpired     *bool               `toml:"inbox_skip_expired"`
		ImageMaterials       imageMaterialConfig `toml:"image_materials"`
		InboxMode            string              `toml:"inbox_mode"` // Empty/http: MCP; cli: explicit compatibility fallback.
		LegacyAgentMCPFile   *string             `toml:"agent_mcp_file"`
	} `toml:"server"`
	Access           accessConfig      `toml:"access"`
	Runtime          *teamRuntime      `toml:"runtime"`
	Models           *modelCatalog     `toml:"models"`
	Env              map[string]string `toml:"env"`
	Computer         computerConfig    `toml:"computer"`
	Deployment       deploymentConfig  `toml:"-"`
	profile          bool
	profileExecution bool
}

// Only the wire format has two optional sections. Even empty tables count.
type startupDocument struct {
	startupConfig
	Legacy  *deploymentConfig   `toml:"deployment"`
	Profile *applicationProfile `toml:"profile"`
}

type deploymentConfig struct {
	deploymentPolicies
	Mode           string             `toml:"mode"`
	Authentication externalAuthConfig `toml:"authentication"`
	Execution      executionConfig    `toml:"execution"`
}

type executionConfig struct {
	Kind     string `toml:"kind"`
	Manifest string `toml:"manifest"`
}

type deploymentPolicies struct {
	ConversationSharing string `toml:"conversation_sharing"`
	GitLab              struct {
		Enabled bool `toml:"enabled"`
	} `toml:"gitlab"`
	Model     *deploymentModel        `toml:"model"`
	Network   *srt.NetworkConfig      `toml:"network"`
	Resources executionResourceLimits `toml:"resources"`
}

func (c startupConfig) externalOnly() bool {
	return c.Models != nil && c.Models.ExternalOnly
}

func (c startupConfig) hasBuiltinModel() bool {
	return c.Models != nil && len(c.Models.Entries) > 0 || c.Runtime != nil && c.Runtime.Model.ModelID != ""
}

var configEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func defaultStartupConfigPath() (string, error) {
	dir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ".teamx", "config.toml"), nil
}

func loadStartupConfig(name string, required bool) (startupConfig, error) {
	return readStartupConfig(name, required, true)
}

// Decode and project policy without looking up implementations or opening files.
func decodeStartupConfig(path string, data []byte) (startupConfig, error) {
	var doc startupDocument
	if err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&doc); err != nil {
		// Decoder errors can contain source values, including credentials.
		var decode *toml.DecodeError
		if errors.As(err, &decode) {
			line, column := decode.Position()
			return startupConfig{}, fmt.Errorf("invalid config %q at line %d, column %d; check TOML syntax and field types", path, line, column)
		}
		return startupConfig{}, fmt.Errorf("invalid config %q; check TOML syntax and fields against config.example.toml", path)
	}

	c := doc.startupConfig
	if doc.Profile != nil {
		if doc.Legacy != nil {
			return startupConfig{}, errors.New("profile and deployment cannot be combined, even when empty")
		}
		c.profile, c.profileExecution = true, doc.Profile.Execution != nil
		if err := doc.Profile.expand(&c.Deployment); err != nil {
			return startupConfig{}, err
		}
	} else if doc.Legacy != nil {
		c.Deployment = *doc.Legacy
	}
	return c, c.applicationError(c.validateDeploymentPolicies())
}

func (config startupConfig) validateDeploymentPolicies() error {
	if config.Deployment.GitLab.Enabled && config.Deployment.Mode != "multi-user" {
		return fmt.Errorf("deployment.gitlab requires multi-user mode")
	}

	if err := config.validateConversationSharing(); err != nil {
		return err
	}
	if err := config.validateDeploymentModel(); err != nil {
		return err
	}
	if err := config.validateDeploymentNetwork(); err != nil {
		return err
	}
	return config.Deployment.Resources.validate()
}

func readStartupConfig(name string, required, validateRuntime bool) (startupConfig, error) {
	var config startupConfig
	path, err := filepath.Abs(name)
	if err != nil {
		return config, err
	}
	f, err := os.Open(path)
	if err != nil && !(errors.Is(err, os.ErrNotExist) && !required) {
		return config, err
	}
	if err == nil {
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return startupConfig{}, fmt.Errorf("cannot stat regular config %q", path)
		}
		data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
		if err != nil || len(data) > 1<<20 {
			return config, fmt.Errorf("cannot read config %q (maximum 1 MiB)", path)
		}
		config, err = decodeStartupConfig(path, data)
		if err != nil {
			return startupConfig{}, err
		}
		config.file = info
		config.source = data
	}
	if config.Server.LegacyAgentMCPFile != nil {
		return startupConfig{}, fmt.Errorf("%w: server.agent_mcp_file was removed; settle existing Sessions, remove the field, then connect in Settings > Computer and explicitly enable each member; see docs/agent-mcp.zh.md", ErrRequest)
	}
	if config.Server.MaxTurns != nil {
		return startupConfig{}, fmt.Errorf("%w: server.max_turns was removed; use server.session_max_turns: cumulative hard stop is now per-session rotation", ErrRequest)
	}
	config.path = path
	config.Computer = defaultComputerConfig(config.Computer)
	if err := config.Computer.validate(); err != nil {
		return startupConfig{}, err
	}
	if err := validateWorkspaceRoots(config.Server.WorkspaceRoots); err != nil {
		return startupConfig{}, err
	}
	if config.Server.InboxMode != "" && config.Server.InboxMode != "http" && config.Server.InboxMode != "cli" {
		return startupConfig{}, fmt.Errorf("%w: server.inbox_mode must be http or cli", ErrRequest)
	}
	if config.Server.TimeZone == nil {
		value := defaultTimeZone
		config.Server.TimeZone = &value
	}
	if _, err := loadTimeZone(*config.Server.TimeZone); err != nil {
		return startupConfig{}, err
	}
	if _, err := config.Server.ImageMaterials.limits(); err != nil {
		return startupConfig{}, err
	}
	base := filepath.Dir(path)
	if config.Models != nil {
		if err := config.Models.validate(); err != nil {
			return startupConfig{}, err
		}
		if config.externalOnly() && (config.Deployment.Mode == "multi-user" || config.Deployment.Execution.Kind == "srt") {
			return startupConfig{}, errors.New("external-only setup requires personal native execution")
		}
		if config.Runtime != nil && config.Runtime.Model.ModelID != "" {
			return startupConfig{}, errors.New("models and legacy runtime.model cannot both be active; migration is required")
		}
	}
	if config.Server.DataDir == nil {
		value := "./data"
		config.Server.DataDir = &value
	}
	if config.Server.TeamsDir == nil {
		value := "./teams"
		config.Server.TeamsDir = &value
	}
	for _, dir := range []*string{config.Server.DataDir, config.Server.TeamsDir} {
		if dir != nil && *dir != "" {
			*dir = configPath(base, *dir)
		}
	}
	if config.Runtime != nil {
		r := config.Runtime
		if r.DSH.BinaryPath != "" {
			r.DSH.BinaryPath = configPath(base, r.DSH.BinaryPath)
		}
		for i, arg := range r.DSH.BinaryArgs {
			if strings.HasSuffix(arg, ".js") || strings.HasSuffix(arg, ".mjs") {
				r.DSH.BinaryArgs[i] = configPath(base, arg)
			}
		}
		check := *r
		if config.Models != nil {
			check.Model = (ModelParameters{Protocol: "openai-completions", BaseURL: "https://example.invalid/v1", ModelID: "launcher-check"}).materialize()
		}
		if validateRuntime && !config.externalOnly() {
			if err := validateTeamRuntime(check); err != nil {
				return startupConfig{}, fmt.Errorf("config runtime: %w", err)
			}
		}
	}
	for key, value := range config.Env {
		if !configEnvName.MatchString(key) || isRoomToolEnv(key) || key == "TEAMX_CLI" || strings.ContainsRune(value, 0) {
			return startupConfig{}, errors.New("invalid config env entry; use valid variable names and do not set TeamX member identity")
		}
		if (key == "TEAMX_GITLAB_BIN" || key == "TEAMX_GLAB_BIN") && value != "" {
			config.Env[key] = configPath(base, value)
		}
	}
	return config, nil
}

func configPath(base, name string) string {
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	return filepath.Join(base, name)
}

// Explicit exports, including empty values, retain precedence over config.
// The result belongs to one Space and is never installed in the host process.
func startupEnvironment(values map[string]string) []string {
	result := append([]string{}, os.Environ()...)
	for key, value := range values {
		if _, exists := os.LookupEnv(key); !exists {
			result = append(result, key+"="+value)
		}
	}
	return result
}

func environmentValue(environment []string, key string) string {
	if environment == nil {
		return os.Getenv(key)
	}
	for _, entry := range environment {
		if name, value, ok := strings.Cut(entry, "="); ok && name == key {
			return value
		}
	}
	return ""
}

func applyStartupSettings(flags *flag.FlagSet, explicit map[string]bool, startup startupConfig) error {
	settings := map[string]*string{"listen": startup.Server.Listen, "merge-window": startup.Server.MergeWindow, "dsh-turn-timeout": startup.Server.DSHTurnTimeout}
	if startup.Server.SessionMaxTurns != nil {
		value := strconv.FormatUint(*startup.Server.SessionMaxTurns, 10)
		settings["session-max-turns"] = &value
	}
	if startup.Server.InboxExpireAfterDays != nil {
		v := strconv.Itoa(*startup.Server.InboxExpireAfterDays)
		settings["inbox-expire-after-days"] = &v
	}
	if startup.Server.InboxSkipExpired != nil {
		v := strconv.FormatBool(*startup.Server.InboxSkipExpired)
		settings["inbox-skip-expired"] = &v
	}
	for name, value := range settings {
		if value != nil && !explicit[name] {
			if err := flags.Set(name, *value); err != nil {
				return fmt.Errorf("%w: invalid server.%s in config", ErrRequest, name)
			}
		}
	}
	return nil
}
