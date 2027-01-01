//go:build integration || e2e

package room

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	gitlabextension "github.com/go-aie/teamx/builtin/platforms/gitlab"
	scionextension "github.com/go-aie/teamx/builtin/platforms/scion"
	"github.com/go-aie/teamx/extension"
	scionbuiltin "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gitlaboauth"
)

func TestSelectedGuidanceThroughMemberResourcesAndOfflineHelp(t *testing.T) {
	parallelFixtureTest(t)
	m, svc, member, _ := assistantConnectFixture(t)
	client, endpoint := toolPipeServer(t, m)
	env := cliToolEnv(endpoint, svc, member)
	selected, err := extension.Compose(gitlabextension.Extension(), scionextension.Extension())
	if err != nil {
		t.Fatal(err)
	}
	withoutLark, err := extensions.Catalog(selected)
	if err != nil {
		t.Fatal(err)
	}
	emptySelection, err := extension.Compose()
	if err != nil {
		t.Fatal(err)
	}
	empty, err := extensions.Catalog(emptySelection)
	if err != nil {
		t.Fatal(err)
	}
	full := m.platformCatalog
	for _, tc := range []struct {
		name      string
		providers []string
	}{{"full", []string{"gitlab", "gmail", "lark", "scion"}}, {"without-lark", []string{"gitlab", "scion"}}, {"empty", nil}} {
		switch tc.name {
		case "full":
			m.platformCatalog = full
		case "without-lark":
			m.platformCatalog = withoutLark
		case "empty":
			m.platformCatalog = empty
		}
		for _, topic := range []string{"", "notifications", "tools", "selection"} {
			var out, stderr bytes.Buffer
			args := []string{"skill"}
			if topic != "" {
				args = append(args, "--topic", topic)
			}
			if err := runPlatformConnectWithClient(t.Context(), args, &out, &stderr, env, client); err != nil {
				t.Fatal(tc.name, topic, err)
			}
			expected, err := m.platformCatalog.ReadPlatformSkill(topic, nil)
			if len(tc.providers) > 0 {
				expected = append([]byte(roomIndexEntry{}.platformSetupGuidance()), expected...)
			}
			if err != nil || !bytes.Equal(out.Bytes(), expected) {
				t.Fatal("member resource differs from selected catalog", tc.name, topic, err)
			}
			if topic == "" {
				for _, provider := range []string{"gitlab", "gmail", "lark", "scion"} {
					want := false
					for _, selected := range tc.providers {
						want = want || selected == provider
					}
					route := "platforms skill --provider " + provider + " --topic configuration"
					if strings.Contains(out.String(), route) != want {
						t.Fatal("provider route differs from composition", tc.name, provider)
					}
				}
			}
			if strings.Count(out.String(), "# TeamX platform settings") != 1 || !strings.Contains(out.String(), "latest human corrections and revocations") {
				t.Fatal("shared authority boundary missing or repeated")
			}
		}
		for _, path := range [][]string{{"platforms", "connect", "start", "--help"}, {"platforms", "selection", "start", "--help"}, {"tools", "skill", "--help"}} {
			text, ok := localCLIHelp(path, func(string) string { return "" }, m.platformCatalog)
			if !ok || strings.Contains(text, "--provider lark") || strings.Contains(text, "--provider gitlab") || strings.Contains(text, "GitLab managed-send") {
				t.Fatal("shared help recommended a fixed provider", path, text)
			}
		}
		var memberHelp bytes.Buffer
		if err := runPlatformMemberCLIWithCatalog(t.Context(), []string{"member", "notifications", "--help-all"}, &memberHelp, &memberHelp, func(string) string { t.Fatal("offline help read context"); return "" }, nil, m.platformCatalog); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(memberHelp.String(), "--group-chat-id") != (tc.name == "full") || strings.Contains(memberHelp.String(), "--scion-repository") != (tc.name != "empty") {
			t.Fatal("member help exposed unselected declarations", tc.name, memberHelp.String())
		}
		if tc.name != "full" {
			if err := runPlatformMemberCLIWithCatalog(t.Context(), []string{"member", "notifications", "--provider", "lark", "--help"}, &memberHelp, &memberHelp, func(string) string { t.Fatal("unselected help read context"); return "" }, nil, m.platformCatalog); err == nil {
				t.Fatal("uncompiled provider help accepted")
			}
		}
		for _, op := range []string{"resolve", "execute"} {
			var out, stderr bytes.Buffer
			if err := runCLIWithCatalog(t.Context(), []string{"actions", op, "--help"}, nil, &out, &stderr, func(string) string { return "" }, m.platformCatalog); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.String(), "Feishu") != (tc.name == "full") || strings.Contains(out.String(), "GitLab") != (tc.name != "empty") {
				t.Fatal("offline action help ignored composition", tc.name, op, out.String())
			}
		}
	}
	// A compiled provider disabled by deployment explains why, without supplying
	// connection or authorization steps. This projection does not inspect accounts.
	m.platformCatalog = full
	m.config.setApplicationSource("gitlab", gitlaboauth.Disabled{})
	var out, stderr bytes.Buffer
	if err := runPlatformConnectWithClient(t.Context(), []string{"skill"}, &out, &stderr, env, client); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "GitLab is unavailable in this deployment") || strings.Contains(out.String(), "connect start --provider gitlab") || strings.Contains(out.String(), "GitLab connection and first application") {
		t.Fatal("disabled provider suggested authorization", out.String())
	}
	// Resource reads neither configure an account nor create tool bindings.
	m.mu.Lock()
	bindings, err := m.readToolBindingsLocked(svc.info.RoomIdentity)
	m.mu.Unlock()
	if err != nil || len(bindings.Bindings) != 0 {
		t.Fatal("guidance read changed member settings", err)
	}
}

