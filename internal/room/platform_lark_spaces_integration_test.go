//go:build integration || e2e

package room

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/platform/lark"
)

func TestLarkNewSpacesConnectWithoutBorrowingNativeProfiles(t *testing.T) {
	for _, shared := range []bool{false, true} {
		name := "personal"
		if shared {
			name = "multi-user"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("USER", humanCaller.ID)
			bin, native := roomSetupFixture(t, "ok")
			script, err := os.ReadFile(bin)
			if err != nil {
				t.Fatal(err)
			}
			// Reuse the setup/auth protocol fixture with CLI-owned per-context
			// configuration. The native profile remains a forbidden fallback.
			script = []byte(strings.Replace(string(script), "base = os.path.dirname(os.path.realpath(sys.argv[0]))", `base = os.environ.get('LARKSUITE_CLI_CONFIG_DIR', os.path.dirname(os.path.realpath(sys.argv[0])))
for name, body in [('mode','ok'), ('profiles.json','[]'), ('auth-release','yes')]:
    if not os.path.exists(base+'/'+name):
        with open(base+'/'+name,'w') as f: f.write(body)`, 1))
			if err := os.WriteFile(bin, script, 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TEAMX_LARK_BIN", bin)
			s, endpoint, _ := startSpaceServerFixture(t, t.TempDir(), func(r *SpaceRuntime) { r.config.hostTools.restricted = shared })
			a := createReadyPlatformSpace(t, s, endpoint, strings.Repeat("a", 32))
			b := createReadyPlatformSpace(t, s, endpoint, strings.Repeat("b", 32))
			for _, r := range []*SpaceRuntime{a, b} {
				var discovery lark.Discovery
				if code := scionSpaceHTTP(t, endpoint, r, "/v1/platforms/lark/discover", map[string]any{"brand": "feishu"}, &discovery); code != 200 || !discovery.ManagedStorage || len(discovery.Profiles) != 0 {
					t.Fatal("Space discovery was blocked or borrowed native profiles", code, discovery)
				}
			}
			svc := waitSpaceAssistant(t, a)
			snapshot, err := svc.store.LoadRoom()
			if err != nil {
				t.Fatal(err)
			}
			member := snapshot.Members[0]
			id, _ := newOpaqueID()
			source, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: svc.info.RoomIdentity, Caller: Caller{Author: Author{Kind: "human", ID: a.OwnerUserID}}, ClientMessageID: id, Text: "接入飞书"})
			if err != nil {
				t.Fatal(err)
			}
			req := platformConnectRequest{ServiceInfo: svc.info, Caller: agentCaller(member.AgentID, member.MembershipID), OperationID: id, SourceSeq: source.Seq, Input: &platformConnectInput{Provider: "lark", Name: "Space 飞书"}}
			var op platformConnectOperation
			if code := platformSpaceAgentHTTP(t, endpoint, a, svc.info, req.Caller, "/v1/platforms/connect/start", req, &op); code != 200 {
				t.Fatal("Agent connect blocked", code)
			}
			req.Input, req.SourceSeq = nil, 0
			deadline := time.Now().Add(10 * time.Second)
			for !connectTerminal(op.Status) && time.Now().Before(deadline) {
				if code := platformSpaceAgentHTTP(t, endpoint, a, svc.info, req.Caller, "/v1/platforms/connect/status", req, &op); code != 200 {
					t.Fatal("Agent status denied", code)
				}
				time.Sleep(10 * time.Millisecond)
			}
			done := op
			if done.Status != "completed" || done.Connection.Status != "connected" || done.Account.ID.Value != "ou_reader" {
				t.Fatal("Space connection failed", done.Status, done.ErrorCode, done.Connection)
			}
			if _, err := larkReaderForTest(b.manager, *done.Profile); err == nil {
				t.Fatal("foreign Space accepted profile reference")
			}
			var discovery lark.Discovery
			if code := scionSpaceHTTP(t, endpoint, b, "/v1/platforms/lark/discover", map[string]any{"brand": "feishu"}, &discovery); code != 200 || len(discovery.Profiles) != 0 {
				t.Fatal("A setup changed B", code)
			}
			unchanged, err := os.ReadFile(filepath.Join(native, "profiles.json"))
			if err != nil || !strings.Contains(string(unchanged), "cli_baseline") || strings.Contains(string(unchanged), "cli_selected") {
				t.Fatal("native profile was changed", err)
			}
		})
	}
}
