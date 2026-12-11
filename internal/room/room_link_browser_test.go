package room

import (
	"encoding/json"
	"os"
	"os/exec"
	"testing"
)

func TestRoomLinkBrowser(t *testing.T) {
	if os.Getenv("TEAMX_ROOM_LINK_BROWSER") != "1" {
		t.Skip("optional Chromium Room link acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	m := activationTestManager(t)
	m.factory = controlledActivationFactory(nil, nil)
	create := func(id, name string) roomSummary {
		r, err := m.createRoom(roomSelection{CreateID: id, TeamID: "software-development", Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	source, target := create("link-source", "链接来源"), create("link-target", "链接目标")
	svc := openRoomOK(t, m, source, "link-source-open")
	link := "#room/" + target.RoomID + "/" + target.RoomInstance
	_, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: source.RoomIdentity,
		Caller: humanCaller, ClientMessageID: "room-link-message", Text: "[打开 Room](" + link + ")"})
	if err != nil {
		t.Fatal(err)
	}
	server := browserTestServer(t, m)
	raw, _ := json.Marshal(map[string]any{"source": source, "target": target, "link": link})
	cmd := exec.CommandContext(t.Context(), "node", "testdata/room_link_browser.cjs", server.URL, string(raw))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Chromium: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}
