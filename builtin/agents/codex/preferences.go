package codex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const DefaultEffort = "low"

type Selection struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

func DefaultSelection() Selection { return Selection{Model, DefaultEffort} }

// Only OpenAI GPT identifiers are routable through this adapter. The local
// app-server checks the actual model and effort combination during preflight.
var modelName = regexp.MustCompile(`^gpt-[0-9][a-z0-9]*(?:[.-][a-z0-9]+)*$`)

func (s Selection) Valid() bool {
	switch s.Effort {
	case "low", "medium", "high", "xhigh", "max", "ultra":
		return len(s.Model) <= 96 && modelName.MatchString(s.Model)
	}
	return false
}

// Change only the two literals in the embedded permission profiles. The
// default encoding must remain byte-for-byte compatible with saved digests.
func (s Selection) config(base string) string {
	if s == (Selection{}) || s == DefaultSelection() {
		return base
	}
	return strings.NewReplacer(
		"model = "+strconv.Quote(Model), "model = "+strconv.Quote(s.Model),
		"model_reasoning_effort = "+strconv.Quote(DefaultEffort), "model_reasoning_effort = "+strconv.Quote(s.Effort),
	).Replace(base)
}

type Preferences struct {
	Selection
	ModelFromFile, EffortFromFile bool
	ModelOverride, EffortOverride bool
	path                          string
}

func ReadPreferences() (Preferences, error) {
	return InstancePreferences("", nil, nil)
}

func InstancePreferences(home string, model, effort *string) (Preferences, error) {
	if home == "" {
		home = hostHome()
	}
	p := Preferences{Selection: DefaultSelection(), path: filepath.Join(home, "config.toml")}
	if model != nil {
		p.Model, p.ModelOverride = *model, true
	}
	if effort != nil {
		p.Effort, p.EffortOverride = *effort, true
	}
	if !p.Valid() {
		return Preferences{}, errors.New("实例 model 或 model_reasoning_effort 无效")
	}
	if !filepath.IsAbs(p.path) {
		return p, errors.New("无法定位 Codex config.toml，请将 CODEX_HOME 设为绝对路径")
	}
	info, err := os.Stat(p.path)
	if errors.Is(err, os.ErrNotExist) {
		if _, e := os.Lstat(p.path); errors.Is(e, os.ErrNotExist) {
			return p, nil
		}
	}
	if err != nil || !info.Mode().IsRegular() {
		return p, fmt.Errorf("无法读取 %s，请检查文件和读取权限", p.path)
	}
	data, err := os.ReadFile(p.path)
	if err != nil {
		return p, fmt.Errorf("无法读取 %s，请检查读取权限", p.path)
	}
	var fields map[string]any
	if toml.Unmarshal(data, &fields) != nil {
		return p, fmt.Errorf("%s 解析失败，请修正 TOML 语法和重复字段", p.path)
	}
	for _, field := range []string{"model", "model_reasoning_effort"} {
		value, set := fields[field]
		if !set || field == "model" && model != nil || field == "model_reasoning_effort" && effort != nil {
			continue
		}
		v, _ := value.(string)
		if field == "model" {
			p.Model, p.ModelFromFile = v, true
		} else {
			p.Effort, p.EffortFromFile = v, true
		}
		if !p.Valid() {
			return Preferences{}, fmt.Errorf("%s 的 %s 无效，请填写受支持的非空字符串或删除该字段以使用默认值", p.path, field)
		}
	}
	// Never send an explicitly routed selection through the private ChatGPT login.
	if p.ModelFromFile || p.EffortFromFile || p.ModelOverride || p.EffortOverride {
		profile, _ := fields["profile"].(string)
		profiles, _ := fields["profiles"].(map[string]any)
		active, _ := profiles[profile].(map[string]any)
		if key := conflictingRoute(fields); key != "" {
			return Preferences{}, fmt.Errorf("%s 的 %s 与设备 Codex 不兼容，请使用独立 CODEX_HOME 和默认 OpenAI ChatGPT 路由", p.path, key)
		}
		if key := conflictingRoute(active); profile != "" && key != "" {
			return Preferences{}, fmt.Errorf("%s 所选 Profile 的 %s 与设备 Codex 不兼容，请使用默认 OpenAI ChatGPT 路由", p.path, key)
		}
	}
	return p, nil
}

// Inspect routing constraints without importing profile settings or credentials.
func conflictingRoute(fields map[string]any) string {
	for _, key := range []string{"model_provider", "openai_base_url", "chatgpt_base_url", "forced_login_method", "forced_chatgpt_workspace_id"} {
		v, ok := fields[key]
		if ok && !(key == "model_provider" && v == "openai" || key == "forced_login_method" && v == "chatgpt") {
			return key
		}
	}
	if providers, _ := fields["model_providers"].(map[string]any); providers["openai"] != nil {
		return "model_providers.openai"
	}
	return ""
}

func (p Preferences) Check(ctx context.Context, binary, auth string, full bool) (CheckedRuntime, error) {
	if !p.Valid() {
		return CheckedRuntime{}, errors.New("无效的 Codex model 或 model_reasoning_effort")
	}
	r, err := checkRuntime(ctx, binary, auth, full, p.Selection)
	if err != nil && p.Selection != DefaultSelection() && !errors.Is(err, ErrLogin) && !errors.Is(err, ErrNetwork) && !errors.Is(err, ErrRuntime) {
		return r, fmt.Errorf("%s 的 model 和 model_reasoning_effort 未通过预检，请核对当前 Codex 和账号支持的组合。%w", p.path, err)
	}
	return r, err
}

// A missing modality declaration must not imply image support.
func (s Selection) checkAvailable(server *server) (images bool, err error) {
	var page struct {
		Data []struct {
			Model                     string
			InputModalities           []string
			SupportedReasoningEfforts []struct {
				Effort string `json:"reasoningEffort"`
			}
		}
		NextCursor string
	}
	params := object{"limit": 100}
	for {
		if err := server.call("model/list", params, &page); err != nil {
			return false, err
		}
		for _, m := range page.Data {
			if m.Model != s.Model {
				continue
			}
			for _, level := range m.SupportedReasoningEfforts {
				if level.Effort == s.Effort {
					return slices.Contains(m.InputModalities, "image"), nil
				}
			}
			return false, errors.New("Codex 未列出此模型的 model_reasoning_effort，请选择该模型支持的强度")
		}
		if page.NextCursor == "" || params["cursor"] == page.NextCursor {
			return false, errors.New("Codex 未列出此 model，请选择当前账号可用的模型")
		}
		params["cursor"] = page.NextCursor
		page.Data = nil
		page.NextCursor = ""
	}
}
