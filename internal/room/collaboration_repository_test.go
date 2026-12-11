package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestCollaborationPlanRepositoryReadinessAndLaunchPreflight(t *testing.T) {
	for _, tc := range []struct {
		mode, reason string
		status       int
	}{
		{"ok", "", http.StatusOK},
		{"empty", "repository_empty", http.StatusConflict},
		{"wrong", "repository_identity_changed", http.StatusConflict},
		{"missing-branch", "branch_not_found", http.StatusConflict},
		{"no-changeset", "branch_without_changeset", http.StatusConflict},
		{"bad-schema", "repository_invalid_response", http.StatusInternalServerError},
		{"permission", "permission_denied", http.StatusForbidden},
		{"read-failed", "repository_read_failed", http.StatusInternalServerError},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			m, in, dir, env := collaborationSourceCLIFixture(t)
			// Settle the fixture's source actors before checking file immutability;
			// their background response to the original message is unrelated I/O.
			m.mu.Lock()
			source, _ := m.runtimeServiceLocked(in.Source)
			m.mu.Unlock()
			snapshot, err := source.store.LoadRoom()
			if err != nil {
				t.Fatal(err)
			}
			settleCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			for _, member := range snapshot.Members {
				if _, err := source.control(settleCtx, apiRequest{AgentID: member.AgentID, MembershipID: member.MembershipID}, "pause"); err != nil {
					t.Fatal(err)
				}
				id := MemberIdentity{RoomIdentity: in.Source, AgentID: member.AgentID, MembershipID: member.MembershipID}
				waitMember(t, settleCtx, source.target(member.MembershipID), id, func(s MemberStatus) bool { return s.Paused && !s.Active })
			}
			mode := tc.mode
			if mode == "missing-branch" {
				data, err := os.ReadFile(filepath.Join(dir, "scn"))
				if err != nil {
					t.Fatal(err)
				}
				data = bytes.ReplaceAll(data, []byte("'name':'main'"), []byte("'name':'other'"))
				if err := os.WriteFile(filepath.Join(dir, "scn"), data, 0700); err != nil {
					t.Fatal(err)
				}
				mode = "ok"
			}

			if err := os.WriteFile(filepath.Join(dir, "mode"), []byte(mode), 0600); err != nil {
				t.Fatal(err)
			}
			roots := []string{filepath.Join(m.store.dir, "rooms.json"), m.roomDir(in.Source.RoomID)}
			before := launchStatusFiles(t, roots...)
			m.mu.Lock()
			rooms, runtimes := len(m.index.Rooms), len(m.runtimes)
			m.mu.Unlock()
			input := in.collaborationSelection
			input.Source = RoomIdentity{}
			input.TeamID, input.LeadRole, input.WorkerRoles = "", "", nil
			body := launchImmediateSelection(t, input)
			var out bytes.Buffer
			if err := runCollaborationCLI(t.Context(), []string{"plan"}, bytes.NewReader(body), &out, io.Discard, env); err != nil {
				t.Fatal(err, out.String())
			}
			var plan struct {
				Tasks         []collaborationTaskView          `json:"tasks"`
				TaskReadiness string                           `json:"task_readiness"`
				Repository    collaborationRepositoryReadiness `json:"repository_readiness"`
			}
			if err := json.Unmarshal(out.Bytes(), &plan); err != nil || len(plan.Tasks) == 0 || plan.TaskReadiness != "ready" {
				t.Fatal(err, out.String())
			}
			if tc.reason == "" {
				if plan.Repository.Status != "ready" || plan.Repository.Branch != "main" || plan.Repository.Changeset != "c1"+strings.Repeat("a", 64) || plan.Repository.ObservedAt.IsZero() || plan.Repository.Blocker != nil {
					t.Fatal(out.String())
				}
			} else {
				if plan.Repository.Status != "blocked" || plan.Repository.Blocker == nil || plan.Repository.Blocker.Reason != tc.reason || strings.Contains(out.String(), "PRIVATE") {
					t.Fatal(out.String())
				}
				q := collaborationConversationRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: env("TEAMX_SERVICE_EPOCH")}, Caller: Caller{Author: Author{Kind: "agent", ID: env("TEAMX_AGENT_ID")}, MembershipID: env("TEAMX_MEMBERSHIP_ID")}, OperationID: "blocked-launch", Input: input, StartImmediately: true}
				raw, _ := json.Marshal(q)
				w := accessRequest(m.config.access.wrap(m), http.MethodPost, "/v1/collaboration/launch", env("TEAMX_EXECUTION_TOKEN"), "", string(raw), nil)
				var failure apiError
				if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Reason != tc.reason || failure.Outcome != "not_applied" || failure.Launch == nil || failure.Launch.FailedStage != "repository_preflight" || failure.Launch.Room != nil || strings.Contains(w.Body.String(), "PRIVATE") {
					t.Fatal(w.Code, w.Body.String())
				}
			}
			if after := launchStatusFiles(t, roots...); !reflect.DeepEqual(before, after) {
				for path, data := range after {
					if before[path] != data {
						t.Errorf("preflight changed file %s", path)
					}
				}
				t.Fatal("preflight changed source or catalog files")
			}
			m.mu.Lock()
			if len(m.index.Rooms) != rooms || len(m.runtimes) != runtimes || len(m.index.WorkspaceOperations) != 0 || m.platformCalls.Len() != 0 {
				t.Fatal("preflight created state or leaked a Call")
			}
			m.mu.Unlock()
			if _, err := os.Stat(filepath.Join(dir, "clones")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("preflight cloned", err)
			}
			data, _ := os.ReadFile(filepath.Join(dir, "calls"))
			if strings.Contains(string(data), "claim") {
				t.Fatal("preflight acquired a claim")
			}
		})
	}
}

