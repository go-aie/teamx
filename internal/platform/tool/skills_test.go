package tool

import (
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"
)

func TestPlatformSkillScenarioCoverage(t *testing.T) {
	complete, err := ReadPlatformSkill("")
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := ReadSkill(Definition{Skill: "skills/platforms/SKILL.md"})
	if err != nil || !bytes.Equal(legacy, complete) {
		t.Fatal("the existing resource entry lost complete guidance", err)
	}
	for _, topic := range []string{"notifications", "tools", "selection"} {
		t.Run(topic, func(t *testing.T) {
			data, err := ReadPlatformSkill(topic)
			if err != nil {
				t.Fatal(err)
			}
			if len(data) >= len(complete) {
				t.Fatal("a task returned the complete guide")
			}
			// Both views must carry the same entire workflow, not divergent copies
			// or a task index that sends the Agent to read another resource first.
			body, err := skills.ReadFile("skills/platforms/" + topic + ".md")
			if err != nil || !bytes.Contains(data, body) || !bytes.Contains(complete, body) {
				t.Fatal("task and complete views no longer share the complete workflow", err)
			}
			for _, view := range [][]byte{data, complete} {
				if bytes.Count(view, []byte("# TeamX platform settings")) != 1 {
					t.Fatal("identity and authority boundary missing or repeated")
				}
				if topic != "selection" && bytes.Count(view, []byte("## Member configuration recovery")) != 1 {
					t.Fatal("member recovery missing or repeated")
				}
			}
		})
	}
	for _, section := range []string{
		"## Notification total switch", "## Member tools", "## Selection cards and results",
		"## Scion connections, tools and Issue notifications", "## Feishu connection and repair",
		"## Feishu notification changes", "## GitLab connection and first application",
		"## GitLab personal to-dos, project activity and filters", "## Lasting reminders",
	} {
		if strings.Count(string(complete), section) != 1 {
			t.Fatal("complete guide lost or repeated a scenario", section)
		}
	}
	for _, topic := range []string{"unknown", "Tools", "../tools", "tools/../selection"} {
		if _, err := ReadPlatformSkill(topic); !errors.Is(err, fs.ErrNotExist) {
			t.Fatal("unsupported resource path accepted", topic, err)
		}
	}
}
