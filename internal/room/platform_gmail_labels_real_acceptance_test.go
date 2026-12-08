//go:build integration || e2e

package room

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gmail"
)

// Real Google is opt-in and physically bounded in the only remote transport.
// Reuses the original locked isolated account; never copies credentials or sends.
func TestRealGmailLabelSelectionAndBoundedNotifications(t *testing.T) {
	root, out := os.Getenv("TEAMX_GMAIL_FILTER_ROOT"), os.Getenv("TEAMX_GMAIL_FILTER_OUTPUT")
	if root == "" {
		t.Skip("explicit isolated Gmail root and bounded consent required")
	}
	if !filepath.IsAbs(root) || !filepath.IsAbs(out) || os.Getenv("TEAMX_GMAIL_FILTER_CONSENT") != "three-recent-and-one-new-readonly" {
		t.Fatal("explicit read-only sample contract required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal("fresh private output required", err)
	}
	t.Setenv("USER", humanCaller.ID)
	b, err := os.ReadFile(filepath.Join(root, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var prior struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(b, &prior) != nil || prior.Status != "google_and_metadata_passed" {
		t.Fatal("existing G1a acceptance receipt required")
	}
	catalog, err := platforms.NewCatalog(builtin.Definition)
	if err != nil {
		t.Fatal(err)
	}
	m := testManagerWithCatalog(t, filepath.Join(root, "data"), managerTestProfiles(t), catalog)
	m.config.endpoint = "http://127.0.0.1:18094"
	m.mu.Lock()
	file, err := m.platforms.Load()
	m.mu.Unlock()
	if err != nil || len(file.Platforms) != 1 || file.Platforms[0].Provider != "gmail" {
		t.Fatal("single original Gmail account required")
	}
	account := file.Platforms[0]
	report := map[string]any{"status": "started", "remote_writes": 0, "historical_read_limit": 3, "natural_read_limit": 1, "natural_wait_limit_seconds": 600}
	var mu sync.Mutex
	reuse := os.Getenv("TEAMX_GMAIL_FILTER_REUSE_REPORT")
	phase := "historical"
	counts := map[string]int{}
	if reuse != "" {
		previous, err := os.ReadFile(reuse)
		if err != nil {
			t.Fatal(err)
		}
		if json.Unmarshal(previous, &report) != nil {
			t.Fatal("invalid original bounded receipt")
		}
		counts["historical"] = 3
		report["historical_receipt_reused"] = true
	}
	var lastLabels []string
	lastWasHistory := false
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		allowed := r.Method == "POST" && r.URL.String() == "https://oauth2.googleapis.com/token"
		full := strings.HasPrefix(r.URL.Path, "/gmail/v1/users/me/messages/") && (r.URL.Query().Get("format") == "full" || r.URL.Query().Get("format") == "metadata")
		if r.Method == "GET" && r.URL.Host == "gmail.googleapis.com" {
			p := r.URL.Path
			allowed = p == "/gmail/v1/users/me/profile" || p == "/gmail/v1/users/me/messages" || p == "/gmail/v1/users/me/history" || p == "/gmail/v1/users/me/labels"
			if full {
				limit := 3
				if phase == "natural" {
					limit = 1
				}
				if counts[phase] >= limit {
					return nil, errors.New("agreed detail read budget exhausted")
				}
				counts[phase]++
				allowed = true
			}
			if p == "/gmail/v1/users/me/history" {
				counts[phase+"_history"]++
				lastWasHistory = true
			}
			if p == "/gmail/v1/users/me/messages" {
				lastWasHistory = false
			}
		}
		if !allowed {
			return nil, errors.New("request outside agreed read-only Gmail scope")
		}
		response, e := http.DefaultTransport.RoundTrip(r)
		if e != nil {
			return response, e
		}
		if full && response.StatusCode == 200 {
			data, e := io.ReadAll(io.LimitReader(response.Body, gmail.MaxResponseBytes+1))
			_ = response.Body.Close()
			if e != nil || len(data) > gmail.MaxResponseBytes {
				return nil, errors.New("bounded Gmail response exceeded")
			}
			var fields struct {
				Labels []string `json:"labelIds"`
			}
			_ = json.Unmarshal(data, &fields)
			lastLabels = fields.Labels
			response.Body = io.NopCloser(strings.NewReader(string(data)))
		}
		return response, nil
	})
	save := func() {
		mu.Lock()
		report["remote_detail_reads"] = map[string]int{"historical": counts["historical"], "natural": counts["natural"]}
		report["history_queries"] = counts["natural_history"]
		mu.Unlock()
		data, _ := json.MarshalIndent(report, "", "  ")
		_ = os.WriteFile(filepath.Join(out, "report.json"), data, 0600)
	}
	defer save()
	// Both sources are independently created through ordinary human configuration.
	create := func(name string, start time.Time) (*service, platformMemberRequest, gmail.State) {
		room := managerCreateWithMembers(t, m, name, 1)
		svc := eventLiveService(t, &eventHarness{m: m, room: room})
		snapshot, e := svc.store.LoadRoom()
		if e != nil {
			t.Fatal(e)
		}
		member := snapshot.Members[0]
		req := platformMemberRequest{ServiceInfo: svc.info, Caller: agentCaller(member.AgentID, member.MembershipID), Input: &platformMemberInput{PlatformID: account.ID, PlatformVersion: account.Version}}
		cfg := gmail.DefaultConfig(account.ID)
		cfg.Target = platformMemberTarget(req.member())
		cfg.Enabled = true
		cfg.BackfillStart = start.UTC().Truncate(time.Second)
		if code := configureGmailFilterHTTP(t, m, req.RoomIdentity, nil, cfg); code != 200 {
			t.Fatal("real source configuration", code)
		}
		return svc, req, gmailSourceState(t, m, req.RoomIdentity)
	}
	if reuse == "" {
		svc, historical, h := create("gmail-filter-history-"+time.Now().UTC().Format("150405"), time.Now().Add(-7*24*time.Hour))
		m.mu.Lock()
		runner := m.notifications.NewRunnerLocked(h.Metadata().Key)
		m.mu.Unlock()
		defer func() {
			s := gmailSourceState(t, m, historical.RoomIdentity)
			cfg := s.Config
			cfg.Enabled = false
			_ = configureGmailFilterHTTP(t, m, historical.RoomIdentity, &s, cfg)
		}()
		changed := false
		for range 80 {
			mu.Lock()
			n := counts["historical"]
			labels := slices.Clone(lastLabels)
			mu.Unlock()
			if n >= 1 && !changed {
				for _, id := range labels {
					if _, e := gmail.NormalizeLabelFilter(gmail.LabelFilter{ExcludeAny: []string{id}}); e == nil {
						cfg := gmailSourceState(t, m, historical.RoomIdentity).Config
						cfg.LabelFilter.ExcludeAny = []string{id}
						current := gmailSourceState(t, m, historical.RoomIdentity)
						if code := configureGmailFilterHTTP(t, m, historical.RoomIdentity, &current, cfg); code != 200 {
							t.Fatal(code)
						}
						m.mu.Lock()
						runner = m.notifications.NewRunnerLocked(current.Metadata().Key)
						m.mu.Unlock()
						changed = true
						break
					}
				}
			}
			if n >= 3 {
				break
			}
			_, _ = runner.Step(t.Context())
			s := gmailSourceState(t, m, historical.RoomIdentity)
			if s.ErrorCode != "" {
				report["historical_error"] = s.ErrorCode
				break
			}
			if !s.LastFull.IsZero() {
				break
			}
		}
		h = gmailSourceState(t, m, historical.RoomIdentity)
		report["historical_pending"] = len(h.Inbox)
		report["historical_label_filtered"] = h.Skipped["label_filtered"]
		report["historical_rule_changed"] = changed
		for len(h.Inbox) > 0 {
			if e := m.notifications.Deliver(t.Context(), h.Metadata().Key, h.SubscriptionVersion); e != nil {
				t.Fatal(e)
			}
			h = gmailSourceState(t, m, historical.RoomIdentity)
		}
		report["historical_member_inbox_groups"] = len(inboxRoutingPreview(t, svc, historical.member()).Entries)
		cfg := h.Config
		cfg.Enabled = false
		if code := configureGmailFilterHTTP(t, m, historical.RoomIdentity, &h, cfg); code != 200 {
			t.Fatal(code)
		}

	}

	// Native history starts at a fresh normal subscription baseline, without
	// manufacturing anchors or observations from the historical sample.
	mu.Lock()
	phase = "natural"
	lastLabels = nil
	lastWasHistory = false
	mu.Unlock()
	liveSvc, member, state := create("gmail-filter-natural-"+time.Now().UTC().Format("150405"), time.Now())
	defer func() {
		s := gmailSourceState(t, m, member.RoomIdentity)
		cfg := s.Config
		cfg.Enabled = false
		_ = configureGmailFilterHTTP(t, m, member.RoomIdentity, &s, cfg)
	}()
	base := state.Config
	base.Enabled = false
	base.LabelFilter = gmail.LabelFilter{}
	stateCfg := state.Config
	stateCfg.Enabled = false
	if code := configureGmailFilterHTTP(t, m, member.RoomIdentity, &state, stateCfg); code != 200 {
		t.Fatal(code)
	}
	state = gmailSourceState(t, m, member.RoomIdentity)
	source, e := liveSvc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: member.RoomIdentity, Caller: humanCaller, ClientMessageID: "gmail-filter-real-card", Text: "请通过标签选择卡片排除社交邮件，保持当前暂停状态；不发送、不修改 Gmail 邮件。"})
	if e != nil {
		t.Fatal(e)
	}
	selectionID, _ := newOpaqueID()
	mode := "inbox"
	contextValue := map[string]any{"version": 1, "source_id": gmail.MessagesSourceID, "subscription_id": state.SubscriptionID, "subscription_version": state.SubscriptionVersion, "base_config": base}
	req := platformSelectionRequest{ServiceInfo: liveSvc.info, Caller: member.Caller, OperationID: selectionID, SourceSeq: source.Seq, Input: &platformSelectionInput{Provider: "gmail", Kind: "gmail_notification_labels", PlatformID: account.ID, PlatformVersion: account.Version, Context: platforms.SelectionValue(contextValue)}, Draft: &platformSelectionDraft{Native: platforms.SelectionValue(map[string]any{"version": 1, "label_filter": gmail.LabelFilter{IncludeAny: []string{}, ExcludeAny: []string{}}})}, Notify: &mode}
	startup, e := readStartupConfig(filepath.Join(root, "config.toml"), true, false)
	if e != nil {
		t.Fatal(e)
	}
	access, e := newServerAccess(startup, "http://127.0.0.1:18094")
	if e != nil {
		t.Fatal(e)
	}
	access.disabled = true
	bindFixtureAccessSubject(access, humanCaller.ID)
	m.config.access = access
	secured := access.wrap(m)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/s/") {
			id, suffix, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/s/"), "/")
			if !ok || id != access.space.SpaceID {
				http.NotFound(w, r)
				return
			}
			u := *r.URL
			u.Path, u.RawPath = "/"+suffix, ""
			r = r.Clone(r.Context())
			r.URL = &u
			w = &spaceResponseWriter{ResponseWriter: w, prefix: spaceRoute(id)}
		}
		secured.ServeHTTP(w, r)
	}))
	access.internal, access.public, access.activeListen = server.URL, server.URL, strings.TrimPrefix(server.URL, "http://")
	defer server.Close()
	m.config.endpoint = server.URL
	liveSvc.endpoint = server.URL
	s := selectionCall(t, m, "start", req, false)
	runGmailSelectionBrowser(t, server.URL, s, "CATEGORY_SOCIAL", filepath.Join(out, "browser"), false)
	s = selectionCall(t, m, "status", selectionQuery(req, false), false)
	apply := gmailSelectionApplyRequest(t, member, s)
	w := managerHTTP(m, "/v1/platforms/member/notifications", apply)
	var op platformMemberOperation
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &op) != nil || op.Status != "completed" {
		t.Fatal("real card member save failed", w.Code)
	}
	runGmailSelectionBrowser(t, server.URL, s, "CATEGORY_SOCIAL", filepath.Join(out, "browser"), true)
	report["real_account_browser_and_member_receipt"] = true
	state = gmailSourceState(t, m, member.RoomIdentity)
	if state.Config.Enabled {
		t.Fatal("card reenabled paused source")
	}
	stateCfg = state.Config
	stateCfg.Enabled = true
	if code := configureGmailFilterHTTP(t, m, member.RoomIdentity, &state, stateCfg); code != 200 {
		t.Fatal(code)
	}
	state = gmailSourceState(t, m, member.RoomIdentity)
	m.mu.Lock()
	liveRunner := m.notifications.NewRunnerLocked(state.Metadata().Key)
	m.mu.Unlock()
	started := time.Now()
	deadline := started.Add(10 * time.Minute)
	report["natural_observation_started"] = started.UTC()
	save()
	t.Log("natural Gmail observation started; bounded at ten minutes and one detail")
	for time.Now().Before(deadline) {
		mu.Lock()
		n := counts["natural"]
		mu.Unlock()
		if n >= 1 {
			break
		}
		duration, _ := liveRunner.Step(t.Context())
		state = gmailSourceState(t, m, member.RoomIdentity)
		if state.ErrorCode != "" {
			report["natural_error"] = state.ErrorCode
			break
		}
		if duration > time.Second {
			if duration > 5*time.Second {
				duration = 5 * time.Second
			}
			select {
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			case <-time.After(duration):
			}
		}
	}
	state = gmailSourceState(t, m, member.RoomIdentity)
	for len(state.Inbox) > 0 {
		if e := m.notifications.Deliver(t.Context(), state.Metadata().Key, state.SubscriptionVersion); e != nil {
			t.Fatal(e)
		}
		state = gmailSourceState(t, m, member.RoomIdentity)
	}
	mu.Lock()
	seen := counts["natural"] > 0
	history := lastWasHistory
	mu.Unlock()
	report["natural_observation_seconds"] = time.Since(started).Seconds()
	report["natural_mail_observed"] = seen
	report["natural_history_candidate"] = seen && history
	report["natural_all_input_groups"] = len(inboxRoutingPreview(t, liveSvc, member.member()).Entries)
	report["natural_label_filtered"] = state.Skipped["label_filtered"]
	stateCfg = state.Config
	stateCfg.Enabled = false
	if code := configureGmailFilterHTTP(t, m, member.RoomIdentity, &state, stateCfg); code != 200 {
		t.Fatal(code)
	}
	report["status"] = "bounded_acceptance_finished"
	if !seen {
		report["natural_result"] = "no new mail during observation; real new-mail gate remains unverified"
	}
	save()
	// Reopen only the isolated manager and verify the actual saved filter and pause.
	saved := gmailSourceState(t, m, member.RoomIdentity)
	dataRoot := m.store.dir
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	m = testManagerWithCatalog(t, dataRoot, managerTestProfiles(t), catalog)
	loaded := gmailSourceState(t, m, member.RoomIdentity)
	if !gmail.EqualConfig(saved.Config, loaded.Config) || loaded.Config.Enabled {
		t.Fatal("reopen changed real settings")
	}
	report["real_pause_and_reopen"] = true
}

func TestRealGmailLabelSelectionReadOnlyReopen(t *testing.T) {
	root := os.Getenv("TEAMX_GMAIL_FILTER_REOPEN_ROOT")
	if root == "" {
		t.Skip("explicit isolated read-only reopen root required")
	}
	if !filepath.IsAbs(root) {
		t.Fatal("absolute root required")
	}
	catalog, e := platforms.NewCatalog(builtin.Definition)
	if e != nil {
		t.Fatal(e)
	}
	m := testManagerWithCatalog(t, filepath.Join(root, "data"), managerTestProfiles(t), catalog)
	m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
		t.Error("read-only reopen performed network access")
		return nil, errors.New("offline read-only reopen")
	})
	m.mu.Lock()
	selections, e := m.platformSelectionsLocked()
	ops, oe := m.platformMemberOperationsLocked()
	m.mu.Unlock()
	if e != nil || oe != nil {
		t.Fatal("saved selection/reference rejected", e, oe)
	}
	found := false
	for _, op := range ops {
		found = found || op.Schema == 6 && op.Status == "completed"
	}
	if !found || len(selections) == 0 {
		t.Fatal("actual saved card and member reference required")
	}
}
