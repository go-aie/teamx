//go:build integration || e2e

package room

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	larktypes "github.com/go-aie/teamx/internal/platform/lark/types"
	"github.com/go-aie/teamx/internal/platform/registry"
)

type selectedChatQuery struct {
	query func(context.Context, registry.Account, larktypes.ChatQuery) (larktypes.ChatPage, error)
}

func (r selectedChatQuery) QueryChats(ctx context.Context, a registry.Account, q larktypes.ChatQuery) (larktypes.ChatPage, error) {
	return r.query(ctx, a, q)
}

func assertLarkBoundaryCall(t *testing.T, m *roomManager) {
	t.Helper()
	if !m.mu.TryLock() {
		t.Fatal("selected read holds manager lock")
	}
	defer m.mu.Unlock()
	if m.platformCalls.Len() != 1 {
		t.Fatal("selected read lost core Call")
	}
}

func TestSelectedLarkChatQueryUsesFixedAudienceAndRejectsLateResult(t *testing.T) {
	h := newLarkHarness(t)
	selected := h.m.connectionProviders["lark"]
	queries := 0
	selected.Runtime.Native = selectedChatQuery{query: func(ctx context.Context, a registry.Account, q larktypes.ChatQuery) (larktypes.ChatPage, error) {
		assertLarkBoundaryCall(t, h.m)
		queries++
		if a.PlatformID != h.c.ID || a.Identity != h.c.Validation.Account || a.CLIProfile == nil || *a.CLIProfile != *h.c.CLIProfile {
			t.Fatal("query switched admitted account", a)
		}
		want := "human"
		if queries == 2 {
			want = "member"
		}
		if q.Audience != want {
			t.Fatal("wrong query audience", q)
		}
		if queries == 3 {
			// Simulate a separately completed observation while the query is in flight.
			h.m.mu.Lock()
			ticket, err := h.m.platforms.BeginVerification(h.c.ID, h.c.Version)
			if err == nil {
				_, err = h.m.platforms.CompleteVerification(ticket, h.c.Validation)
			}
			h.m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
		}

		return larktypes.ChatPage{Chats: []larktypes.Chat{{ID: "oc_result", Mode: "group", Name: "must-discard-after-revision"}}}, nil
	}}
	if d, ok := h.m.platformCatalog.Directory("lark"); ok {
		selected.Directory = d.Bind(selected.Runtime)
	}
	h.m.connectionProviders["lark"] = selected
	req := larkChatsRequest{ServiceEpoch: h.m.epoch, RoomIdentity: h.room.RoomIdentity, Caller: humanCaller, PlatformID: h.c.ID, PlatformVersion: h.c.Version, Type: "all"}
	if page, err := h.m.listLarkChats(t.Context(), req); err != nil || len(page.Chats) != 1 {
		t.Fatal(page, err)
	}
	member := toolsRequest{ServiceInfo: h.svc.info, Caller: agentCaller(h.members[0].AgentID, h.members[0].MembershipID), Tool: "lark"}
	memberReq := req
	memberReq.ServiceEpoch = member.ServiceEpoch
	memberReq.member, memberReq.Caller, memberReq.Type = &member, member.Caller, "p2p"
	if _, err := h.m.listLarkChats(t.Context(), memberReq); err != nil {
		t.Fatal(err)
	}
	if page, err := h.m.listLarkChats(t.Context(), req); !errors.Is(err, ErrConflict) || len(page.Chats) != 0 {
		t.Fatal("late result survived", page, err)
	}
	if queries != 3 || h.m.platformCalls.Len() != 0 {
		t.Fatal("query bypassed or Call leaked", queries)
	}
	selected.Runtime.Native = struct{}{}
	if d, ok := h.m.platformCatalog.Directory("lark"); ok {
		selected.Directory = d.Bind(selected.Runtime)
	}
	h.m.connectionProviders["lark"] = selected
	current := platformTestList(t, h.m)
	for _, c := range current {
		if c.ID == req.PlatformID {
			req.PlatformVersion = c.Version
		}
	}
	if _, err := h.m.listLarkChats(t.Context(), req); !errors.Is(err, ErrConflict) {
		t.Fatal("missing query capability did not reject", err)
	}
}

func TestSelectedLarkLegacyMessagesAndMissingCapability(t *testing.T) {
	h := newLarkHarness(t)
	bindCLITool(t, h.m, h.room.RoomIdentity, h.members[0], h.c, "lark", 0)
	selected := h.m.connectionProviders["lark"]
	calls := 0
	selected.Runtime.Native = struct{}{} // Legacy native-interface fallback is unavailable.
	selected.Runtime.Reads.Messages = func(_ context.Context, p platform.CLIProfile, a platform.AccountIdentity, q platformtools.MessageReadRequest) (json.RawMessage, error) {
		assertLarkBoundaryCall(t, h.m)
		calls++
		if p != *h.c.CLIProfile || a != h.c.Validation.Account || !q.Valid() {
			t.Fatal("message read switched scope")
		}
		if calls == 1 && (q.MessageID != "om_selected" || q.Messages != nil) {
			t.Fatal(q)
		}
		if calls == 2 {
			var native larktypes.MessagesRequest
			if q.MessageID != "" || q.Messages == nil || json.Unmarshal(*q.Messages, &native) != nil || native.ChatID != "oc_selected" || !native.Valid() {
				t.Fatal(q)
			}
		}
		return json.RawMessage(`{"selected":true}`), nil
	}
	if d, ok := h.m.platformCatalog.Directory("lark"); ok {
		selected.Directory = d.Bind(selected.Runtime)
	}
	h.m.connectionProviders["lark"] = selected
	req := larkReadRequest{ServiceInfo: h.svc.info, Tool: h.c.ToolEntryID, Caller: agentCaller(h.members[0].AgentID, h.members[0].MembershipID), MessageID: "om_selected"}
	if _, err := h.m.readLark(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	req.MessageID, req.Messages = "", &larktypes.MessagesRequest{ChatID: "oc_selected", Start: 1, End: 2, PageSize: 1}
	if _, err := h.m.readLark(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	selected.Runtime.Reads.Messages = nil
	if d, ok := h.m.platformCatalog.Directory("lark"); ok {
		selected.Directory = d.Bind(selected.Runtime)
	}
	h.m.connectionProviders["lark"] = selected
	// Missing reader is the existing request/capability error; no read is admitted.
	if _, err := h.m.readLark(t.Context(), req); !errors.Is(err, ErrRequest) {
		t.Fatal("missing message capability did not reject", err)
	}
	if calls != 2 || h.m.platformCalls.Len() != 0 {
		t.Fatal("read bypassed or Call leaked", calls)
	}
}
