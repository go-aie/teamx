//go:build e2e

package scion

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	native "github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
	"golang.org/x/net/http2"
)

// The TLS bridge is fixture-only. Product instance/credential checks retain
// HTTPS; all backends, subjects, repositories and restart control are disposable.
func TestRetainedClaimManagedAdapterRealHub(t *testing.T) {
	path := os.Getenv("TEAMX_SCION_TEST_ISOLATED_CONFIG")
	if path == "" {
		t.Skip("explicit isolated official Core/Hub fixture required")
	}
	var config struct{ Core, Hub, Credentials, CLI, Subject, Root, Proto string }
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &config) != nil || config.Subject != "probe-author" {
		t.Fatal("invalid fixture configuration")
	}
	for _, address := range []string{config.Core, config.Hub} {
		u, e := url.Parse(address)
		if e != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" {
			t.Fatal("disposable loopback backend required")
		}
	}
	core, _ := url.Parse(config.Core)
	hub, _ := url.Parse(config.Hub)
	backend := &http2.Transport{AllowHTTP: true, DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	defer backend.CloseIdleConnections()
	proxy := httputil.NewSingleHostReverseProxy(core)
	proxy.Transport = backend
	proxy.Director = func(r *http.Request) {
		target := core
		if strings.HasPrefix(r.URL.Path, "/api/v1/") || strings.HasPrefix(r.URL.Path, "/scion.hub.") {
			target = hub
		}
		r.URL.Scheme, r.URL.Host, r.Host = target.Scheme, target.Host, target.Host
	}
	server := httptest.NewUnstartedServer(proxy)
	certificate, caPEM := retainedFixtureTLS(t)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12}
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	origin := server.URL
	private := t.TempDir()
	ca := filepath.Join(private, "ca.pem")
	if os.WriteFile(ca, caPEM, 0600) != nil {
		t.Fatal("fixture CA write")
	}
	var credentials map[string]string
	b, err = os.ReadFile(config.Credentials)
	if err != nil || json.Unmarshal(b, &credentials) != nil || credentials[config.Core] == "" {
		t.Fatal("fixture credential unavailable")
	}
	credential := filepath.Join(private, "credential.json")
	b, _ = json.Marshal(map[string]string{origin: credentials[config.Core]})
	if os.WriteFile(credential, b, 0600) != nil {
		t.Fatal("private credential write")
	}
	execution := native.Definition(config.CLI)
	execution.ProcessEnvironment = []string{"PATH=" + os.Getenv("PATH")}
	execution.Environment["SCION_TLS_CA_FILE"] = "fixture_ca"
	values := native.Values(origin, credential)
	values["fixture_ca"] = ca
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)
	output := filepath.Join(config.Root, "adapter-evidence-"+stamp)
	if os.Mkdir(output, 0700) != nil {
		t.Fatal("fresh evidence directory required")
	}
	record := func(label string, v any) {
		data, e := json.MarshalIndent(v, "", "  ")
		if e != nil || os.WriteFile(filepath.Join(output, label+".json"), data, 0600) != nil {
			t.Fatal("evidence write failed")
		}
	}
	sequence := 0
	execute := func(ctx context.Context, args ...string) ([]byte, error) {
		var out, diagnostic bytes.Buffer
		status := (tool.Process{Definition: execution, Values: values, Output: &out, Error: &diagnostic}).Run(ctx, args)
		data := append([]byte(nil), out.Bytes()...)
		var redacted any
		if json.Unmarshal(data, &redacted) == nil {
			if m, ok := redacted.(map[string]any); ok {
				if _, ok := m["token"]; ok {
					m["token"] = "[REDACTED]"
				}
			}
		} else {
			redacted = out.String()
		}
		sequence++
		record(fmtCodeSequence(sequence), map[string]any{"args": args, "exit": status, "stdout": redacted, "stderr": diagnostic.String()})
		if status != 0 {
			return nil, errors.New("native command failed; inspect private evidence")
		}
		return data, nil
	}
	run := func(args ...string) []byte {
		t.Helper()
		b, e := execute(t.Context(), args...)
		if e != nil {
			t.Fatal(e, args)
		}
		return b
	}
	account := registry.Account{PlatformID: strings.Repeat("a", 32), PlatformVersion: 1, URL: origin, Identity: platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "scion", Instance: origin}, ID: platform.ExternalID{Namespace: "scion:subject", Value: config.Subject}}}
	account.CLIProfile = &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("b", 32), CLIVersion: native.CLIVersion, Executable: config.CLI}
	var loseLand, loseClose bool
	var lands, closes int
	transport := taskAdapterTransport(func(r *http.Request) (*http.Response, error) {
		response, e := server.Client().Transport.RoundTrip(r)
		if e != nil {
			return nil, e
		}
		if r.Method == "PATCH" || strings.HasSuffix(r.URL.Path, "/land") {
			data, e := io.ReadAll(response.Body)
			response.Body.Close()
			if e != nil {
				return nil, e
			}
			if r.Method == "PATCH" {
				closes++
			} else {
				lands++
			}
			record(fmtCodeSequence(10000+lands+closes), map[string]any{"path": r.URL.Path, "status": response.StatusCode, "body": string(data)})
			if response.StatusCode == 200 && ((r.Method == "PATCH" && loseClose) || (r.Method != "PATCH" && loseLand)) {
				loseClose, loseLand = false, false
				return nil, errors.New("injected response loss after native success")
			}
			response.Body = io.NopCloser(bytes.NewReader(data))
		}
		return response, nil
	})
	access := platforms.SelectionAccess{Account: account, Execute: execute, WithPrepared: func(ctx context.Context, use func(context.Context, platforms.PreparedAccount) error) error {
		return use(ctx, platforms.PreparedAccount{Values: values, Transport: transport})
	}}
	repo := "probe/managed-" + stamp
	run("--json", "repo", "create", repo)
	command := func(args ...string) []byte { return run(append([]string{"--json", "--repo", repo}, args...)...) }
	var branch struct {
		Branches []struct{ Name, Changeset string }
	}
	if json.Unmarshal(command("branch", "ls"), &branch) != nil || len(branch.Branches) != 1 {
		t.Fatal("fixture baseline unavailable")
	}
	base := branch.Branches[0].Changeset
	r := codeapi.RepositoryRef{Provider: "scion", Instance: origin, RepositoryID: repo}
	ar := codeapi.AccessRef{PlatformID: account.PlatformID, PlatformVersion: 1, SpaceID: "fixture"}
	bindings := codeapi.Bindings{Task: codeapi.TaskBinding{Provider: "scion", Instance: origin, Scope: repo, Access: ar}, Repository: codeapi.RepositoryBinding{Repository: r, Access: ar, Kind: "scion"}, Review: codeapi.ReviewBinding{Provider: "scion", Instance: origin, Scope: repo, Access: ar, Repository: r}}
	for _, mode := range []string{"normal", "handoff-responsibility-ended", "heartbeat-response-lost", "review-response-lost", "review-confirmation-read-lost", "land-response-lost", "queued-response-lost", "close-response-lost", "close-save-lost"} {
		t.Run(mode, func(t *testing.T) {
			run := func(args ...string) []byte {
				t.Helper()
				b, e := execute(t.Context(), args...)
				if e != nil {
					t.Fatal(e, args)
				}
				return b
			}
			command := func(args ...string) []byte { return run(append([]string{"--json", "--repo", repo}, args...)...) }
			target := "epic-" + mode
			command("branch", "create", target, base)
			if mode == "queued-response-lost" {
				command("repo", "protect", repo, target, "--gate", "--gate-timeout", "300")
			}
			work := filepath.Join(private, mode)
			run("clone", origin+"/"+repo, work, "--ref", target)
			run("-C", work, "switch", "-c", "tasks/"+mode, "--base", base)
			if os.WriteFile(filepath.Join(work, "proof.txt"), []byte(mode+"\n"), 0600) != nil {
				t.Fatal("author fixture")
			}
			run("-C", work, "add", "proof.txt")
			run("-C", work, "commit", "-m", mode)
			run("-C", work, "push")
			var history struct{ Entries []struct{ ID string } }
			if json.Unmarshal(run("-C", work, "--json", "log", "-n", "1"), &history) != nil || len(history.Entries) != 1 {
				t.Fatal("author version")
			}
			head := history.Entries[0].ID
			var issue native.TaskIssue
			if json.Unmarshal(command("issue", "create", mode, "--kind", "task", "--body", "Isolated adapter acceptance", "--idempotency-key", "managed-"+mode), &issue) != nil || issue.Number == 0 {
				t.Fatal("task fixture")
			}
			task := taskapi.TaskRef{Provider: "scion", Instance: origin, Scope: repo, NativeID: strconv.FormatInt(issue.Number, 10)}
			store := &codeClaimDisk{dir: t.TempDir()}
			authorityAccess := access
			heartbeats := 0
			loseHeartbeat := mode == "heartbeat-response-lost"
			authorityAccess.Execute = func(ctx context.Context, args ...string) ([]byte, error) {
				heartbeat := len(args) > 5 && args[3] == "issue" && args[4] == "claim" && args[5] == "heartbeat"
				if heartbeat {
					heartbeats++
				}
				data, err := access.Execute(ctx, args...)
				if heartbeat && err == nil && loseHeartbeat {
					loseHeartbeat = false
					return nil, taskapi.ErrOutcomeUnknown
				}
				return data, err
			}
			newAuthority := func() taskapi.Authority {
				t.Helper()
				a, e := taskSource().Authority(authorityAccess, task, store)
				if e != nil {
					t.Fatal(e)
				}
				return a
			}
			authority := newAuthority()
			grant, e := authority.Acquire(t.Context(), taskapi.AcquireRequest{Task: task, RequestID: taskapi.RequestID("claim-" + mode), AgentLabel: "isolated original author"})
			if e != nil || !grant.Allows(taskapi.EditCode, time.Now()) {
				t.Fatal("original authority", e)
			}
			claim := grant.ClaimRef
			if mode == "heartbeat-response-lost" {
				_, err := authority.Maintain(t.Context(), taskapi.RenewRequest{Task: task, ClaimRef: claim, RequestID: "original-heartbeat", Checkpoint: taskapi.Checkpoint{Stage: "impl", Progress: "Actual native heartbeat response is discarded"}})
				var failure *codeapi.OperationError
				if !errors.Is(err, taskapi.ErrOutcomeUnknown) || !errors.As(err, &failure) || failure.Stage != "heartbeat" || heartbeats != 1 {
					t.Fatal("heartbeat injection did not retain original uncertain write", err, heartbeats)
				}
				observed, err := newAuthority().Observe(t.Context(), taskapi.InspectRequest{Task: task, ClaimRef: claim})
				if err != nil || observed.ClaimRef != claim || !observed.Allows(taskapi.EditCode, time.Now()) || heartbeats != 1 {
					t.Fatal("read-only original claim reconciliation failed", err, heartbeats)
				}
				record(mode+"-maintenance-recovered", map[string]any{"heartbeat_calls": heartbeats, "responsibility": observed.Responsibility, "same_private_claim": observed.ClaimRef == claim})
			}
			reviewAccess := access
			reviewCreates := 0
			confirmationReads := 0
			loseReview := mode == "review-response-lost"
			reviewAccess.Execute = func(ctx context.Context, args ...string) ([]byte, error) {
				create := false
				for i := 0; i+1 < len(args); i++ {
					create = create || args[i] == "review" && args[i+1] == "create"
				}
				if create {
					reviewCreates++
				}
				data, err := access.Execute(ctx, args...)
				if mode == "review-confirmation-read-lost" && len(args) > 4 && args[3] == "review" && args[4] == "op-status" {
					confirmationReads++
					if err == nil && confirmationReads < 3 {
						return nil, codeapi.ErrUnavailable
					}
				}
				if create && err == nil && loseReview {
					loseReview = false
					return nil, codeapi.ErrOutcomeUnknown
				}
				return data, err
			}
			reviews, e := codeReviewSource().Bind(reviewAccess, bindings, task, claim, store)
			if e != nil {
				t.Fatal(e)
			}
			publication := codeapi.Publication{RequestID: "publish-" + mode, Head: codeapi.BranchHead{Branch: codeapi.BranchRef{Repository: r, Name: "tasks/" + mode}, Version: codeapi.VersionRef{Repository: r, ID: head}}, ObservedAt: time.Now().UTC()}
			write := codeapi.ReviewWrite{RequestID: "review-" + mode, Publication: publication, Target: codeapi.BranchRef{Repository: r, Name: target}, Title: mode, Body: "Isolated synthetic review"}
			snapshot, e := reviews.Create(t.Context(), write)
			if mode == "review-confirmation-read-lost" && (e != nil || reviewCreates != 1 || confirmationReads != 3) {
				t.Fatal("confirmation must recover through reads of the original request", e, reviewCreates, confirmationReads)
			}
			if mode == "review-response-lost" {
				if !errors.Is(e, codeapi.ErrOutcomeUnknown) || loseReview || reviewCreates != 1 {
					t.Fatal("Review loss injection did not preserve unknown", e)
				}
				reviews, e = codeReviewSource().Bind(reviewAccess, bindings, task, claim, store)
				if e != nil {
					t.Fatal(e)
				}
				snapshot, e = reviews.InspectWrite(t.Context(), write)
				if e != nil || reviewCreates != 1 {
					t.Fatal("original Review was not recovered read-only", e)
				}
			}
			if e != nil {
				t.Fatal("review creation", e)
			}
			transition := taskapi.AuthorityTransition{Task: task, ClaimRef: claim, RequestID: "handoff-" + taskapi.RequestID(mode), Action: taskapi.EnterReview, Review: &snapshot}
			grant, e = authority.Transition(t.Context(), transition)
			if e != nil || grant.Allows(taskapi.EditCode, time.Now()) || !grant.Allows(taskapi.MergeReview, time.Now()) {
				t.Fatal("handoff admission", e)
			}
			if mode == "handoff-responsibility-ended" {
				if _, e := authority.Transition(t.Context(), taskapi.AuthorityTransition{Task: task, ClaimRef: claim, RequestID: "release-after-handoff", Action: taskapi.ReleaseResponsibility}); e != nil {
					t.Fatal(e)
				}
				authority = newAuthority()
				before := sequence
				g, e := authority.InspectTransition(t.Context(), transition)
				if e != nil || g.Responsibility != taskapi.ResponsibilityEnded || g.Allows(taskapi.MergeReview, time.Now()) || sequence != before {
					t.Fatal("exact handoff receipt lost with authority, or inspection wrote", g, e)
				}
				record("result-"+mode, map[string]any{"transition_confirmed": true, "responsibility": g.Responsibility, "native_write_calls_during_inspection": sequence - before})
				return
			}
			// Formal rework keeps the original run, fence and Review.
			if mode == "normal" {
				q := transition
				q.Action, q.RequestID = taskapi.ResumeEditing, "rework-normal"
				if g, e := authority.Transition(t.Context(), q); e != nil || !g.Allows(taskapi.EditCode, time.Now()) {
					t.Fatal("original rework", e)
				}
				q.Action, q.RequestID = taskapi.EnterReview, "handoff-normal-again"
				if _, e := authority.Transition(t.Context(), q); e != nil {
					t.Fatal(e)
				}
			}
			// A local code checkpoint must not become a native claim prerequisite.
			if g, e := authority.Maintain(t.Context(), taskapi.RenewRequest{Task: task, ClaimRef: claim, Checkpoint: taskapi.Checkpoint{Stage: "impl", Progress: "Local work before the next publication", Branch: "local/unpublished", Commit: "c1" + strings.Repeat("d", 64)}}); e != nil || !g.Allows(taskapi.MergeReview, time.Now()) {
				t.Fatal("retained review renewal", e)
			}
			// Native gates are independently satisfied by this synthetic repo's policy.
			observed, e := reviews.Read(t.Context(), snapshot.Review)
			if e != nil || !observed.MergeAllowed {
				t.Fatal("native readiness", observed.BlockReason, e)
			}
			q := codeapi.MergeRequest{RequestID: "merge-" + mode, Expected: observed.Snapshot, Strategy: codeapi.MergeCommit}
			beforeLands := lands
			loseLand = mode == "land-response-lost" || mode == "queued-response-lost"
			merged, e := reviews.Merge(t.Context(), q)
			if loseLand {
				t.Fatal("loss injection did not fire")
			}
			if mode == "land-response-lost" || mode == "queued-response-lost" {
				if e == nil {
					t.Fatal("lost land response treated as immediate success")
				}
				reviews, e = managedReviews(access, bindings, task, claim, store)
				if e != nil {
					t.Fatal(e)
				}
				merged, e = reviews.InspectMerge(t.Context(), q)
			}
			if mode == "queued-response-lost" {
				if e != nil || merged.State != codeapi.MergePending {
					t.Fatal("queued intent not pending", merged.State, e)
				}
				var detail struct {
					Candidate *struct {
						RequestID string `json:"request_id"`
						Candidate *struct{ ID, Target string }
					} `json:"candidate_verification"`
				}
				deadline := time.Now().Add(40 * time.Second)
				for {
					if json.Unmarshal(command("review", "show", snapshot.Review.NativeID), &detail) == nil && detail.Candidate != nil && detail.Candidate.Candidate != nil {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("original candidate unavailable")
					}
					time.Sleep(100 * time.Millisecond)
				}
				originalCoreID := detail.Candidate.RequestID
				generation := 0
				if data, err := os.ReadFile(filepath.Join(config.Root, "generation")); err == nil {
					generation, err = strconv.Atoi(string(data))
					if err != nil {
						t.Fatal(err)
					}
				}
				if os.WriteFile(filepath.Join(config.Root, "restart"), []byte("both"), 0600) != nil {
					t.Fatal("fixture restart request")
				}
				for {
					data, err := os.ReadFile(filepath.Join(config.Root, "generation"))
					if err == nil && string(data) == strconv.Itoa(generation+1) {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("fixture restart not settled")
					}
					time.Sleep(100 * time.Millisecond)
				}
				// Retry reads only while the freshly started Hub becomes available.
				for {
					data, err := execute(t.Context(), "--json", "--repo", repo, "review", "show", snapshot.Review.NativeID)
					if err == nil && json.Unmarshal(data, &detail) == nil && detail.Candidate != nil && detail.Candidate.Candidate != nil {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("restarted original candidate unavailable")
					}
					time.Sleep(100 * time.Millisecond)
				}
				if originalCoreID == "" || detail.Candidate.RequestID != originalCoreID || detail.Candidate.Candidate.Target != target {
					t.Fatal("queue identity changed across restart")
				}
				payload, _ := json.Marshal(map[string]any{"repo": repo, "candidate": detail.Candidate.Candidate.ID, "pass": true, "message": "Synthetic independent verification"})
				u, _ := url.Parse(config.Core)
				rpc := exec.CommandContext(t.Context(), "grpcurl", "-plaintext", "-import-path", config.Proto, "-proto", "scion/v1/land.proto", "-expand-headers", "-H", "Authorization: Bearer ${TEAMX_SCION_GATE_TOKEN}", "-d", string(payload), u.Host, "scion.v1.LandService/ReportGate")
				rpc.Env = append(os.Environ(), "TEAMX_SCION_GATE_TOKEN="+credentials[config.Core])
				if _, err := rpc.Output(); err != nil {
					t.Fatal("native gate verdict failed")
				}
				reviews, e = codeReviewSource().Bind(access, bindings, task, claim, store)
				if e != nil {
					t.Fatal(e)
				}
				for {
					merged, e = reviews.InspectMerge(t.Context(), q)
					if e == nil && merged.State == codeapi.MergeApplied {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("original queued outcome not recovered", e)
					}
					time.Sleep(100 * time.Millisecond)
				}
			}
			if e != nil || merged.State != codeapi.MergeApplied || merged.Result == nil || merged.TargetBefore.ID != base || merged.AuthorHead.ID != head || lands != beforeLands+1 {
				t.Fatal("original restricted merge", merged.State, e)
			}
			if _, e := reviews.Merge(t.Context(), q); e != nil || lands != beforeLands+1 {
				t.Fatal("merge replayed", e)
			}
			// Independently materialize the actual result before fenced completion.
			verify := filepath.Join(private, "verify-"+mode)
			run("clone", origin+"/"+repo, verify, "--ref", target)
			if json.Unmarshal(run("-C", verify, "--json", "log", "-n", "1"), &history) != nil || len(history.Entries) != 1 || history.Entries[0].ID != merged.Result.ID {
				t.Fatal("independent clone differs from actual merge result")
			}
			content, e := os.ReadFile(filepath.Join(verify, "proof.txt"))
			if e != nil || string(content) != mode+"\n" {
				t.Fatal("actual result failed independent verification")
			}
			if g, e := authority.Observe(t.Context(), taskapi.InspectRequest{Task: task, ClaimRef: claim}); e != nil || !g.Allows(taskapi.MergeReview, time.Now()) {
				t.Fatal("land changed original responsibility", e)
			}
			finish := taskapi.CompletionRequest{Task: task, ClaimRef: claim, RequestID: "finish-" + taskapi.RequestID(mode), Merge: merged}
			loseClose = mode == "close-response-lost"
			store.failAck = mode == "close-save-lost"
			beforeCloses := closes
			var completed taskapi.CompletionObservation
			if mode == "normal" {
				completed = retainedRunnerFinish(t, access, bindings, authority, reviews, finish, q, publication, snapshot, work, base, output)
				e = nil
			} else {
				completed, e = authority.Complete(t.Context(), finish)
			}
			restored := newAuthority()
			if mode == "close-response-lost" || mode == "close-save-lost" {
				if e == nil {
					t.Fatal("unproven close was completed")
				}
				store.failAck = false
				if _, e := restored.InspectCompletion(t.Context(), finish); e == nil {
					t.Fatal("unknown close recovered from current completed only")
				}
				if _, e := restored.Complete(t.Context(), finish); e == nil {
					t.Fatal("unknown close was replayed")
				}
			} else {
				if e != nil || completed.Fact.State != taskapi.Completed {
					t.Fatal("original fenced completion", e)
				}
				if _, e := restored.InspectCompletion(t.Context(), finish); e != nil {
					t.Fatal("saved success not restorable", e)
				}
				if _, e := restored.Complete(t.Context(), finish); e != nil {
					t.Fatal("success replay", e)
				}
				command("issue", "reopen", task.NativeID)
				command("issue", "close", task.NativeID)
				if _, e := restored.InspectCompletion(t.Context(), finish); e == nil {
					t.Fatal("external reopen/reclose accepted old success")
				}
			}
			if closes != beforeCloses+1 {
				t.Fatal("close replayed")
			}
			record("result-"+mode, map[string]any{"merge": merged, "completion_confirmed": mode != "close-response-lost" && mode != "close-save-lost", "review_create_calls": reviewCreates, "land_calls": lands - beforeLands, "close_calls": closes - beforeCloses})
		})
	}
}

