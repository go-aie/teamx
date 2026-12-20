//go:build integration || e2e

package room

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func TestManagedScionLocalRejectionAndHelpThroughAuthenticatedCLI(t *testing.T) {
	m, in, dir := collaborationMembersFixture(t)
	room := createCollaborationRoom(t, m, in)
	m.mu.Lock()
	entry, err := m.workspaceRoom(room.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	c, err := m.readWorkspaceRoomConfig(entry)
	file, loadErr := m.readPlatforms()
	m.mu.Unlock()
	if err != nil || loadErr != nil {
		t.Fatal(err, loadErr)
	}
	var account managedPlatform
	for _, v := range file.Platforms {
		if v.ID == in.PlatformID {
			m.mu.Lock()
			account, err = m.publicPlatformLocked(v.Platform)
			m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if account.ID == "" {
		t.Fatal("missing original account")
	}
	// Upgrade only this isolated fixture's frozen policy; no Runner starts and
	// the selected production process adapter still owns all argv admission.
	p := roomCodePolicy(in)
	access := p.Bindings.Task.Access
	repository := codeapi.RepositoryRef{Provider: "scion", Instance: in.Root.Instance, RepositoryID: in.Root.Scope}
	p.Bindings = codeapi.Bindings{Task: codeapi.TaskBinding{Provider: "scion", Instance: in.Root.Instance, Scope: in.Root.Scope, Access: access}, Repository: codeapi.RepositoryBinding{Repository: repository, Kind: "scion", Access: access}, Review: codeapi.ReviewBinding{Provider: "scion", Instance: in.Root.Instance, Scope: in.Root.Scope, Repository: repository, Access: access}}
	p.Target.Repository, p.Epic.Repository = repository, repository
	c.Version = leadFinishConfigVersion
	c.Collaboration.Request.DeliveryMode = "code"
	c.Collaboration.Request.CodePolicy = p
	c.Collaboration.Definition.CodePolicy = p
	c.Collaboration.Definition.Version = collaboration.LeadFinishDefinitionVersion
	c.Collaboration.Definition.PlatformID = ""
	c.Collaboration.Definition.PlatformVersion = 0
	if err := validateCollaborationConfig(entry, c); err != nil {
		t.Fatal(err)
	}
	if err := m.store.save(filepath.Join(m.roomDir(room.RoomID), "room-config.json"), c, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	// Subsequent native queries use the existing safe subprocess fixture.
	if err := os.WriteFile(filepath.Join(dir, "scn"), []byte(scionToolFixture), 0700); err != nil {
		t.Fatal(err)
	}
	svc := eventLiveService(t, &eventHarness{m: m, room: room})
	members := []MemberState{{AgentID: c.Members[0].AgentID, MembershipID: c.Members[0].MembershipID}}
	bindCLITool(t, m, room.RoomIdentity, members[0], account, "scion", 0)
	client, endpoint := toolPipeServer(t, m)
	env := cliToolEnv(endpoint, svc, members[0])
	var out, stderr bytes.Buffer
	run := func(args ...string) error {
		out.Reset()
		stderr.Reset()
		return runToolsWithClient(t.Context(), args, strings.NewReader(""), &out, &stderr, env, client)
	}
	before, _ := os.ReadFile(filepath.Join(dir, "executed"))
	if err := run("run", account.ToolEntryID, "update", "-m", "PRIVATE", "file"); err == nil || !strings.Contains(err.Error(), "outcome=not_applied") || !strings.Contains(err.Error(), "commit -m TEXT --author") || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatal("missing safe local commit correction", err)
	}
	for _, args := range [][]string{{"review", "ls", "--repo=PRIVATE"}, {"review", "create"}, {"review", "land", "23"}, {"token", "create"}, {"token", "revoke", "PRIVATE"}, {"issue", "claim", "23"}, {"op-status", "PRIVATE"}, {"repo", "info"}, {"review", "create", "--help", "--head=PRIVATE"}} {
		err := run(append([]string{"run", account.ToolEntryID}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "outcome=not_applied") || strings.Contains(err.Error(), "Outcome may be uncertain") || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatal(args, err, out.String(), stderr.String())
		}
	}
	for _, args := range [][]string{{"review", "create", "--help"}, {"help", "review", "create"}} {
		if err := run(append([]string{"run", account.ToolEntryID}, args...)...); err != nil || !strings.Contains(out.String(), "collaboration submit_delivery --help") || !strings.Contains(out.String(), account.ToolEntryID+" pr list") {
			t.Fatal(err, out.String(), stderr.String())
		}
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "executed")); !bytes.Equal(before, after) {
		t.Fatal("rejection/help executed native business process")
	}
	if err := run("skill", account.ToolEntryID, "--topic", "managed-code"); err != nil || !strings.Contains(out.String(), account.ToolEntryID+" pr list") {
		t.Fatal(err, out.String())
	}
	managed := out.String()
	if !strings.Contains(managed, account.ToolEntryID+" commit -m TEXT --author 'Name <email>' -- PATH...") {
		t.Fatal("missing bound local commit example")
	}
	if err := run("skill", account.ToolEntryID); err != nil || out.String() != managed || strings.Contains(managed, "review ls") {
		t.Fatal(err, out.String())
	}
	if err := run("run", account.ToolEntryID, "pr", "--help"); err != nil || !strings.Contains(out.String(), "pr diff NUMBER") {
		t.Fatal(err, out.String())
	}
	// The exit frame is flushed just before the HTTP handler releases its Call.
	deadline := time.Now().Add(2 * time.Second)
	for {
		m.mu.Lock()
		pending := m.platformCalls.Len()
		m.mu.Unlock()
		if pending == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("unsettled Call")
		}
		time.Sleep(time.Millisecond)
	}
	// An actual read is admitted with the original selected account, preserving
	// its native exit/result. A read failure is not rewritten to not_applied.
	err = run("run", account.ToolEntryID, "pr", "list")
	if err == nil || !strings.Contains(out.String(), "native-result") || strings.Contains(err.Error(), "not_applied") {
		t.Fatal("read correction failed", err, out.String(), stderr.String())
	}
}