func TestRestrictedToolGuidanceUsesSameCatalogForSkillAndDiscovery(t *testing.T) {
	parallelFixtureTest(t)
	m, room, svc, account, members := cliToolFixture(t, "exit 99")
	bindCLITool(t, m, room.RoomIdentity, members[0], account, "gitlab", 0)
	m.config.hostTools = hostToolPolicy{restricted: true}
	req := toolsRequest{ServiceInfo: svc.info, Caller: agentCaller(members[0].AgentID, members[0].MembershipID), Tool: account.ToolEntryID}
	for _, topic := range []string{"", "managed-send"} {
		req.Topic = topic
		w := managerHTTP(m, "/v1/tools/skill", req)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "Repository commands, host overrides") || !strings.Contains(w.Body.String(), "actions read --id ORIGINAL_ID") || strings.Contains(w.Body.String(), "tools run "+account.ToolEntryID+" mr checkout") || strings.Contains(w.Body.String(), "{{ENTRY}}") || strings.Contains(w.Body.String(), "For development") {
			t.Fatal("incorrect restricted variant", w.Code, w.Body.String())
		}
	}
	req.Tool, req.Topic = "", ""
	w := managerHTTP(m, "/v1/tools/list", req)
	var rows []agentToolEntry
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 1 || !strings.Contains(rows[0].Workflow, "Repository operations are unavailable") || strings.Contains(rows[0].Workflow, "development/review/merge") || len(rows[0].SkillTopics) != 1 || rows[0].SkillTopics[0] != "managed-send" {
		t.Fatal("discovery ignored restricted variant", w.Code, w.Body.String())
	}
}

