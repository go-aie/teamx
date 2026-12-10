//go:build integration || e2e

package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gmail"
)

func gmailSelectionFixture(t *testing.T, existing bool, beforeConnect ...func(*roomManager, *service)) (*roomManager, *service, platformMemberRequest, platformSelectionRequest, gmail.Config) {
	return gmailSelectionFixtureWithInputs(t, existing, false, beforeConnect...)
}
func gmailSelectionFixtureWithInputs(t *testing.T, existing, unified bool, beforeConnect ...func(*roomManager, *service)) (*roomManager, *service, platformMemberRequest, platformSelectionRequest, gmail.Config) {
	t.Helper()
	m, svc, member, _ := gmailLabelsFixtureWithInputs(t, unified, beforeConnect...)
	cfg := gmail.DefaultConfig(member.Input.PlatformID)
	cfg.Target = platformMemberTarget(member.member())
	cfg.Enabled = false
	var state *gmail.State
	if existing {
		cfg.LabelFilter = gmail.LabelFilter{IncludeAny: []string{"work"}, ExcludeAny: []string{"CATEGORY_SOCIAL"}}
		if code := configureGmailFilterHTTP(t, m, member.RoomIdentity, nil, cfg); code != 200 {
			t.Fatal(code)
		}
		v := gmailSourceState(t, m, member.RoomIdentity)
		state = &v
		cfg = v.Config
	}
	source, e := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: member.RoomIdentity, Caller: humanCaller, ClientMessageID: "gmail-select-request", Text: "选择 Gmail 通知标签；已有订阅保持暂停，首次配置也保持暂停。"})
	if e != nil {
		t.Fatal(e)
	}
	id, _ := newOpaqueID()
	base := cfg
	base.LabelFilter = gmail.LabelFilter{}
	ctx := map[string]any{"version": 1, "source_id": gmail.MessagesSourceID, "subscription_id": "", "subscription_version": 0, "base_config": base}
	if state != nil {
		ctx["subscription_id"], ctx["subscription_version"] = state.SubscriptionID, state.SubscriptionVersion
	}
	mode := "inbox"
	req := platformSelectionRequest{ServiceInfo: svc.info, Caller: member.Caller, OperationID: id, SourceSeq: source.Seq, Input: &platformSelectionInput{Provider: "gmail", Kind: "gmail_notification_labels", PlatformID: member.Input.PlatformID, PlatformVersion: member.Input.PlatformVersion, Context: platforms.SelectionValue(ctx)}, Draft: &platformSelectionDraft{Native: platforms.SelectionValue(map[string]any{"version": 1, "label_filter": cfg.LabelFilter})}, Notify: &mode}
	m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) { return labelResponse(), nil })
	return m, svc, member, req, cfg
}
func gmailConfirmedSelection(t *testing.T, m *roomManager, req platformSelectionRequest) platformSelectionView {
	t.Helper()
	first := selectionCall(t, m, "start", req, false)
	replay := selectionCall(t, m, "start", req, false)
	if !reflect.DeepEqual(first, replay) {
		t.Fatal("start retry changed context")
	}
	q := selectionQuery(req, true)
	q.Version = first.Version
	q.Draft = &platformSelectionDraft{Native: platforms.SelectionValue(map[string]any{"version": 1, "label_filter": gmail.LabelFilter{IncludeAny: []string{"work"}, ExcludeAny: []string{"CATEGORY_PROMOTIONS", "CATEGORY_SOCIAL"}}})}
	updated := selectionCall(t, m, "update", q, true)
	q.Draft = nil
	q.Version = updated.Version
	m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
		t.Error("submission contacted Gmail")
		return nil, errors.New("offline")
	})
	result := selectionCall(t, m, "submit", q, true)
	if result.Status != "completed" || result.Schema != 2 || result.Application == nil || result.Application.State != "pending" {
		t.Fatal(result)
	}
	if again := selectionCall(t, m, "submit", q, true); !reflect.DeepEqual(again.platformSelection, result.platformSelection) {
		t.Fatal("duplicate result changed")
	}
	return result
}
func gmailSelectionApplyRequest(t *testing.T, member platformMemberRequest, s platformSelectionView) platformMemberRequest {
	t.Helper()
	app, _ := defaultPlatformCatalog().NotificationApplication(gmail.MessagesSourceID)
	cfg, e := app.SelectionConfig(s.evidence(), platformMemberTarget(s.MemberIdentity))
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(cfg.Config)
	member.SourceSeq = s.SourceSeq
	member.OperationID = selectionApplicationID(s.ID, s.ResultVersion)
	member.Input = &platformMemberInput{PlatformID: s.Input.PlatformID, PlatformVersion: s.Input.PlatformVersion, NotificationVersion: cfg.Version, Selection: &platforms.SelectionResultReference{OperationID: s.ID, ResultVersion: s.ResultVersion}, Notification: &memberNotificationSettings{Channel: "messages", Config: raw}}
	return member
}
func TestGmailSelectionMemberReceiptAndReopen(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(strconv.FormatBool(existing), func(t *testing.T) {
			m, svc, member, req, _ := gmailSelectionFixture(t, existing)
			result := gmailConfirmedSelection(t, m, req)
			apply := gmailSelectionApplyRequest(t, member, result)
			client, endpoint := toolPipeServer(t, m)
			env := cliToolEnv(endpoint, svc, MemberState{AgentID: member.Caller.ID, MembershipID: member.Caller.MembershipID})
			args := []string{"member", "notifications", "--platform-id", apply.Input.PlatformID, "--platform-version", strconv.FormatUint(apply.Input.PlatformVersion, 10), "--notification-version", strconv.FormatUint(apply.Input.NotificationVersion, 10), "--operation-id", apply.OperationID, "--source-seq", strconv.FormatUint(apply.SourceSeq, 10), "--notification-channel", "messages", "--notification-config", string(apply.Input.Notification.Config), "--selection-operation-id", result.ID, "--selection-result-version", "1"}
			var out bytes.Buffer
			if e := runPlatformMemberCLI(t.Context(), args, &out, &out, env, client); e != nil {
				t.Fatal(e, out.String())
			}
			var op platformMemberOperation
			if json.Unmarshal(out.Bytes(), &op) != nil || op.Schema != 6 || op.Status != "completed" {
				t.Fatal(out.String())
			}
			state := gmailSourceState(t, m, member.RoomIdentity)
			if state.Config.Enabled || len(state.Config.LabelFilter.ExcludeAny) != 2 {
				t.Fatal("intent not preserved", state.Config)
			}
			view := selectionCall(t, m, "status", selectionQuery(req, false), false)
			if view.Application.State != "completed" || view.Application.Result.Status != "applied" {
				t.Fatal(view.Application)
			}
			// Acknowledge is independent of saving, and reading never reapplies.
			q := selectionQuery(req, false)
			q.ResultVersion = 1
			selectionCall(t, m, "acknowledge", q, false)
			before := state.SubscriptionVersion
			out.Reset()
			if e := runPlatformMemberCLI(t.Context(), args, &out, &out, env, client); e != nil {
				t.Fatal(e)
			}
			if gmailSourceState(t, m, member.RoomIdentity).SubscriptionVersion != before {
				t.Fatal("replayed config")
			}
			root, catalog := m.store.dir, m.platformCatalog
			if e := m.close(); e != nil {
				t.Fatal(e)
			}
			reopened := testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
			reopened.mu.Lock()
			saved, e := reopened.readPlatformSelectionLocked(result.ID)
			receipt, re := reopened.readPlatformMemberLocked(apply.OperationID)
			reopened.mu.Unlock()
			if e != nil || re != nil || saved.Status != "completed" || receipt.Status != "completed" {
				t.Fatal(e, re)
			}
		})
	}
}
func TestGmailSelectionRejectsBothStaleEntryOrders(t *testing.T) {
	for _, settingsFirst := range []bool{true, false} {
		t.Run(strconv.FormatBool(settingsFirst), func(t *testing.T) {
			m, _, member, req, _ := gmailSelectionFixture(t, true)
			s := gmailConfirmedSelection(t, m, req)
			apply := gmailSelectionApplyRequest(t, member, s)
			old := gmailSourceState(t, m, member.RoomIdentity)
			settings := old.Config
			settings.IntervalSeconds = 75
			if settingsFirst {
				if code := configureGmailFilterHTTP(t, m, member.RoomIdentity, &old, settings); code != 200 {
					t.Fatal(code)
				}
			}
			w := managerHTTP(m, "/v1/platforms/member/notifications", apply)
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			var op platformMemberOperation
			_ = json.Unmarshal(w.Body.Bytes(), &op)
			if settingsFirst {
				if op.Status != "failed" || op.Result.ErrorCode != "conflict" || gmailSourceState(t, m, member.RoomIdentity).Config.IntervalSeconds != 75 {
					t.Fatal(op)
				}
			} else if code := configureGmailFilterHTTP(t, m, member.RoomIdentity, &old, settings); code != 409 {
				t.Fatal("settings overwrote card", code)
			}
			view := selectionCall(t, m, "status", selectionQuery(req, false), false)
			if view.Application.State != op.Status {
				t.Fatal(view.Application, op)
			}
		})
	}
}
func TestGmailSelectionReferencesCannotChangeConfirmedIntent(t *testing.T) {
	for _, change := range []string{"config", "result", "member", "id", "source"} {
		t.Run(change, func(t *testing.T) {
			m, _, member, req, _ := gmailSelectionFixture(t, true)
			s := gmailConfirmedSelection(t, m, req)
			apply := gmailSelectionApplyRequest(t, member, s)
			switch change {
			case "config":
				apply.Input.Notification.Config = json.RawMessage(strings.Replace(string(apply.Input.Notification.Config), "CATEGORY_SOCIAL", "IMPORTANT", 1))
			case "result":
				apply.Input.Selection.ResultVersion = 2
			case "member":
				apply.Caller.MembershipID = "changed"
			case "id":
				apply.OperationID = strings.Repeat("f", 32)
			case "source":
				apply.SourceSeq++
			}
			before := gmailSourceState(t, m, member.RoomIdentity)
			if w := managerHTTP(m, "/v1/platforms/member/notifications", apply); w.Code == 200 {
				t.Fatal(w.Body.String())
			}
			after := gmailSourceState(t, m, member.RoomIdentity)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("invalid ref changed config")
			}
		})
	}
}

