package room

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

func TestCollaborationStartupGuidanceCLIReplayAndRecovery(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	message := "请确认下方 **协作设置**，再开始协作。"
	input := launchLinkInput(in)
	input["message"] = message
	m.mu.Lock()
	source, _ := m.runtimeServiceLocked(in.Source)
	m.mu.Unlock()
	before, _ := source.store.LoadRoom()
	first := launchLinkCLI(t, env, in.CreateID, input)
	if first.Status != "awaiting_confirmation" || !strings.Contains(first.NextAction, "without send") {
		t.Fatal("waiting receipt did not end the source turn", first)
	}
	readCard := func() collaborationStartup {
		t.Helper()
		m.mu.Lock()
		defer m.mu.Unlock()
		card, err := m.readCollaborationStartupLocked(in.CreateID)
		if err != nil || card.Message != message {
			t.Fatal("guidance missing from saved card", card, err)
		}
		return card
	}
	card := readCard()
	launchLinkCLI(t, env, in.CreateID, input)
	if again := readCard(); again.Version != card.Version {
		t.Fatal("replay replaced the original card")
	}
	input["message"] = message + "changed"
	raw, _ := json.Marshal(input)
	if err := runCollaborationCLI(t.Context(), []string{"launch", "--id", in.CreateID}, bytes.NewReader(raw), io.Discard, io.Discard, env); err == nil {
		t.Fatal("same-ID retry replaced guidance")
	}
	info := ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: env("TEAMX_SERVICE_EPOCH")}
	w := managerHTTP(m, "/v1/platforms/interactions/list", platformConnectInteractionRequest{ServiceInfo: info, Caller: humanCaller})
	var list struct {
		Collaborations []collaborationStartup `json:"collaborations"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Collaborations) != 1 || list.Collaborations[0].Message != message {
		t.Fatal("timeline projection lost guidance", w.Code, w.Body.String())
	}
	path := m.collaborationStartupPath(card.ID)
	original, _ := os.ReadFile(path)
	for _, action := range []string{"confirm", "cancel"} {
		q := collaborationStartupRequest{ServiceInfo: info, Caller: humanCaller, OperationID: card.ID, Version: card.Version, Message: "replacement"}
		if w := managerHTTP(m, "/v1/collaboration/startup-"+action, q); w.Code != 400 {
			t.Fatal("human action replaced original guidance", action, w.Code, w.Body.String())
		}
	}
	after, _ := source.store.LoadRoom()
	unchanged, _ := os.ReadFile(path)
	if before.LatestSeq != after.LatestSeq || !bytes.Equal(original, unchanged) {
		t.Fatal("card guidance posted another message or changed the saved intent")
	}
	q := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: humanCaller, OperationID: card.ID, Version: card.Version}
	if _, err := m.controlCollaborationStartup(t.Context(), q, "startup-cancel"); err != nil {
		t.Fatal(err)
	}
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	reopened := testManager(t, m.store.dir, nil)
	reopened.mu.Lock()
	restored, err := reopened.readCollaborationStartupLocked(card.ID)
	reopened.mu.Unlock()
	if err != nil || restored.Message != message || restored.Status != "cancelled" {
		t.Fatal("restart lost guidance or original status", restored, err)
	}
	// Saved cards without the optional field keep their original format and bytes.
	restored.Message = ""
	reopened.mu.Lock()
	err = reopened.saveCollaborationStartupLocked(restored)
	reopened.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	legacy, _ := os.ReadFile(path)
	if bytes.Contains(legacy, []byte(`"message"`)) {
		t.Fatal("empty legacy guidance was persisted")
	}
	reopened.mu.Lock()
	restored, err = reopened.readCollaborationStartupLocked(card.ID)
	reopened.mu.Unlock()
	latest, _ := os.ReadFile(path)
	if err != nil || restored.Message != "" || !bytes.Equal(legacy, latest) {
		t.Fatal("legacy card read rewrote history", err)
	}
}

func TestCollaborationStartupGuidanceValidation(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	for _, message := range []string{strings.Repeat("x", maxTextBytes+1), "   "} {
		input := launchLinkInput(in)
		input["message"] = message
		raw, _ := json.Marshal(input)
		if err := runCollaborationCLI(t.Context(), []string{"launch", "--id", in.CreateID}, bytes.NewReader(raw), io.Discard, io.Discard, env); err == nil {
			t.Fatal("invalid guidance accepted")
		}
		if _, err := os.Stat(m.collaborationStartupPath(in.CreateID)); !os.IsNotExist(err) {
			t.Fatal("invalid guidance created a card", err)
		}
	}
}
