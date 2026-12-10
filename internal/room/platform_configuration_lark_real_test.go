//go:build e2e

package room

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Use the local operator's existing native authorization through its normal
// owner. All TeamX connection, selection and notification writes are isolated;
// only identity and conversation metadata are read from Feishu.
func TestPlatformConfigurationLarkLocalReadOnly(t *testing.T) {
	source, out := os.Getenv("TEAMX_CONFIGURATION_LARK_SNAPSHOT"), os.Getenv("TEAMX_CONFIGURATION_LARK_OUTPUT")
	if source == "" {
		t.Skip("explicit local CLI account snapshot and fresh output required")
	}
	if !filepath.IsAbs(source) || !filepath.IsAbs(out) {
		t.Fatal("absolute snapshot and fresh output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	report := map[string]any{"status": "failed", "remote_business_writes": 0, "message_content_reads": 0, "authorization": "existing local native CLI", "production_subscription": false}
	defer func() {
		data, _ := json.MarshalIndent(report, "", "  ")
		_ = os.WriteFile(filepath.Join(out, "report.json"), data, 0600)
	}()
	var file registry.Snapshot
	if readSnapshot(source, &file, 2<<20) != nil {
		t.Fatal("local snapshot unavailable")
	}
	var selected registry.Record
	count := 0
	for _, record := range file.Platforms {
		if record.Provider == "lark" {
			selected = record
			count++
		}
	}
	if count != 1 || selected.CLIProfile == nil {
		t.Fatal("one exact existing local Feishu profile required")
	}
	m := testManager(t, filepath.Join(out, "data"), managerTestProfiles(t))
	id, _ := newOpaqueID()
	c := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: id, Name: "C4 local Feishu", Provider: "lark", URL: selected.URL, CLIProfile: selected.CLIProfile})
	verified, err := m.verifyPlatform(t.Context(), managedPlatformRequest{ID: c.ID, Version: c.Version})
	if err != nil || verified.Validation.Status != "valid" || !reflect.DeepEqual(verified.Validation.Account, selected.Validation.Account) {
		t.Fatal("local native identity did not match the selected account", err)
	}
	c = verified
	room := managerCreate(t, m, "c4-local-feishu")
	svc := eventLiveService(t, &eventHarness{m: m, room: room})
	snapshot, err := svc.store.LoadRoom()
	if err != nil || len(snapshot.Members) == 0 {
		t.Fatal("isolated member required", err)
	}
	member := snapshot.Members[0]
	query := platformMemberRequest{ServiceInfo: svc.info, Caller: agentCaller(member.AgentID, member.MembershipID), Input: &platformMemberInput{PlatformID: c.ID, PlatformVersion: c.Version}}
	w := managerHTTP(m, "/v1/platforms/chats", query)
	var page lark.ChatPage
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil {
		t.Fatal("local native conversation directory failed", w.Code)
	}
	var group lark.Chat
	for _, chat := range page.Chats {
		if chat.Mode == "group" || chat.Mode == "topic" {
			group = chat
			break
		}
	}
	if group.ID == "" {
		t.Fatal("no eligible group in bounded native directory page")
	}
	posted, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "c4-local-group", Text: "在本机隔离验收配置保存所选群，群与私聊通知保持关闭，不开启工具，不发送消息。"})
	if err != nil {
		t.Fatal(err)
	}
	pickID, _ := newOpaqueID()
	pick := platformSelectionRequest{ServiceInfo: svc.info, Caller: query.Caller, SourceSeq: posted.Seq, OperationID: pickID, Input: &platformSelectionInput{Provider: "lark", Kind: "groups", PlatformID: c.ID, PlatformVersion: c.Version}}
	started := selectionCall(t, m, "start", pick, false)
	q := selectionQuery(pick, true)
	q.Version, q.Draft = started.Version, &platformSelectionDraft{ChatIDs: []string{group.ID}}
	edited := selectionCall(t, m, "update", q, true)
	q.Version, q.Draft = edited.Version, nil
	result := selectionCall(t, m, "submit", q, true)
	args := append(larkSelectionCLIArgs(result, 0, "replace"), "--group-enabled", "false", "--private-enabled", "false")
	op, err := runLarkSelectionCLI(t, m, svc, result, args)
	if err != nil || op.Status != "completed" || op.Schema != 1 {
		t.Fatal("local native selection CLI failed", err)
	}
	cfg := rangeConfigForTest(op.Config)
	if cfg.Enabled || cfg.Groups.Enabled || cfg.Private.Enabled || len(cfg.Groups.ChatIDs) != 1 || cfg.Groups.ChatIDs[0] != group.ID {
		t.Fatal("isolated paused scope not preserved")
	}
	state := gitlabMemberGet(t, m, query)
	if state.ToolEnabled {
		t.Fatal("tool unexpectedly enabled")
	}
	report["status"], report["schema"], report["directory_count"], report["notification_version"], report["selected_count"] = "configuration_passed", op.Schema, len(page.Chats), strconv.FormatUint(state.NotificationVersion, 10), 1
}