func TestGmailSelectionNativePersistenceBoundsAndOldOwners(t *testing.T) {
	m, _, _, req, _ := gmailSelectionFixture(t, true)
	s := selectionCall(t, m, "start", req, false)
	m.mu.Lock()
	saved, e := m.readPlatformSelectionLocked(s.ID)
	if e == nil {
		bad := saved
		bad.Schema = 1
		e = m.store.save(m.selectionPath(s.ID), bad, 128<<10)
	}
	_, readErr := m.readPlatformSelectionLocked(s.ID)
	_ = m.savePlatformSelectionLocked(saved)
	m.mu.Unlock()
	if e != nil || readErr == nil {
		t.Fatal("schema 1 accepted native context", e, readErr)
	}
	for _, provider := range []string{"gitlab", "lark", "scion"} {
		h, _ := defaultPlatformCatalog().Selection(provider)
		in := platforms.SelectionInput{Provider: provider, Kind: "account", Origin: "https://example.test", Context: platforms.SelectionValue(map[string]int{"version": 1})}
		if h.ValidInput(in) || h.ValidDraft(in, platforms.SelectionDraft{Native: platforms.SelectionValue(map[string]int{"version": 1})}) {
			t.Fatal("old provider silently accepted native payload", provider)
		}
	}
	q := selectionQuery(req, true)
	q.Version = s.Version
	ids := make([]string, 70)
	for i := range ids {
		ids[i] = strconv.Itoa(i) + strings.Repeat("x", 250)
	}
	q.Draft = &platformSelectionDraft{Native: platforms.SelectionValue(map[string]any{"version": 1, "label_filter": gmail.LabelFilter{IncludeAny: ids}})}
	if w := managerHTTP(m, "/v1/platforms/selection-interactions/update", q); w.Code != 400 {
		t.Fatal("native size budget", w.Code)
	}
	q.Draft = nil
	q.Version = s.Version
	cancelled := selectionCall(t, m, "cancel", q, true)
	if cancelled.Status != "cancelled" || cancelled.ResultVersion != 1 {
		t.Fatal(cancelled)
	}
	if again := selectionCall(t, m, "cancel", q, true); !reflect.DeepEqual(again.platformSelection, cancelled.platformSelection) {
		t.Fatal("cancel replay changed intent")
	}
}

