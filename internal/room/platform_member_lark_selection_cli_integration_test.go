//go:build integration || e2e

package room

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func larkConfirmedSelection(t *testing.T, m *roomManager, member platformMemberRequest, mode string) platformSelectionView {
	t.Helper()
	id, _ := newOpaqueID()
	pick := platformSelectionRequest{ServiceInfo: member.ServiceInfo, Caller: member.Caller, OperationID: id, SourceSeq: member.SourceSeq, Input: &platformSelectionInput{Provider: "lark", Kind: "groups", PlatformID: member.Input.PlatformID, PlatformVersion: member.Input.PlatformVersion}}
	started := selectionCall(t, m, "start", pick, false)
	q := selectionQuery(pick, true)
	q.Version = started.Version
	q.Draft = &platformSelectionDraft{ChatIDs: []string{"oc_group_two"}, GroupMessageMode: mode}
	edited := selectionCall(t, m, "update", q, true)
	q.Version, q.Draft = edited.Version, nil
	return selectionCall(t, m, "submit", q, true)
}

func larkSelectionCLIArgs(s platformSelectionView, version uint64, mode string) []string {
	return []string{"member", "notifications", "--lark-from-selection", s.ID, "--result-version", strconv.FormatUint(s.ResultVersion, 10), "--source-seq", strconv.FormatUint(s.SourceSeq, 10), "--notification-version", strconv.FormatUint(version, 10), "--lark-selection-mode", mode}
}

func runLarkSelectionCLI(t *testing.T, m *roomManager, svc *service, s platformSelectionView, args []string) (platformMemberOperation, error) {
	t.Helper()
	client, endpoint := toolPipeServer(t, m)
	env := cliToolEnv(endpoint, svc, MemberState{AgentID: s.AgentID, MembershipID: s.MembershipID})
	var out bytes.Buffer
	err := runPlatformMemberCLI(t.Context(), args, &out, &out, env, client)
	var op platformMemberOperation
	if err == nil && json.Unmarshal(out.Bytes(), &op) != nil {
		t.Fatal(out.String())
	}
	return op, err
}

