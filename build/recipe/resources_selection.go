package recipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"text/template"
)

const selectedResourceGenerator = "teamx.resources/v2"
const contributionTemplate = "internal/web/platform-contributions.mjs.tmpl"
const contributionAsset = "internal/web/assets/platform-contributions.mjs"

type webInventory struct {
	SchemaVersion int                 `json:"schema_version"`
	Assets        []string            `json:"assets"`
	Platforms     map[string][]string `json:"platforms,omitempty"`
}

func parseWebInventory(raw []byte) (webInventory, error) {
	var m webInventory
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return m, err
	}
	if d.Decode(new(any)) != io.EOF || (m.SchemaVersion != 1 && m.SchemaVersion != 2) || len(m.Assets) == 0 {
		return m, fmt.Errorf("unsupported web resource inventory")
	}
	for i, name := range m.Assets {
		if !fs.ValidPath(name) || !strings.HasPrefix(name, "assets/") || strings.ContainsAny(name, "\\\"*?[]`\t\r\n ") || i > 0 && m.Assets[i-1] >= name {
			return m, fmt.Errorf("unsafe, duplicate or unsorted web resource: %q", name)
		}
	}
	if m.SchemaVersion == 1 && len(m.Platforms) > 0 || m.SchemaVersion == 2 && len(m.Platforms) != len(platforms) {
		return m, fmt.Errorf("invalid platform resource ownership")
	}
	owned := map[string]bool{}
	for provider, names := range m.Platforms {
		if !slices.Contains(platforms, provider) || len(names) == 0 {
			return m, fmt.Errorf("unknown or empty resource provider %s", provider)
		}
		for i, name := range names {
			if !slices.Contains(m.Assets, name) || owned[name] || i > 0 && names[i-1] >= name {
				return m, fmt.Errorf("invalid resource ownership: %s", name)
			}
			owned[name] = true
		}
	}
	return m, nil
}

// optionalWebAsset checks exact ownership against a supplied static set.
// Unowned/shared resources remain, including the legacy shared styles.
func optionalWebAsset(m webInventory, name string, selected []string) bool {
	for provider, names := range m.Platforms {
		if slices.Contains(names, name) {
			return !slices.Contains(selected, provider)
		}
	}
	return false
}
func hasOptionalPlatforms(selected []string) bool {
	for _, name := range selected {
		if !slices.Contains(defaultPlatforms, name) {
			return true
		}
	}
	return false
}

func contributionSource(raw []byte, selected []string) ([]byte, error) {
	t, err := template.New("platform contributions").Option("missingkey=error").Parse(string(raw))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	values := map[string]bool{}
	for _, provider := range selected {
		values[provider] = true
	}
	err = t.Execute(&out, struct{ Selected map[string]bool }{values})
	return out.Bytes(), err
}

// DefaultPlatformContributions generates the ordinary full source build. The
// same template generates a selected build; it contains no business Go edits.
func DefaultPlatformContributions(root string) ([]byte, error) {
	raw, err := resourceRead(root, contributionTemplate)
	if err != nil {
		return nil, err
	}
	return contributionSource(raw, developmentPlatforms)
}

func selectedWeb(original map[string][]byte, selected []string) (map[string][]byte, error) {
	m, err := parseWebInventory(original[webManifest])
	if err != nil {
		return nil, err
	}
	if m.SchemaVersion != 2 {
		return nil, fmt.Errorf("selected resources require web inventory v2")
	}
	full, err := contributionSource(original[contributionTemplate], developmentPlatforms)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(full, original[contributionAsset]) {
		return nil, fmt.Errorf("default platform contribution source drift; regenerate default resources")
	}
	omitted := map[string]bool{}
	for provider, names := range m.Platforms {
		if !slices.Contains(selected, provider) {
			for _, name := range names {
				omitted[name] = true
			}
		}
	}
	assets := []string{}
	result := map[string][]byte{}
	for _, name := range m.Assets {
		raw, ok := original["internal/web/"+name]
		if !ok {
			return nil, fmt.Errorf("missing resource %s", name)
		}
		if omitted[name] {
			continue
		}
		assets = append(assets, name)
		result["internal/web/"+name] = raw
	}
	result[contributionAsset], err = contributionSource(original[contributionTemplate], selected)
	if err != nil {
		return nil, err
	}
	// CSS keeps its original order and all shared declarations. Only exact
	// provider imports declared by ownership may be removed.
	css := string(result["internal/web/assets/style.css"])
	providers := make([]string, 0, len(m.Platforms))
	for provider := range m.Platforms {
		providers = append(providers, provider)
	}
	slices.Sort(providers)
	for _, provider := range providers {
		line := "@import url(\"./styles/" + provider + ".css\");\n"
		count := strings.Count(css, line)
		if slices.Contains(developmentPlatforms, provider) {
			if count != 1 {
				return nil, fmt.Errorf("unrecognized platform CSS import: %s", provider)
			}
		} else {
			// Optional styles are declared by exact ownership, not added to ordinary
			// default CSS. Generate their static import only for a selected artifact.
			if count != 0 {
				return nil, fmt.Errorf("optional platform CSS in default source: %s", provider)
			}
			if slices.Contains(selected, provider) {
				css += line
			}
		}
		if !slices.Contains(selected, provider) {
			css = strings.Replace(css, line, "", 1)
		}
	}
	result["internal/web/assets/style.css"] = []byte(css)
	// Keep the rule inventory upstream; only the embed declaration is selected.
	result[webEmbed], err = defaultWebEmbed(jsonFile(webInventory{SchemaVersion: 1, Assets: assets}))
	if err != nil {
		return nil, err
	}
	if err := checkWebReferences(result); err != nil {
		return nil, err
	}
	return result, nil
}

var webReferences = regexp.MustCompile(`(?m)(?:\bfrom\s*|\bimport\s*(?:\(\s*)?|@import\s+url\(|\burl\(\s*|(?:src|href)=)["']([^"']+)["']`)

func checkWebReferences(files map[string][]byte) error {
	for name, raw := range files {
		if !strings.HasPrefix(name, "internal/web/assets/") {
			continue
		}
		for _, match := range webReferences.FindAllSubmatch(raw, -1) {
			value := string(match[1])
			if !strings.HasPrefix(value, "./") && !strings.HasPrefix(value, "../") && !strings.HasPrefix(value, "/ui/") {
				continue
			}
			ref, err := url.Parse(value)
			if err != nil {
				return err
			}
			if !strings.HasPrefix(ref.Path, "./") && !strings.HasPrefix(ref.Path, "../") && !strings.HasPrefix(ref.Path, "/ui/") {
				continue
			}
			target := path.Clean(path.Join(path.Dir(name), ref.Path))
			if strings.HasPrefix(ref.Path, "/ui/") {
				target = "internal/web/assets/" + strings.TrimPrefix(ref.Path, "/ui/")
			}
			if _, ok := files[target]; !ok {
				return fmt.Errorf("%s references omitted resource %s", name, target)
			}
		}
	}
	return nil
}
