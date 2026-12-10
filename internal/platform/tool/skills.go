package tool

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

// Skills are optional, read-only workflow files. There is no workflow engine or
// provider execution behind this resource lookup.
//
//go:embed skills/usage/SKILL.md skills/platforms/*.md
var skills embed.FS

func ReadSkill(d Definition) ([]byte, error) {
	if !fs.ValidPath(d.Skill) {
		return nil, fs.ErrNotExist
	}
	if d.Skill == "skills/platforms/SKILL.md" {
		return ReadPlatformSkill("")
	}
	return skills.ReadFile(d.Skill)
}

// ReadPlatformSkill returns a complete workflow in one read. Full and task views
// share the same embedded bodies; callers never need to load their common parts.
func ReadPlatformSkill(topic string) ([]byte, error) {
	parts := []string{"boundary.md"}
	switch topic {
	case "":
		parts = append(parts, "SKILL.md", "notifications.md", "tools.md", "member-recovery.md", "selection.md", "configuration.md")
	case "notifications", "tools":
		parts = append(parts, topic+".md", "member-recovery.md")
	case "configuration":
		parts = append(parts, "SKILL.md", "notifications.md", "tools.md", "member-recovery.md", "selection.md", "configuration.md")
	case "selection":
		parts = append(parts, "selection.md")
	default:
		return nil, fmt.Errorf("%w: unknown platform skill topic %q; use configuration, notifications, tools or selection, or omit --topic for the complete guide", fs.ErrNotExist, topic)
	}
	var result bytes.Buffer
	for _, part := range parts {
		data, err := skills.ReadFile("skills/platforms/" + part)
		if err != nil {
			return nil, err
		}
		result.Write(data)
		result.WriteByte('\n')
	}
	return result.Bytes(), nil
}

// RenderEntry substitutes only the declared exact-entry placeholder. It never
// interprets templates, native command fragments or server paths.
func RenderEntry(text, entry string) string { return strings.ReplaceAll(text, "{{ENTRY}}", entry) }