func TestLarkSelectionShortCLIRangeSemanticsAndOriginalWire(t *testing.T) {
	for _, tc := range []struct {
		name, mode, cardMode   string
		all, paused, exclusive bool
	}{
		{name: "add preserves unselected and conditions", mode: "add"},
		{name: "replace preserves private", mode: "replace"},
		{name: "all to specified", mode: "replace", all: true},
		{name: "replace keeps paused", mode: "replace", paused: true},
		{name: "exclusive and explicit card mode", mode: "replace", exclusive: true, cardMode: "all"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, member := platformMemberHarness(t)
			cfg := h.m.defaultLarkConfig(h.c.ID)
			cfg.Target = platformMemberTarget(member.member())
			cfg.Enabled = true
			cfg.Groups = lark.GroupConfig{Enabled: !tc.paused, Scope: "specified", ChatIDs: []string{"oc_group_one"}, MessageMode: "mentions", AtMe: false, AtAll: true}
			if tc.all {
				cfg.Groups.Scope = "all"
			}
			cfg.Private = lark.PrivateConfig{Enabled: true, Scope: "specified", ChatIDs: []string{"oc_private"}}
			cfg.IntervalSeconds, cfg.BackfillSeconds = 61, 20
			initial, err := h.m.configureLarkSubscription(t.Context(), notification.Key{Owner: member.RoomIdentity, Source: lark.MessagesSourceID}, 0, cfg)
			if err != nil {
				t.Fatal(err)
			}
			// A durable cursor in an untouched private conversation must survive.
			h.m.mu.Lock()
			native, err := h.m.notifications.CurrentLocked(member.RoomIdentity, lark.MessagesSourceID, h.c.ID, cfg.Target)
			if err != nil {
				h.m.mu.Unlock()
				t.Fatal(err)
			}
			state := native.(lark.State)
			progress := lark.ChatProgress{Chat: lark.Chat{ID: "oc_private", Mode: "p2p", Name: "同事"}, Completed: initial.Baseline.UnixMilli(), LastCheck: h.clock.get()}
			state.Chats["oc_private"] = progress
			err = h.m.notifications.SaveLocked(state)
			h.m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			s := larkConfirmedSelection(t, h.m, member, tc.cardMode)
			args := larkSelectionCLIArgs(s, initial.SubscriptionVersion, tc.mode)
			if tc.exclusive {
				args = append(args, "--private-enabled", "false")
			}
			var wire []platformMemberRequest
			client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/platforms/member/notifications" {
					data, _ := io.ReadAll(r.Body)
					var req platformMemberRequest
					if json.Unmarshal(data, &req) != nil || bytes.Contains(data, []byte("selection")) {
						t.Error("convenience leaked into wire", string(data))
					}
					wire = append(wire, req)
					r.Body = io.NopCloser(bytes.NewReader(data))
				} else if r.URL.Path != "/v1/platforms/selection/status" {
					t.Error("unexpected route", r.URL.Path)
				}
				h.m.ServeHTTP(w, r)
			}))
			env := cliToolEnv(endpoint, h.svc, h.members[0])
			run := func(args []string) platformMemberOperation {
				t.Helper()
				var out bytes.Buffer
				if err := runPlatformMemberCLI(t.Context(), args, &out, &out, env, client); err != nil {
					t.Fatal(err, out.String())
				}
				var op platformMemberOperation
				if json.Unmarshal(out.Bytes(), &op) != nil || op.Status != "completed" || op.Schema != 1 {
					t.Fatal(out.String())
				}
				return op
			}
			op := run(args)
			full := []string{"member", "notifications", "--platform-id", s.Input.PlatformID, "--platform-version", strconv.FormatUint(s.Input.PlatformVersion, 10), "--notification-version", "1", "--operation-id", op.ID, "--source-seq", strconv.FormatUint(s.SourceSeq, 10)}
			if tc.mode == "add" {
				full = append(full, "--add-chat-id", "oc_group_two")
			} else {
				full = append(full, "--group-scope", "specified", "--group-chat-id", "oc_group_two")
			}
			if tc.cardMode != "" {
				full = append(full, "--group-message-mode", tc.cardMode)
			}
			if tc.exclusive {
				full = append(full, "--private-enabled", "false")
			}
			if !reflect.DeepEqual(op, run(full)) || len(wire) != 2 || !reflect.DeepEqual(wire[0], wire[1]) {
				t.Fatal("original request differs", wire)
			}
			got := rangeConfigForTest(op.Config)
			wantGroups := []string{"oc_group_two"}
			if tc.mode == "add" {
				wantGroups = []string{"oc_group_one", "oc_group_two"}
			}
			wantMode := "mentions"
			if tc.cardMode != "" {
				wantMode = tc.cardMode
			}
			if !reflect.DeepEqual(got.Groups.ChatIDs, wantGroups) || got.Groups.Scope != "specified" || got.Groups.Enabled == tc.paused || got.Groups.MessageMode != wantMode || got.Groups.AtMe || !got.Groups.AtAll || got.Private.Enabled == tc.exclusive || !reflect.DeepEqual(got.Private.ChatIDs, cfg.Private.ChatIDs) || got.IntervalSeconds != cfg.IntervalSeconds || !got.BackfillStart.Equal(initial.Config.BackfillStart) || got.BackfillSeconds != initial.Config.BackfillSeconds {
				t.Fatal("range semantics lost", got)
			}
			h.m.mu.Lock()
			native, err = h.m.notifications.CurrentLocked(member.RoomIdentity, lark.MessagesSourceID, h.c.ID, cfg.Target)
			h.m.mu.Unlock()
			after := native.(lark.State)
			if err != nil || after.SubscriptionID != state.SubscriptionID || !after.Baseline.Equal(state.Baseline) || !reflect.DeepEqual(after.Chats["oc_private"], progress) {
				t.Fatal("progress or identity changed", err)
			}
			before := gitlabMemberGet(t, h.m, member)
			changed := append(append([]string{}, args...), "--group-at-me", "true")
			if _, err := runLarkSelectionCLI(t, h.m, h.svc, s, changed); err == nil || !reflect.DeepEqual(before, gitlabMemberGet(t, h.m, member)) {
				t.Fatal("changed retry accepted", err)
			}
		})
	}
}