func fmtCodeSequence(n int) string { return "operation-" + strconv.Itoa(n) }

// Component continuation from the actual native step receipts above. The
// original public Runner owns result acceptance, FinishReceipt, fenced close,
// durable success, local retirement and the dependency gate. It does not
// exercise UI/CLI launch or a real model (P3.8b/P4).
func retainedRunnerFinish(t *testing.T, access platforms.SelectionAccess, bindings codeapi.Bindings, authority taskapi.Authority, reviews codeapi.Reviews, finish taskapi.CompletionRequest, merge codeapi.MergeRequest, publication codeapi.Publication, snapshot codeapi.ReviewSnapshot, work, base, output string) taskapi.CompletionObservation {
	t.Helper()
	now := time.Now().UTC()
	room := identity.RoomIdentity{RoomID: "isolated-component", RoomInstance: "retained-claim"}
	lead := identity.MemberIdentity{RoomIdentity: room, AgentID: "lead", MembershipID: "lead-member"}
	worker := identity.MemberIdentity{RoomIdentity: room, AgentID: "author", MembershipID: "original-author-member"}
	assignment := collaboration.Assignment{ID: "normal", Task: finish.Task, Worker: worker, PrepareID: "original-member", Phase: "prepared"}
	// This continuation restores the original v1 strict execution and action
	// receipts. Keep its legacy outer formats rather than silently upgrading it.
	p := &collaboration.CodePolicy{Version: 1, Bindings: bindings, Target: snapshot.Target.Branch, Epic: codeapi.BranchRef{Repository: snapshot.Head.Repository, Name: "unused-epic"}, TaskBranchPrefix: "tasks/", Strategy: codeapi.MergeCommit, Authorization: collaboration.CodeAuthorization{Source: room, SourceSeq: 1, HumanID: access.Account.Identity.ID.Value, CreateEpic: true, MergeEpic: true, MergeFinal: true}}
	d := collaboration.Definition{Version: 2, CodePolicy: p, ID: "isolated-native-continuation", Source: room, SourceSeq: 1, Root: finish.Task, Integration: finish.Task, Tasks: []taskapi.TaskRef{finish.Task}, Lead: lead, MaxParallelWorkers: 1, BranchScope: []string{"tasks/*"}, OperationScope: []string{"code-workflow"}}
	facts, err := taskSource().Facts(access, finish.Task)
	if err != nil {
		t.Fatal(err)
	}
	repository := &scionPreparation{binding: bindings.Repository, run: func(ctx context.Context, _ string, args ...string) ([]byte, error) {
		return access.Execute(ctx, args...)
	}}
	grant, err := authority.Observe(t.Context(), taskapi.InspectRequest{Task: finish.Task, ClaimRef: finish.ClaimRef})
	if err != nil {
		t.Fatal(err)
	}
	bindingID := "isolated-original-account-and-program"
	delivery := &taskapi.Delivery{PublicationID: publication.RequestID, ReviewSnapshot: &snapshot, Base: base, Branch: publication.Head.Branch.Name, Commit: snapshot.Head.ID, ReviewID: snapshot.Review.NativeID, Changes: []string{"proof.txt"}, VerificationRefs: []string{"independent exact result clone"}}
	prepare := codeapi.PrepareRequest{RequestID: "prepare-code-claim-normal", Directory: work, Branch: publication.Head.Branch, Base: codeapi.VersionRef{Repository: snapshot.Head.Repository, ID: base}}
	prepared := codeapi.Preparation{RequestID: prepare.RequestID, Branch: prepare.Branch, Base: prepare.Base, ObservedAt: now}
	reviewWrite := codeapi.ReviewWrite{RequestID: "review-normal", Publication: publication, Target: snapshot.Target.Branch, Title: "normal", Body: "Isolated synthetic review"}
	e := collaboration.Execution{Version: 1, Assignment: assignment, StartID: "claim-normal", Revision: 1, Phase: "awaiting_review", Claim: finish.ClaimRef, Authority: &grant, Baseline: base, LocalSettled: true, ObservedAt: now, UpdatedAt: now, HandoffSeq: 1, DeliveryID: "delivery-normal", DeliveryAt: now, Delivery: delivery,
		FinishReceipts:   map[string]collaboration.FinishReceipt{"handoff-normal-again": {By: "agent:" + lead.AgentID + "/" + lead.MembershipID, Action: taskapi.Submit, DeliveryID: "delivery-normal", NativeStarted: true, Done: true}},
		CodePreparation:  &collaboration.CodePreparation{Assignment: assignment, Bindings: bindings, BindingID: bindingID, Request: prepare, Receipt: &prepared, State: "prepared"},
		CodePublications: []collaboration.CodePublication{{Assignment: assignment, Bindings: bindings, BindingID: bindingID, Request: codeapi.PublishRequest{RequestID: publication.RequestID, Directory: work, Branch: publication.Head.Branch, ExpectedHead: publication.Head.Version}, State: "published", Receipt: &publication}},
		CodeReviews:      []collaboration.CodeReview{{Assignment: assignment, Bindings: bindings, BindingID: bindingID, Input: collaboration.ReviewInput{PublicationID: publication.RequestID, Title: reviewWrite.Title, Body: reviewWrite.Body}, Request: reviewWrite, State: "saved", Snapshot: &snapshot}},
		CodeTransitions:  []collaboration.CodeTransition{{Assignment: assignment, Bindings: bindings, BindingID: bindingID, Claim: finish.ClaimRef, Request: taskapi.AuthorityTransition{Task: finish.Task, ClaimRef: finish.ClaimRef, RequestID: "handoff-normal-again", Action: taskapi.EnterReview, Review: &snapshot}, State: "applied"}},
		CodeMerges:       []collaboration.CodeMerge{{Assignment: assignment, Bindings: bindings, BindingID: bindingID, Request: merge, State: codeapi.MergeApplied, Receipt: &finish.Merge}}}
	path := filepath.Join(output, "runner.json")
	closed := 0
	var durable collaboration.Execution
	host := collaboration.ExecutionHost{SharedFacts: true, Code: &collaboration.CodeServices{Directory: work, BindingID: bindingID, Bindings: bindings, Facts: facts, Authority: authority, Repository: repository, Reviews: reviews, Closure: codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, MergeCommit: true, Merges: &collaboration.MergeCoordinator{}, ManagedWrites: true},
		Save: func(v collaboration.Execution) error {
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			if err = os.WriteFile(path, b, 0600); err == nil {
				durable = v
			}
			return err
		},
		Handoff: func(context.Context, collaboration.Execution) (uint64, error) { return 1, nil }, Start: func(context.Context) error { return errors.New("merged author must never restart") }, Settle: func(context.Context) error { return nil },
		CloseWork: func(context.Context) error {
			if durable.CodeCompletion == nil || durable.CodeCompletion.State != "applied" || durable.CodeCompletion.Receipt == nil {
				return errors.New("local cleanup before persisted native success")
			}
			closed++
			return nil
		}}
	runner, err := collaboration.NewRunner(d, e, facts, nil, nil, host)
	if err != nil {
		t.Fatal("original Runner construction", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := runner.Close(ctx); err != nil {
			t.Error("component owner settlement", err)
		}
	})
	by := "agent:" + lead.AgentID + "/" + lead.MembershipID
	accept := collaboration.AcceptanceInput{DeliveryID: e.DeliveryID, DeliveryDigest: collaboration.DeliveryDigest(finish.Task, delivery), Decision: "accepted", Subject: &codeapi.VerificationSubject{Stage: codeapi.VerifyResult, Snapshot: finish.Merge.Snapshot, Version: *finish.Merge.Result, MergeRequestID: finish.Merge.RequestID}, Checks: []collaboration.AcceptanceCheck{{Commit: finish.Merge.Result.ID, Description: "Independent clone checked exact result proof.txt=normal", Result: "passed", Source: "independent_execution", Executor: by, Evidence: []string{"actual independent clone and exact landed version checked before native close"}, Required: true}}, Summary: "Actual result independently verified"}
	if err := runner.Accept(t.Context(), "result-normal", by, runner.Snapshot().Revision, accept); err != nil {
		t.Fatal("result acceptance", err)
	}
	before := runner.Snapshot()
	child := taskapi.Task{Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &finish.Task, State: taskapi.Completed}}}
	scope, err := facts.ReadScope(t.Context(), taskapi.Scope{Root: finish.Task, Limit: 16})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := collaboration.CompletedCodeDependencies(d, child, scope, []collaboration.Execution{before}); err == nil {
		t.Fatal("merge unlocked dependency before native close/local settlement")
	}
	if err := runner.Finish(t.Context(), string(finish.RequestID), by, taskapi.CloseCompleted, e.DeliveryID, "result-normal"); err != nil {
		t.Fatal("original Runner native finish", err)
	}
	final := runner.Snapshot()
	if !final.BusinessCompleted() || !final.CanArchive() || closed != 1 || final.CodeCompletion == nil || final.CodeCompletion.Receipt == nil || !final.FinishReceipts[string(finish.RequestID)].Done {
		t.Fatal("native close did not settle original owner", final.View())
	}
	scope, err = facts.ReadScope(t.Context(), taskapi.Scope{Root: finish.Task, Limit: 16})
	if err != nil {
		t.Fatal(err)
	}
	if deps, err := collaboration.CompletedCodeDependencies(d, child, scope, []collaboration.Execution{final}); err != nil || len(deps) != 1 || deps[0].Result != *finish.Merge.Result {
		t.Fatal("settled exact result did not unlock dependency", err)
	}
	return *final.CodeCompletion.Receipt
}

func retainedFixtureTLS(t *testing.T) (tls.Certificate, []byte) {
	t.Helper()
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Isolated Scion probe CA"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, e := x509.CreateCertificate(rand.Reader, ca, ca, pub, key)
	if e != nil {
		t.Fatal(e)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "127.0.0.1"}, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, BasicConstraintsValid: true, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, e := x509.CreateCertificate(rand.Reader, leaf, ca, pub, key)
	if e != nil {
		t.Fatal(e)
	}
	return tls.Certificate{Certificate: [][]byte{der, caDER}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
}
