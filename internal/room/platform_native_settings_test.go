package room

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestNativeSettingsConnectReusesOperationAndHumanSource(t *testing.T) {
	m, svc, agent, approved := nativeFixture(t)
	input := *agent.Input
	input.OnlyPlatform = true
	req := platformConnectInteractionRequest{ServiceInfo: svc.info, Caller: humanCaller, OperationID: agent.OperationID, AgentID: agent.Caller.ID, MembershipID: agent.Caller.MembershipID, Input: &input}
	before, _ := svc.store.LoadRoom()
	start := func() platformConnectInteractionView {
		t.Helper()
		w := managerHTTP(m, "/v1/platforms/interactions/native-start", req)
		var v platformConnectInteractionView
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return v
	}
	first, again := start(), start()
	after, _ := svc.store.LoadRoom()
	if first.OperationID != again.OperationID || first.SourceSeq != again.SourceSeq || first.Provider != "gmail" || first.PlatformID == "" || first.Interaction.Kind != "gmail_authorization" || len(after.Messages) != len(before.Messages)+1 {
		t.Fatal(first, again, len(before.Messages), len(after.Messages))
	}
	m.mu.Lock()
	op, err := m.readPlatformConnectLocked(first.OperationID)
	m.mu.Unlock()
	if err != nil || op.Source.Author != humanCaller.Author || op.MemberIdentity.AgentID != req.AgentID || !op.Input.OnlyPlatform {
		t.Fatal(op, err)
	}
	if !strings.Contains(op.Source.Text, "不启用成员工具或通知") || len(op.Source.Mentions) != 1 || op.Source.Mentions[0].MembershipID != req.MembershipID {
		t.Fatal("settings intent or target missing from human source", op.Source)
	}
	view := nativeControl(t, m, agent, op, "native-application", json.RawMessage(nativeTestClient))
	op.Version = view.Version
	view = nativeControl(t, m, agent, op, "native-authorize", nil)
	if view.Interaction.URL == "" {
		t.Fatal("missing native authorization")
	}
	approved <- true
	done := nativeWait(t, m, op.ID)
	if done.Status != "completed" {
		t.Fatal(done)
	}
	view = nativeControl(t, m, agent, done, "native-stop", nil)
	if view.PlatformID != first.PlatformID {
		t.Fatal("settings and card do not share connection", view)
	}
}

func TestNativeSettingsRejectsInvalidTargetBeforePosting(t *testing.T) {
	for _, change := range []string{"member", "caller", "provider", "deployment"} {
		t.Run(change, func(t *testing.T) {
			m, svc, agent, _ := nativeFixture(t)
			input := *agent.Input
			req := platformConnectInteractionRequest{ServiceInfo: svc.info, Caller: humanCaller, OperationID: agent.OperationID, AgentID: agent.Caller.ID, MembershipID: agent.Caller.MembershipID, Input: &input}
			switch change {
			case "member":
				req.MembershipID = "replacement"
			case "caller":
				req.Caller = agent.Caller
			case "provider":
				input.Provider = "unselected"
			case "deployment":
				m.config.hostTools.restricted = true
			}
			before, _ := svc.store.LoadRoom()
			w := managerHTTP(m, "/v1/platforms/interactions/native-start", req)
			after, _ := svc.store.LoadRoom()
			if w.Code == http.StatusOK || len(after.Messages) != len(before.Messages) {
				t.Fatal(w.Code, w.Body.String(), len(before.Messages), len(after.Messages))
			}
		})
	}
}

func TestAssistantRoomNativeSetupKeepsNotificationsOffByDefault(t *testing.T) {
	m, group, svc, _, _ := groupFixture(t, nil)
	m.config.endpoint = "http://127.0.0.1:8088"
	_, snap := readManagedRoom(t, m, group)
	member := snap.Members[0]
	id, _ := newOpaqueID()
	req := platformConnectInteractionRequest{ServiceInfo: svc.info, Caller: humanCaller, OperationID: id, AgentID: member.AgentID, MembershipID: member.MembershipID, Input: &platformConnectInput{Provider: "gmail", Name: "Gmail"}}
	for range 2 {
		w := managerHTTP(m, "/v1/platforms/interactions/native-start", req)
		if w.Code != http.StatusOK {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	m.mu.Lock()
	op, err := m.readPlatformConnectLocked(id)
	m.mu.Unlock()
	if err != nil || op.Input.Notifications == nil || *op.Input.Notifications || !strings.Contains(op.Source.Text, "不开启通知") {
		t.Fatal("unexpected native setup scope", op.Input, op.Source.Text, err)
	}
	// A conversation retry uses the same source and cannot widen that request.
	retry := platformConnectRequest{ServiceInfo: svc.info, Caller: agentCaller(member.AgentID, member.MembershipID), OperationID: id, SourceSeq: op.Source.Seq, Input: req.Input}
	connectHTTP(t, m, "start", retry)
	retry.Input.Notifications = new(true)
	if w := managerHTTP(m, "/v1/platforms/connect/start", retry); w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
}