func TestLarkSelectionShortCLIStaleAndOldWriter(t *testing.T) {
	for _, oldWriter := range []bool{false, true} {
		t.Run(strconv.FormatBool(oldWriter), func(t *testing.T) {
			h, req := platformMemberHarness(t)
			s := larkConfirmedSelection(t, h.m, req, "")
			if oldWriter {
				gitlabMemberApply(t, h.m, "notifications", req)
			} else {
				cfg := h.m.defaultLarkConfig(h.c.ID)
				cfg.Target = platformMemberTarget(req.member())
				cfg.Groups.ChatIDs = []string{"oc_group_one"}
				if _, err := h.m.configureLarkSubscription(t.Context(), notification.Key{Owner: req.RoomIdentity, Source: lark.MessagesSourceID}, 0, cfg); err != nil {
					t.Fatal(err)
				}
			}
			before := gitlabMemberGet(t, h.m, req)
			_, err := runLarkSelectionCLI(t, h.m, h.svc, s, larkSelectionCLIArgs(s, 0, "add"))
			if err == nil || !reflect.DeepEqual(before, gitlabMemberGet(t, h.m, req)) {
				t.Fatal("stale intent wrote", err)
			}
			if oldWriter && !strings.Contains(err.Error(), req.OperationID) {
				t.Fatal("original receipt missing", err)
			}
		})
	}
}

func TestLarkSelectionShortCLILostResponseAndRestart(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		t.Run(strconv.FormatBool(unknown), func(t *testing.T) {
			h, req := platformMemberHarness(t)
			s := larkConfirmedSelection(t, h.m, req, "mentions")
			args := append(larkSelectionCLIArgs(s, 0, "replace"), "--enabled", "false", "--group-at-me", "true", "--group-at-all", "false")
			id := selectionApplicationID(s.ID, 1)
			real := h.m.store.ops
			if unknown {
				h.m.mu.Lock()
				h.m.store.ops.rename = func(from, to string) error {
					if to == h.m.platformMemberPath(id) {
						data, _ := os.ReadFile(from)
						var op platformMemberOperation
						if json.Unmarshal(data, &op) == nil && op.Status == "completed" {
							return os.ErrPermission
						}
					}
					return real.rename(from, to)
				}
				h.m.mu.Unlock()
			}
			client, endpoint := toolPipeServer(t, h.m)
			transport := client.Transport
			client.Transport = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
				response, err := transport.RoundTrip(r)
				if err == nil && r.URL.Path == "/v1/platforms/member/notifications" {
					_, _ = io.Copy(io.Discard, response.Body)
					response.Body.Close()
					return nil, io.ErrUnexpectedEOF
				}
				return response, err
			})
			env := cliToolEnv(endpoint, h.svc, h.members[0])
			if err := runPlatformMemberCLI(t.Context(), args, io.Discard, io.Discard, env, client); err == nil || !strings.Contains(err.Error(), id) {
				t.Fatal("missing recovery ID", err)
			}
			h.m.mu.Lock()
			h.m.store.ops = real
			native, stateErr := h.m.notifications.CurrentLocked(req.RoomIdentity, lark.MessagesSourceID, req.Input.PlatformID, platformMemberTarget(req.member()))
			h.m.mu.Unlock()
			if stateErr != nil || native == nil {
				t.Fatal("missing saved subscription", stateErr)
			}
			before := native.(lark.State)
			if err := h.m.close(); err != nil {
				t.Fatal(err)
			}
			m := testManager(t, h.m.store.dir, nil)
			svc := eventLiveService(t, &eventHarness{m: m, room: roomSummary{RoomIdentity: req.RoomIdentity}})
			op, err := runLarkSelectionCLI(t, m, svc, s, args)
			want := "completed"
			if unknown {
				want = "unknown"
			}
			req.ServiceInfo = svc.info
			after := gitlabMemberGet(t, m, req)
			if err != nil || op.Status != want || op.ID != id || before.SubscriptionVersion != after.NotificationVersion || before.SubscriptionID != after.SubscriptionID || !before.Baseline.Equal(after.Baseline) || !reflect.DeepEqual(before.Config, rangeConfigForTest(after.Config)) {
				t.Fatal("restart replayed or lost receipt", op, err)
			}
			// Historical recovery also leaves later authoritative settings untouched.
			if !unknown {
				cfg := rangeConfigForTest(after.Config)
				cfg.IntervalSeconds = 90
				if _, err := m.configureLarkSubscription(t.Context(), notification.Key{Owner: req.RoomIdentity, Source: lark.MessagesSourceID, SubscriptionID: after.SubscriptionID}, after.NotificationVersion, cfg); err != nil {
					t.Fatal(err)
				}
				current := gitlabMemberGet(t, m, req)
				replay, err := runLarkSelectionCLI(t, m, svc, s, args)
				if err != nil || !reflect.DeepEqual(op, replay) || !reflect.DeepEqual(current, gitlabMemberGet(t, m, req)) {
					t.Fatal("historical retry changed current settings", err)
				}
			}
		})
	}
}

