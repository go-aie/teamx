package config_test

import (
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/workspace"
	"github.com/go-aie/teamx/internal/workspace/scion/config"
)

func TestNormalizePreservesScionURLAndBranchRules(t *testing.T) {
	for _, tc := range []struct {
		input workspace.Source
		want  workspace.Source
	}{
		{workspace.Source{URL: "https://SCION.example/Org/repo/", Branch: "task/Feature_1"}, workspace.Source{URL: "https://scion.example/Org/repo", Branch: "task/Feature_1"}},
		{workspace.Source{URL: "https://scion.example/Org/repo.git", Branch: "main"}, workspace.Source{URL: "https://scion.example/Org/repo.git", Branch: "main"}},
		{workspace.Source{URL: "https://scion.example/Org/team/repo"}, workspace.Source{URL: "https://scion.example/Org/team/repo"}},
	} {
		if got, err := config.Normalize(tc.input); err != nil || got != tc.want {
			t.Fatal(tc.input, got, err)
		}
	}
	for _, source := range []workspace.Source{
		{URL: "http://scion.example/Org/repo"},
		{URL: "https:///Org/repo"},
		{URL: "https://user@scion.example/Org/repo"},
		{URL: "https://scion.example/Org/repo?token=private"},
		{URL: "https://scion.example/Org/repo?"},
		{URL: "https://scion.example/Org/repo#fragment"},
		{URL: "https://scion.example/Org%2Frepo"},
		{URL: "https://scion.example/Org/repo//"},
		{URL: "https://scion.example/Org/../repo"},
		{URL: "https://scion.example/Org/./repo"},
		{URL: "https://scion.example/Org/-repo"},
		{URL: "https://scion.example/Org/" + strings.Repeat("a", 2048)},
		{URL: "https://scion.example/Org/repo", Branch: "-option"},
		{URL: "https://scion.example/Org/repo", Branch: "task//branch"},
		{URL: "https://scion.example/Org/repo", Branch: "task/../branch"},
		{URL: "https://scion.example/Org/repo", Branch: "task/space branch"},
		{URL: "https://scion.example/Org/repo", Branch: strings.Repeat("a", 2049)},
	} {
		if got, err := config.Normalize(source); err == nil || got != source {
			t.Fatal("invalid configuration accepted or changed", source, got, err)
		}
	}
}
