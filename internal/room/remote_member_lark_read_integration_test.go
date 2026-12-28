//go:build integration || e2e

package room

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func TestRemoteMemberLarkRead(t *testing.T) {
	d := newRemoteInstanceLimit(t, "lark", "", 0, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		t.Cleanup(connectControlled(t, ts, p, key, scope, 1))
	})
	// An existing text-only DM on the same read-capable device cannot
	// acquire the new entry through an account switch.
	sel := directSelection("text-only")
	sel.MemberDevice = d.proxy.Status().Device
	sel.MemberChoice = reportedChoice(d.proxy.Status())
	old := createDirectConversation(t, d.m, sel)
	_, state := readManagedRoom(t, d.m, old)
	member := state.Members[0]
	setLarkClientsForTest(d.m, lark.NewClientFactory(0, 0, 0))
	h := (selectionSample{code: "FIRST", other: "OTHER", fault: "cross"}).fixture(t, d, nil)
	binding := tool.Binding{AgentID: member.AgentID, MembershipID: member.MembershipID, Tool: "lark", PlatformID: h.c.ID}
	d.m.mu.Lock()
	_, _, err := d.m.changeToolBindingLocked(t.Context(), toolBindingChange{
		RoomIdentity: old.RoomIdentity, ServiceEpoch: d.m.epoch, Caller: humanCaller,
		Binding: binding, PlatformVersion: h.c.Version, Enabled: true,
		ReadDevice: sel.MemberDevice, ExpectedBindingRevision: new(uint64),
	})
	d.m.mu.Unlock()
	if !errors.Is(err, ErrIdentity) {
		t.Fatal("text-only conversation accepted read binding", err)
	}
	entry := d.readBinding(t, true)
	call := func(name string, args ...string) link.Reply {
		input := map[string]any{}
		if name != "tools_list" {
			input["entry"] = entry
		}
		if name == "tools_run" {
			input["args"] = args
		}
		raw, _ := json.Marshal(input)
		reply := d.m.memberPlatformCall(t.Context(), toolsRequest{ServiceInfo: d.svc.info, Caller: agentCallerIdentity(d.id), memberRead: &memberReadGrant{}}, name, raw)
		if reply.Delivery != nil && reply.Delivery.Finish != nil {
			reply.Delivery.Finish()
		}
		return reply
	}
	list := call("tools_list")
	skill := call("tools_skill")
	if !strings.Contains(list.Output, entry) || !strings.Contains(list.Output, "tools_skill") || !strings.Contains(skill.Output, "--group") || !strings.Contains(skill.Output, entry) {
		t.Fatal("missing read entry or skill", list, skill)
	}
	for _, word := range []string{"actions execute", "actions resolve", "docs fetch", "托管动作", "文档", "lark-cli", h.dir} {
		if strings.Contains(list.Output+skill.Output, word) {
			t.Fatal("exposed other capabilities", word)
		}
	}
	args := []string{"messages", "--chat-id", "oc_release", "--start", "1970-01-01T08:01:40+08:00", "--end", "1970-01-01T08:01:41+08:00", "--limit", "1"}
	first := call("tools_run", args...)
	var page struct {
		Next     string
		Complete bool
		Account  struct{ ID struct{ Value string } }
	}
	if json.Unmarshal([]byte(first.Output), &page) != nil || page.Complete || page.Next == "" || !strings.Contains(first.Output, "om_0") || page.Account.ID.Value != "ou_reader" || strings.Contains(first.Output, "OTHER") {
		t.Fatal("first page", first)
	}
	more := []string{"messages", "--cursor", page.Next}
	if v := call("tools_run", more...); !strings.Contains(v.Output, "om_2") || !strings.Contains(v.Output, "FIRST") || !strings.Contains(v.Output, `"complete":true`) || strings.Contains(v.Output, "OTHER") {
		t.Fatal("last page", v)
	}
	// Keep a transport delivery open until revocation cancels it. The
	// binding change must join this delivery before returning.
	pending, finish, err := first.Delivery.Check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	context.AfterFunc(pending, finish)
	d.readBinding(t, false)
	if pending.Err() == nil {
		t.Fatal("revocation left an active delivery")
	}
	if v := call("tools_run", args...); v.Output != "" || v.Failure == "" {
		t.Fatal("read after revocation")
	}
	d.readBinding(t, true)
	if _, release, err := first.Delivery.Check(t.Context()); err == nil {
		release()
		t.Fatal("old result replayed after re-enabling")
	}
	if v := call("tools_run", more...); v.Output != "" || !strings.Contains(v.Failure, "cursor_expired_or_mismatch") {
		t.Fatal("old page accepted", v)
	}
	if d.m.platformCalls.Len() != 0 {
		t.Fatal("unsettled read")
	}
}
