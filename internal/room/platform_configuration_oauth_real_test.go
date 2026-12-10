//go:build e2e

package room

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	builtingitlab "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	builtingmail "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Access-only copies of exact existing accounts. The sole transport rejects
// refresh/revoke and business writes; local settings live in a fresh store.
func TestPlatformConfigurationOAuthRealReadOnly(t *testing.T) {
	source, out := os.Getenv("TEAMX_CONFIGURATION_REAL_SNAPSHOT"), os.Getenv("TEAMX_CONFIGURATION_REAL_OUTPUT")
	if source == "" {
		t.Skip("explicit private snapshot and fresh output required")
	}
	if !filepath.IsAbs(source) || !filepath.IsAbs(out) {
		t.Fatal("absolute snapshot and fresh output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal("snapshot unavailable")
	}
	before := sha256.Sum256(raw)
	defer func() {
		after, err := os.ReadFile(source)
		if err != nil || sha256.Sum256(after) != before {
			t.Error("source snapshot changed during access-only acceptance")
		}
	}()
	var file registry.Snapshot
	if json.Unmarshal(raw, &file) != nil || file.Version != registry.ConfigurationVersion {
		t.Fatal("current private snapshot required")
	}
	catalog, err := platforms.NewCatalog(builtingitlab.Definition, builtingmail.Definition)
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"gitlab", "gmail"} {
		t.Run(provider, func(t *testing.T) {
			report := map[string]any{"status": "failed", "provider": provider, "remote_writes": 0, "refresh_allowed": false, "source_unchanged": true, "collection": "not run"}
			defer func() {
				data, _ := json.MarshalIndent(report, "", "  ")
				_ = os.WriteFile(filepath.Join(out, provider+".json"), data, 0600)
			}()
			var account registry.Record
			matches := 0
			for _, record := range file.Platforms {
				if record.Provider == provider {
					account = record
					matches++
				}
			}
			if matches != 1 {
				t.Fatal("one exact account required per provider")
			}
			grant, app, err := registry.OAuthRecord(file, account.CredentialID)
			if err != nil || grant.State != "active" || !grant.ExpiresAt.After(time.Now().Add(time.Minute)) {
				report["blocker"] = "current_access_grant_unavailable"
				t.Fatal("current access grant required; refresh is deliberately disabled")
			}
			m := testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), catalog)
			isolated := registry.Snapshot{Version: file.Version, InstallationID: file.InstallationID, Platforms: []registry.Record{account}, OAuthApplications: []registry.OAuthApplication{app}, OAuthCredentials: []registry.OAuthCredential{grant}}
			if err := m.store.save(m.platformsPathForTest(), isolated, 2<<20); err != nil {
				t.Fatal("isolated snapshot save failed")
			}
			if _, err := m.platforms.Load(); err != nil {
				t.Fatal("isolated snapshot validation failed", err)
			}
			var mu sync.Mutex
			reads := map[string]int{}
			m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
				allowed := r.Method == http.MethodGet && r.URL.Scheme == "https" && (provider == "gitlab" && r.URL.Scheme+"://"+r.URL.Host == account.URL && strings.HasPrefix(r.URL.Path, "/api/v4/") || provider == "gmail" && r.URL.Host == "gmail.googleapis.com" && (r.URL.Path == "/gmail/v1/users/me/labels" || r.URL.Path == "/gmail/v1/users/me/profile"))
				if !allowed {
					return nil, errors.New("outside access-only configuration acceptance")
				}
				mu.Lock()
				reads[r.URL.Host+r.URL.Path]++
				mu.Unlock()
				return http.DefaultTransport.RoundTrip(r)
			})
			defer func() { mu.Lock(); defer mu.Unlock(); report["reads"] = reads }()
			room := managerCreate(t, m, "c4-real-"+provider)
			svc := eventLiveService(t, &eventHarness{m: m, room: room})
			snapshot, err := svc.store.LoadRoom()
			if err != nil || len(snapshot.Members) == 0 {
				t.Fatal("isolated member required")
			}
			member := snapshot.Members[0]
			posted, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "c4-isolated-selection", Text: "仅在隔离验收配置中选择一个当前可见项目或标签并保存通知设置；不要改变正式订阅或远端业务。"})
			if err != nil {
				t.Fatal(err)
			}
			id, _ := newOpaqueID()
			req := platformMemberRequest{ServiceInfo: svc.info, Caller: agentCaller(member.AgentID, member.MembershipID), SourceSeq: posted.Seq, Input: &platformMemberInput{PlatformID: account.ID, PlatformVersion: account.Version}}
			pick := platformSelectionRequest{ServiceInfo: svc.info, Caller: req.Caller, SourceSeq: posted.Seq, OperationID: id, Input: &platformSelectionInput{Provider: provider, PlatformID: account.ID, PlatformVersion: account.Version}}
			var draft platformSelectionDraft
			query := req
			query.SourceSeq = 0
			if provider == "gitlab" {
				w := managerHTTP(m, "/v1/platforms/projects", query)
				var page gitlab.ProjectPage
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Projects) == 0 {
					t.Fatal("real project directory failed", w.Code)
				}
				pick.Input.Kind = "projects"
				draft.ProjectID, draft.ProjectPath = page.Projects[0].ID, page.Projects[0].Path
			} else {
				w := managerHTTP(m, "/v1/platforms/member/gmail-labels", query)
				var page struct {
					Labels   []gmail.Label `json:"labels"`
					Complete bool          `json:"complete"`
				}
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || !page.Complete || len(page.Labels) == 0 {
					t.Fatal("real label directory failed", w.Code)
				}
				cfg := gmail.DefaultConfig(account.ID)
				cfg.Enabled, cfg.Target = false, platformMemberTarget(req.member())
				pick.Input.Kind = "gmail_notification_labels"
				pick.Input.Context = platforms.SelectionValue(map[string]any{"version": 1, "source_id": gmail.MessagesSourceID, "subscription_id": "", "subscription_version": 0, "base_config": cfg})
				pick.Draft = &platformSelectionDraft{Native: platforms.SelectionValue(map[string]any{"version": 1, "label_filter": gmail.LabelFilter{}})}
				var filter gmail.LabelFilter
				for _, label := range page.Labels {
					if eligible, err := gmail.NormalizeLabelFilter(gmail.LabelFilter{IncludeAny: []string{label.ID}}); err == nil {
						filter = eligible
						break
					}
				}
				if filter.Empty() {
					t.Fatal("no eligible native notification label")
				}
				draft.Native = platforms.SelectionValue(map[string]any{"version": 1, "label_filter": filter})
			}
			started := selectionCall(t, m, "start", pick, false)
			q := selectionQuery(pick, true)
			q.Version, q.Draft = started.Version, &draft
			edited := selectionCall(t, m, "update", q, true)
			q.Version, q.Draft = edited.Version, nil
			selected := selectionCall(t, m, "submit", q, true)
			args := []string{"member", "notifications", "--" + provider + "-from-selection", selected.ID, "--result-version", strconv.FormatUint(selected.ResultVersion, 10), "--source-seq", strconv.FormatUint(posted.Seq, 10)}
			if provider == "gmail" {
				args[2] = "--from-selection"
			}
			if provider == "gitlab" {
				args = append(args, "--notification-version", "0", "--events-enabled", "true")
			}
			client, endpoint := toolPipeServer(t, m)
			var output bytes.Buffer
			if err := runPlatformMemberCLI(t.Context(), args, &output, &output, cliToolEnv(endpoint, svc, member), client); err != nil {
				t.Fatal("real-account isolated short CLI failed", err)
			}
			var operation platformMemberOperation
			if json.Unmarshal(output.Bytes(), &operation) != nil || operation.Status != "completed" {
				t.Fatal("isolated receipt did not complete")
			}
			report["status"], report["schema"], report["account_id"], report["operation_id"] = "configuration_passed", operation.Schema, account.ID, operation.ID
		})
	}
}