func TestGmailSelectionUnknownReceiptNeverReplaysAfterReopen(t *testing.T) {
	for _, afterReplace := range []bool{false, true} {
		t.Run(strconv.FormatBool(afterReplace), func(t *testing.T) {
			m, _, member, req, _ := gmailSelectionFixture(t, true)
			s := gmailConfirmedSelection(t, m, req)
			apply := gmailSelectionApplyRequest(t, member, s)
			real := m.store.ops
			m.mu.Lock()
			m.store.ops.rename = func(from, to string) error {
				if to == m.platformMemberPath(apply.OperationID) {
					data, _ := os.ReadFile(from)
					var op platformMemberOperation
					if json.Unmarshal(data, &op) == nil && op.Status == "completed" {
						if afterReplace {
							if e := real.rename(from, to); e != nil {
								return e
							}
						}
						return os.ErrPermission
					}
				}
				return real.rename(from, to)
			}
			m.mu.Unlock()
			if w := managerHTTP(m, "/v1/platforms/member/notifications", apply); w.Code == 200 {
				t.Fatal("uncertain save reported success")
			}
			m.mu.Lock()
			m.store.ops = real
			m.mu.Unlock()
			current := gmailSourceState(t, m, member.RoomIdentity)
			version := current.SubscriptionVersion
			root, catalog := m.store.dir, m.platformCatalog
			if e := m.close(); e != nil {
				t.Fatal(e)
			}
			reopened := testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
			svc := eventLiveService(t, &eventHarness{m: reopened, room: roomSummary{RoomIdentity: member.RoomIdentity}})
			apply.ServiceInfo = svc.info
			w := managerHTTP(reopened, "/v1/platforms/member/notifications", apply)
			var op platformMemberOperation
			want := "unknown"
			if afterReplace {
				want = "completed"
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &op) != nil || op.Status != want {
				t.Fatal(w.Code, w.Body.String())
			}
			if gmailSourceState(t, reopened, member.RoomIdentity).SubscriptionVersion != version {
				t.Fatal("original receipt was reapplied")
			}
			// The new CLI must recover this original schema 6 receipt by reading,
			// including unknown after restart, without another writer submission.
			client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/platforms/member/notifications" {
					t.Error("short CLI resubmitted an existing receipt")
				}
				reopened.ServeHTTP(w, r)
			}))
			env := cliToolEnv(endpoint, svc, MemberState{AgentID: member.Caller.ID, MembershipID: member.Caller.MembershipID})
			var out bytes.Buffer
			if err := runPlatformMemberCLI(t.Context(), gmailSelectionCLIArgs(s), &out, &out, env, client); err != nil {
				t.Fatal(err, out.String())
			}
			var recovered platformMemberOperation
			if json.Unmarshal(out.Bytes(), &recovered) != nil || recovered.Status != want || !reflect.DeepEqual(current, gmailSourceState(t, reopened, member.RoomIdentity)) {
				t.Fatal("short CLI changed an unknown/completed operation after reopen", out.String())
			}
			q := selectionQuery(req, false)
			q.ServiceInfo = svc.info
			view := selectionCall(t, reopened, "status", q, false)
			if view.Application.State != want {
				t.Fatal(view.Application)
			}
		})
	}
}