func TestCollaborationLaunchRechecksRepositoryAfterPreflight(t *testing.T) {
	for _, change := range []string{"repository", "account"} {
		t.Run(change, func(t *testing.T) {
			m, in, dir, env := collaborationSourceCLIFixture(t)
			checks := 0
			replaceReferenceApplication(t, m, "scion", func(d *platforms.Definition) {
				verify := d.Workspace.Verify
				d.Workspace.Verify = func(ctx context.Context, host platforms.WorkspaceHost, q platforms.WorkspaceRequest) (platforms.WorkspaceVerification, error) {
					checks++
					facts, err := verify(ctx, host, q)
					if checks == 1 && err == nil {
						if q.Owner != in.Source {
							t.Error("preflight used a target or temporary Room")
						}
						if change == "repository" {
							if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("empty"), 0600); err != nil {
								t.Fatal(err)
							}
						} else {
							scionWriteCredential(t, m, host.Account.CLIProfile.Profile, "bob")
						}
					}
					return facts, err
				}
			})
			input := in.collaborationSelection
			input.Source = RoomIdentity{}
			input.TeamID, input.LeadRole, input.WorkerRoles = "", "", nil
			body := launchImmediateSelection(t, input)
			var out bytes.Buffer
			err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "changed-after-preflight"}, bytes.NewReader(body), &out, io.Discard, env)
			if err == nil || !strings.Contains(err.Error(), "outcome=partial") || !strings.Contains(err.Error(), `"failed_stage":"workspace_verification"`) || checks != 2 {
				t.Fatal(err, checks)
			}
			v := launchStatusCLI(t, env, "--id", "changed-after-preflight")
			if v.Room == nil || v.Status != "workspace_not_reserved" || v.Workspace != nil {
				t.Fatal(v)
			}
			if _, err := os.Stat(filepath.Join(dir, "clones")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("clone started", err)
			}
			m.mu.Lock()
			if len(m.index.WorkspaceOperations) != 0 || m.platformCalls.Len() != 0 {
				t.Fatal("failed verification reserved Workspace or leaked Call")
			}
			m.mu.Unlock()
		})
	}
}

func TestCollaborationRepositoryPreflightCancellation(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancelled", true: "timeout"}[deadline], func(t *testing.T) {
			m, in, _, _ := collaborationSourceCLIFixture(t)
			entered := make(chan struct{})
			replaceReferenceApplication(t, m, "scion", func(d *platforms.Definition) {
				d.Workspace.Verify = func(ctx context.Context, h platforms.WorkspaceHost, q platforms.WorkspaceRequest) (platforms.WorkspaceVerification, error) {
					if _, ok := ctx.Deadline(); !ok {
						t.Error("verification is unbounded")
					}
					if !m.mu.TryLock() {
						t.Error("verification holds manager lock")
					} else {
						m.mu.Unlock()
					}
					close(entered)
					<-ctx.Done()
					return platforms.WorkspaceVerification{}, ctx.Err()
				}
			})
			ctx, cancel := context.WithCancel(t.Context())
			reason, cause := "repository_read_cancelled", context.Canceled
			if deadline {
				ctx, cancel = context.WithTimeout(t.Context(), 100*time.Millisecond)
				reason, cause = "repository_read_timeout", context.DeadlineExceeded
			}
			defer cancel()
			if !deadline {
				go func() { <-entered; cancel() }()
			}
			v, _, err := m.collaborationRepositoryPreflight(ctx, in.Source, in.Root, in.PlatformID, in.PlatformVersion)
			if !errors.Is(err, cause) || v.Status != "blocked" || v.Blocker.Reason != reason {
				t.Fatal(v, err)
			}
		})
	}
}