func TestPlatformCapabilitiesSharedByUIAgentListAndUsage(t *testing.T) {
	m, svc, member, _ := assistantConnectFixture(t)
	server := httptest.NewServer(m)
	t.Cleanup(server.Close)
	endpoint := server.URL
	env := cliToolEnv(endpoint, svc, member)
	selection, err := extension.Compose(gitlabextension.Extension(), scionextension.Extension())
	if err != nil {
		t.Fatal(err)
	}
	selected, err := extensions.Catalog(selection)
	if err != nil {
		t.Fatal(err)
	}
	emptySelection, err := extension.Compose()
	if err != nil {
		t.Fatal(err)
	}
	empty, err := extensions.Catalog(emptySelection)
	if err != nil {
		t.Fatal(err)
	}
	onlyScion, err := platforms.NewCatalog(scionbuiltin.Definition)
	if err != nil {
		t.Fatal(err)
	}
	full := m.platformCatalog
	for _, tc := range []struct {
		name     string
		catalog  *platforms.Catalog
		disabled bool
		count    int
	}{{"full", full, false, 4}, {"scion", onlyScion, false, 1}, {"without-lark", selected, false, 2}, {"disabled", selected, true, 2}, {"empty", empty, false, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			m.mu.Lock()
			m.platformCatalog = tc.catalog
			m.config.setApplicationSource("gitlab", nil)
			if tc.disabled {
				m.config.setApplicationSource("gitlab", gitlaboauth.Disabled{})
			}
			m.mu.Unlock()
			// Compare the public JSON projection: notification configuration
			// carries provider-owned values that decode into generic maps.
			data, err := json.Marshal(m.platformGuidanceSnapshot())
			if err != nil {
				t.Fatal(err)
			}
			var expected []platforms.GuidanceView
			if err := json.Unmarshal(data, &expected); err != nil {
				t.Fatal(err)
			}
			if len(expected) != tc.count {
				t.Fatal(expected)
			}
			w := httptest.NewRecorder()
			m.ServeHTTP(w, httptest.NewRequest("GET", "/v1/ui", nil))
			var ui struct {
				Providers []platforms.GuidanceView `json:"platform_guidance"`
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ui) != nil || !reflect.DeepEqual(ui.Providers, expected) {
				t.Fatal(w.Code, w.Body.String(), expected)
			}
			w = httptest.NewRecorder()
			m.ServeHTTP(w, httptest.NewRequest("GET", "/v1/platforms?service_epoch="+m.epoch+"&caller_id="+humanCaller.ID, nil))
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ui) != nil || !reflect.DeepEqual(ui.Providers, expected) {
				t.Fatal("platform observation diverged", w.Code, w.Body.String())
			}
			w = managerHTTP(m, "/v1/platforms/list", platformConnectRequest{ServiceInfo: svc.info, Caller: agentCaller(member.AgentID, member.MembershipID)})
			var list struct {
				Providers []platforms.GuidanceView `json:"providers"`
				Platforms []json.RawMessage        `json:"platforms"`
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || !reflect.DeepEqual(list.Providers, expected) || len(list.Platforms) != 0 {
				t.Fatal(w.Code, w.Body.String())
			}
			var out bytes.Buffer
			if err := runUsageSkillCLI(t.Context(), []string{"usage"}, &out, env); err != nil {
				t.Fatal(err)
			}
			for _, v := range list.Providers {
				want, status := platforms.AccountSetup("connect"), "new account: platforms connect start"
				if tc.disabled && v.Provider == "gitlab" {
					want, status = "", "unavailable"
				}
				if v.AccountSetup != want || !strings.Contains(out.String(), v.Summary+" ["+status) {
					t.Fatal("account setup mismatch", v, out.String())
				}
			}
			if tc.name != "full" && (strings.Contains(out.String(), "飞书") || strings.Contains(out.String(), "Gmail")) {
				t.Fatal("unselected platform leaked into usage", out.String())
			}
			if tc.disabled && (expected[0].Allowed || expected[0].Onboarding != nil || expected[0].Reason == "") {
				t.Fatal("disabled platform recommends onboarding", expected)
			}
		})
	}
}

func TestSelectedProviderConfigurationResources(t *testing.T) {
	m, svc, member, _ := assistantConnectFixture(t)
	client, endpoint := toolPipeServer(t, m)
	env := cliToolEnv(endpoint, svc, member)
	for _, provider := range []string{"scion", "lark", "gitlab"} {
		for _, topic := range []string{"configuration", "notifications", "tools", "selection", ""} {
			var out bytes.Buffer
			args := []string{"skill", "--provider", provider}
			if topic != "" {
				args = append(args, "--topic", topic)
			}
			if err := runPlatformConnectWithClient(t.Context(), args, &out, &out, env, client); err != nil {
				t.Fatal(err)
			}
			text := out.String()
			for _, other := range []string{"Scion", "Feishu", "GitLab"} {
				expected := map[string]string{"scion": "Scion", "lark": "Feishu", "gitlab": "GitLab"}[provider]
				if strings.Contains(text, other) != (other == expected) {
					t.Fatal("provider resource isolation", provider, topic, other)
				}
			}
			if strings.Count(text, "# TeamX platform settings") != 1 || !strings.Contains(text, "latest human corrections and revocations") {
				t.Fatal("shared boundary missing")
			}
			if topic == "configuration" {
				g, _ := m.platformCatalog.PlatformGuidance(provider)
				for _, e := range g.MemberExamples {
					if !strings.Contains(text, e.Command()) {
						t.Fatal("example differs from CLI help", provider, e.Command())
					}
				}
			}
		}
	}
	req := platformConnectRequest{ServiceInfo: svc.info, Caller: agentCaller(member.AgentID, member.MembershipID), Provider: "not-compiled", Topic: "configuration"}
	if w := managerHTTP(m, "/v1/platforms/skill", req); w.Code != 400 {
		t.Fatal("uncompiled provider", w.Code, w.Body.String())
	}
	m.config.setApplicationSource("gitlab", gitlaboauth.Disabled{})
	req.Provider = "gitlab"
	w := managerHTTP(m, "/v1/platforms/skill", req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "GitLab is unavailable in this deployment") || strings.Contains(w.Body.String(), "connect start --provider gitlab") || strings.Contains(w.Body.String(), "--todos-enabled") {
		t.Fatal("disabled deployment recommended configuration", w.Code, w.Body.String())
	}
	req.Caller = agentCaller("unrelated", member.MembershipID)
	if w := managerHTTP(m, "/v1/platforms/skill", req); w.Code == 200 {
		t.Fatal("resource crossed member identity")
	}
}