func TestLarkSelectionShortCLIRejectsInvalidEvidence(t *testing.T) {
	h, req := platformMemberHarness(t)
	s := larkConfirmedSelection(t, h.m, req, "")
	for _, change := range []string{"waiting", "cancelled", "expired", "result", "source", "member", "room", "actor", "account", "kind", "empty", "private", "mismatched", "duplicate", "mode"} {
		t.Run(change, func(t *testing.T) {
			data, _ := json.Marshal(s)
			var bad platformSelectionView
			_ = json.Unmarshal(data, &bad)
			switch change {
			case "waiting", "cancelled", "expired":
				bad.Status = change
			case "result":
				bad.ResultVersion++
			case "source":
				bad.SourceSeq++
			case "member":
				bad.MembershipID = "other"
			case "room":
				bad.RoomInstance = strings.Repeat("b", 32)
			case "actor":
				bad.ResultActor.ID = "other-human"
			case "account":
				bad.Account.Provider = "gmail"
			case "kind":
				bad.Input.Kind = "account"
			case "empty":
				bad.Draft.ChatIDs, bad.Chats = nil, nil
			case "private":
				bad.Chats[0], _ = json.Marshal(lark.Chat{ID: "oc_group_two", Mode: "p2p", Name: "person"})
			case "mismatched":
				bad.Draft.ChatIDs[0] = "oc_other"
			case "duplicate":
				bad.Draft.ChatIDs = append(bad.Draft.ChatIDs, bad.Draft.ChatIDs[0])
				bad.Chats = append(bad.Chats, bad.Chats[0])
			case "mode":
				bad.Draft.GroupMessageMode = "guess"
			}
			client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/platforms/selection/status" {
					t.Error("invalid evidence reached write", r.URL.Path)
				}
				_ = json.NewEncoder(w).Encode(bad)
			}))
			env := cliToolEnv(endpoint, h.svc, h.members[0])
			if err := runPlatformMemberCLI(t.Context(), larkSelectionCLIArgs(s, 0, "add"), io.Discard, io.Discard, env, client); err == nil {
				t.Fatal("invalid evidence accepted")
			}
		})
	}
}