func TestCollaborationLaunchPreflightRetryAfterExplicitBaseline(t *testing.T) {
	m, in, dir, env := collaborationSourceCLIFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("empty"), 0600); err != nil {
		t.Fatal(err)
	}
	input := in.collaborationSelection
	input.Source = RoomIdentity{}
	input.TeamID, input.LeadRole, input.WorkerRoles = "", "", nil
	body := launchImmediateSelection(t, input)
	var out bytes.Buffer
	args := []string{"launch", "--id", "original-preflight-launch"}
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), &out, io.Discard, env); err == nil || !strings.Contains(err.Error(), "outcome=not_applied") {
		t.Fatal(err)
	}
	out.Reset()
	if err := runCollaborationCLI(t.Context(), []string{"launch-status", "--source-seq", fmt.Sprint(in.SourceSeq)}, nil, &out, io.Discard, env); err != nil {
		t.Fatal(err)
	}
	var matches collaborationLaunchMatches
	if err := json.Unmarshal(out.Bytes(), &matches); err != nil || len(matches.Launches) != 0 {
		t.Fatal(err, out.String())
	}
	// This is a separate, explicit test setup action. Product code never creates
	// a baseline. The identical original ID/input can now be accepted normally.
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), &out, io.Discard, env); err != nil {
		t.Fatal(err, out.String())
	}
	v := launchStatusCLI(t, env, "--id", "original-preflight-launch")
	if v.Room == nil || v.Status != "dispatch_enabled" {
		t.Fatal(v)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rooms, operations := 0, 0
	for _, e := range m.index.Rooms {
		if e.CreateID == "original-preflight-launch" {
			rooms++
		}
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomIdentity == v.Room.RoomIdentity {
			operations++
		}
	}
	if rooms != 1 || operations != 1 {
		t.Fatal("retry duplicated state", rooms, operations)
	}
}

func TestCollaborationRepositoryPreflightNativeCancellationSettlesCall(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancelled", true: "timeout"}[deadline], func(t *testing.T) {
			m, in, dir := collaborationMembersFixture(t)
			bin := filepath.Join(dir, "scn")
			data, err := os.ReadFile(bin)
			if err != nil {
				t.Fatal(err)
			}
			data = bytes.Replace(data, []byte("if args[-2:]==['branch','ls']:\n"), []byte("if args[-2:]==['branch','ls']:\n open(root+'/preflight-started','w').write('started');time.sleep(60)\n"), 1)
			if err := os.WriteFile(bin, data, 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			type result struct {
				readiness collaborationRepositoryReadiness
				err       error
			}
			done := make(chan result, 1)
			go func() {
				useCtx := ctx
				if deadline {
					var stop context.CancelFunc
					useCtx, stop = context.WithTimeout(ctx, time.Second)
					defer stop()
				}
				v, _, err := m.collaborationRepositoryPreflight(useCtx, in.Source, in.Root, in.PlatformID, in.PlatformVersion)
				done <- result{v, err}
			}()
			// Observe the actual repository-read child before cancelling it.
			waitCtx, stop := context.WithTimeout(t.Context(), 5*time.Second)
			defer stop()
			for {
				if _, err := os.Stat(filepath.Join(dir, "preflight-started")); err == nil {
					break
				}
				select {
				case got := <-done:
					t.Fatal("native read did not start", got.err)
				case <-waitCtx.Done():
					t.Fatal("native read did not start")
				case <-time.After(5 * time.Millisecond):
				}
			}
			if !deadline {
				cancel()
			}
			select {
			case got := <-done:
				reason, cause := "repository_read_cancelled", context.Canceled
				if deadline {
					reason, cause = "repository_read_timeout", context.DeadlineExceeded
				}
				if !errors.Is(got.err, cause) || got.readiness.Blocker == nil || got.readiness.Blocker.Reason != reason {
					t.Fatal(got.readiness, got.err)
				}
			case <-waitCtx.Done():
				t.Fatal("native preflight did not settle")
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.platformCalls.Len() != 0 || len(m.index.WorkspaceOperations) != 0 {
				t.Fatal("native cancellation retained execution")
			}
		})
	}
}

func TestCollaborationRepositoryPreflightSanitizesUnexpectedFailure(t *testing.T) {
	m, in, _ := collaborationMembersFixture(t)
	replaceReferenceApplication(t, m, "scion", func(d *platforms.Definition) {
		d.Workspace.Verify = func(context.Context, platforms.WorkspaceHost, platforms.WorkspaceRequest) (platforms.WorkspaceVerification, error) {
			return platforms.WorkspaceVerification{}, fmt.Errorf("PRIVATE_LOCAL_PATH_AND_NATIVE_SECRET: %w", os.ErrPermission)
		}
	})
	v, _, err := m.collaborationRepositoryPreflight(t.Context(), in.Source, in.Root, in.PlatformID, in.PlatformVersion)
	if !errors.Is(err, os.ErrPermission) || v.Blocker == nil || v.Blocker.Reason != "repository_read_failed" || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatal(v, err)
	}
	w := httptest.NewRecorder()
	writeAPIError(w, err)
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "PRIVATE") || !strings.Contains(w.Body.String(), "repository_read_failed") {
		t.Fatal(w.Code, w.Body.String())
	}
}
