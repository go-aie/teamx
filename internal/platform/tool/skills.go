package tool

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
)

// Skills are optional, read-only workflow files. There is no workflow engine or
// provider execution behind this resource lookup.
//
//go:embed skills/*/SKILL.md skills/platforms/*.md skills/gitlab/managed-send.md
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

// ReadToolSkill offers one task resource for the built-in GitLab Skill. Topic
// selection does not extend the public tool declaration or execute a provider.
func ReadToolSkill(d Definition, topic string) ([]byte, error) {
	if topic == "" {
		return ReadSkill(d)
	}
	if d.Provider != "gitlab" || d.Skill != "skills/gitlab/SKILL.md" {
		return nil, fmt.Errorf("%w: this entry has no skill topic %q; omit --topic for its declared Skill", fs.ErrNotExist, topic)
	}
	if topic != "managed-send" {
		return nil, fmt.Errorf("%w: unknown GitLab skill topic %q; use managed-send, or omit --topic for the complete guide", fs.ErrNotExist, topic)
	}
	return skills.ReadFile("skills/gitlab/managed-send.md")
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
	case "selection":
		parts = append(parts, "selection.md")
	default:
		return nil, fmt.Errorf("%w: unknown platform skill topic %q; use notifications, tools or selection, or omit --topic for the complete guide", fs.ErrNotExist, topic)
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
