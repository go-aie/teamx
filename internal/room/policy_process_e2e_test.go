//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// Actual compiled serve process and management UI. No model turn is scheduled.
// A browser operator exercises the UI; this owner independently checks disk and
// HTTP after a graceful process restart. Existing runtime directories are unused.
func TestNaturalRulesBrowserProcessRecovery(t *testing.T) {
	browser := os.Getenv("TEAMX_N3_BROWSER") == "1"
	if !browser && os.Getenv("TEAMX_N3_PROCESS") != "1" {
		t.Skip("explicit N3 process/browser opt-in and fresh TEAMX_DSH_OUTPUT required")
	}
	output := imageRealOutput(t)
	report := map[string]any{"scenario": "N3-browser-process-recovery", "status": "failed", "remote_writes": 0, "model": "not invoked", "recorded_at": time.Now().UTC()}
	defer imageRealReport(t, output, report)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	d := &realRoomDriver{cliDriver: cliDriver{ctx: ctx, dir: filepath.Join(output, "data"), binary: filepath.Join(output, "teamx")}, output: output, report: report}
	report["apiKeyEnv"] = "TEAMX_N3_UNUSED_KEY"
	defer func() {
		if err := d.stopReal(); err != nil {
			t.Error(err)
		}
	}()
	if err := exec.CommandContext(ctx, "go", "build", "-o", d.binary, "../../cmd/teamx").Run(); err != nil {
		t.Fatal(err)
	}
	config, err := loadStartupConfig(os.Getenv("TEAMX_N3_CONFIG"), true)
	if err != nil || config.Runtime == nil {
		t.Fatal("runtime config required", err)
	}
	config.Runtime.Model.APIKeyEnv = "TEAMX_N3_UNUSED_KEY"
	config.Runtime.Model.BaseURL = "http://127.0.0.1:1/v1"
	d.secret = "local-browser-no-model"
	teams := filepath.Join(output, "teams")
	writeTestTeam(t, teams, teamDefinition{ID: "n3", Name: "N3 验收", Description: "Isolated browser acceptance", OpeningMessage: "仅作草稿，不发送。", Runtime: config.Runtime, Members: []teamMember{{ID: "assistant", Name: "Assistant", Instructions: "No tasks in this browser acceptance."}}})
	epoch, err := d.startManaged(1, teams)
	if err != nil {
		t.Fatal(err)
	}
	var room roomSummary
	if err := d.managementRequest("/v1/rooms/create", roomCreateRequest{ServiceEpoch: epoch, Caller: humanCaller, roomSelection: roomSelection{CreateID: "n3-browser", TeamID: "n3"}}, &room); err != nil {
		t.Fatal(err)
	}
	if err := d.selectManaged(epoch, room, "initial"); err != nil {
		t.Fatal(err)
	}
	members, err := d.members()
	if err != nil || len(members.Members) != 1 {
		t.Fatal("one member required", err)
	}
	member := members.Members[0]
	req := apiRequest{ServiceInfo: d.info, Caller: humanCaller, AgentID: member.AgentID, MembershipID: member.MembershipID}
	var paused any
	if err := d.managementRequest("/v1/member/pause", req, &paused); err != nil {
		t.Fatal(err)
	}
	var initial PolicyView
	if err := d.managementRequest("/v1/policy/read", req, &initial); err != nil {
		t.Fatal(err)
	}
	if initial.Version != 1 || initial.Revision != 0 || len(initial.Current) != 0 {
		t.Fatal("fresh empty version 1 view required")
	}
	report["clean_start"] = initial
	if browser {
		ready := map[string]any{"endpoint": d.endpoint, "member": member, "expires_at": time.Now().Add(15 * time.Minute)}
		if err := os.WriteFile(filepath.Join(output, "browser-ready.json"), mustContractJSON(ready), 0600); err != nil {
			t.Fatal(err)
		}
		t.Log("isolated browser ready:", d.endpoint)
		waitPolicyBrowserReview(t, ctx, filepath.Join(output, "browser-done.json"))
	} else {
		owner := PolicyChange{ID: "owner", Status: "active", Text: "AgenticHub 产品负责人是 huayi", SourceText: "记住：AgenticHub 产品负责人是 huayi"}
		contacts := PolicyChange{ID: "contacts", Status: "active", Text: "AgenticHub 创建智能体时报错优先建议找 hongwei 和 luojun。", SourceText: "记住这类报错优先找 hongwei 和 luojun"}
		changes := []PolicyChange{owner, contacts}
		contacts.Version = 1
		contacts.Text = "AgenticHub 创建智能体时报错，优先建议找 hongwei 和 luojun；联系前先询问。"
		contacts.SourceText = "修改报错处理约定"
		changes = append(changes, contacts)
		contacts.Version = 2
		contacts.Status = "revoked"
		contacts.SourceText = "撤销报错处理约定"
		changes = append(changes, contacts)
		for _, change := range changes {
			req.Policy = &change
			var result PolicyView
			if err := d.managementRequest("/v1/policy/update", req, &result); err != nil {
				t.Fatal(err)
			}
		}
		req.Policy = nil
	}
	var before PolicyView
	if err := d.managementRequest("/v1/policy/read", req, &before); err != nil {
		t.Fatal(err)
	}
	if before.Version != 1 || before.Revision != 4 || len(before.Current) != 2 || len(before.Effective) != 1 || len(before.History) != 4 {
		t.Fatal("expected two browser rules, one edit and one revocation", before)
	}
	owner, contacts := false, false
	for _, r := range before.Current {
		assertNaturalPolicyJSON(t, r)
		if r.Text == "AgenticHub 产品负责人是 huayi" && r.Status == "active" && r.Version == 1 {
			owner = true
		}
		if r.Text == "AgenticHub 创建智能体时报错，优先建议找 hongwei 和 luojun；联系前先询问。" && r.Status == "revoked" && r.Version == 3 {
			contacts = true
		}
	}
	if !owner || !contacts {
		t.Fatal("browser changes missing")
	}
	if err := d.stopReal(); err != nil {
		t.Fatal(err)
	}
	epoch2, err := d.startManaged(2, teams)
	if err != nil {
		t.Fatal(err)
	}
	if epoch2 == epoch {
		t.Fatal("service epoch did not change")
	}
	if err := d.selectManaged(epoch2, room, "restart"); err != nil {
		t.Fatal(err)
	}
	req.ServiceInfo = d.info
	var after PolicyView
	if err := d.managementRequest("/v1/policy/read", req, &after); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before.PolicySnapshot, after.PolicySnapshot) {
		t.Fatal("persisted rule history changed across process restart")
	}
	for _, r := range after.History {
		expectedUser := humanCaller.ID
		if browser {
			expectedUser = humanOperator()
		}
		if r.Source.User != expectedUser || r.Source.Text == "" {
			t.Fatal("browser source missing")
		}
	}

	recoveredMembers, err := d.members()
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := findMember(recoveredMembers, "assistant")
	if err != nil || recovered.MembershipID != member.MembershipID || recovered.Execution.Active || recovered.Execution.Agent.TurnNumber != 0 {
		t.Fatal("restart changed membership or scheduled a model turn", err)
	}
	report["model_turns"] = recovered.Execution.Agent.TurnNumber
	report["recovered_policy"] = after
	report["process_restart"] = "passed; new epoch; same Room/Membership and exact policy snapshot"
	if browser {
		report["browser"] = "passed; operator review plus independently verified writes"
	} else {
		report["browser"] = "not run; management HTTP process acceptance only"
	}
	if err := os.WriteFile(filepath.Join(output, "browser-restarted.json"), mustContractJSON(map[string]string{"endpoint": d.endpoint}), 0600); err != nil {
		t.Fatal(err)
	}
	if !browser {
		report["status"] = "passed"
		return
	}
	waitPolicyBrowserReview(t, ctx, filepath.Join(output, "browser-restart-done.json"))
	report["status"] = "passed"
}

func waitPolicyBrowserReview(t *testing.T, ctx context.Context, path string) {
	t.Helper()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("browser review timed out")
		case <-ticker.C:
			if _, err := os.Stat(path); err != nil {
				if os.IsNotExist(err) {
					continue
				}
				t.Fatal(err)
			}
			var result struct {
				Status string `json:"status"`
			}
			if err := jsonFile(path, &result); err != nil || result.Status != "passed" {
				t.Fatal("browser operator did not report a passed review", err)
			}
			return
		}
	}
}
