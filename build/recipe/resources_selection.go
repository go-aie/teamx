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

func contributionSource(raw []byte, selected []string) ([]byte, error) {
	t, err := template.New("platform contributions").Option("missingkey=error").Parse(string(raw))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = t.Execute(&out, struct{ Lark, GitLab, Scion bool }{slices.Contains(selected, "lark"), slices.Contains(selected, "gitlab"), slices.Contains(selected, "scion")})
	return out.Bytes(), err
}

// DefaultPlatformContributions generates the ordinary full source build. The
// same template generates a selected build; it contains no business Go edits.
func DefaultPlatformContributions(root string) ([]byte, error) {
	raw, err := resourceRead(root, contributionTemplate)
	if err != nil {
		return nil, err
	}
	return contributionSource(raw, platforms)
}

func selectedWeb(original map[string][]byte, selected []string) (map[string][]byte, error) {
	m, err := parseWebInventory(original[webManifest])
	if err != nil {
		return nil, err
	}
	if m.SchemaVersion != 2 {
		return nil, fmt.Errorf("selected resources require web inventory v2")
	}
	full, err := contributionSource(original[contributionTemplate], platforms)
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
	for provider := range m.Platforms {
		line := "@import url(\"./styles/" + provider + ".css\");\n"
		if strings.Count(css, line) != 1 {
			return nil, fmt.Errorf("unrecognized platform CSS import: %s", provider)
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
