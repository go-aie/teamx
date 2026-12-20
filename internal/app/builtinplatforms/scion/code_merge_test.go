package scion

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	native "github.com/go-aie/teamx/internal/platform/scion"
)

func TestManagedMergeInspectionKeepsOriginalQueuedLifecycle(t *testing.T) {
	for _, mode := range []string{
		"conflict", "conflict-other", "conflict-head", "failed", "landed", "pending",
		"requeued", "reopened", "bounced", "wrong-target", "wrong-core-request",
		"wrong-parent", "swapped", "missing", "extra", "wrong-tip", "short-log", "other-entry", "self-parent",
	} {
		t.Run(mode, func(t *testing.T) {
			f := codeAuthorityTest(t)
			q := codeapi.MergeRequest{RequestID: f.q.Merge.RequestID, Expected: f.q.Merge.Snapshot, Strategy: codeapi.MergeCommit}
			v, err := f.a.load(t.Context(), f.q.Task, f.q.ClaimRef)
			if err != nil {
				t.Fatal(err)
			}
			v.Code.Stage = "review"
			v.Code.Review = &q.Expected
			v.Code.Merges = []privateManagedMerge{{Request: q, Sent: true, TokenID: "original-token", Token: "expired-private-secret", Expires: time.Now().Add(-time.Hour).UnixMilli()}}
			if f.a.save(t.Context(), f.q.ClaimRef, v) != nil {
				t.Fatal("fixture save")
			}
			coreID := "original-core"
			reads := 0
			r := &scionReviews{binding: codeapi.ReviewBinding{Provider: "scion", Instance: f.q.Task.Instance, Scope: f.q.Task.Scope, Repository: q.Expected.Head.Repository}}
			r.execute = func(_ context.Context, args ...string) ([]byte, error) {
				reads++
				if len(args) < 5 || args[0] != "--json" || args[1] != "--repo" || args[2] != f.q.Task.Scope {
					t.Fatal("wrong read binding", args)
				}
				var out any
				switch strings.Join(args[3:5], " ") {
				case "review op-status":
					if args[5] != q.RequestID {
						t.Fatal("changed original external request")
					}
					out = map[string]any{"schema": "scion.cli.review-write-status/v1", "repo": f.q.Task.Scope, "request_id": q.RequestID, "review_number": 23, "revision": 1, "head": q.Expected.Head.ID, "operation": "land_review", "state": "succeeded", "queued": true}
					if strings.HasPrefix(mode, "conflict") || mode == "failed" {
						failure := map[string]any{"schema": "scion.cli.review-write-status/v1", "repo": f.q.Task.Scope, "request_id": q.RequestID, "review_number": 23, "operation": "land_review", "state": "failed", "error_code": "ABORTED", "error_reason": "MERGE_CONFLICT"}
						switch mode {
						case "conflict-other":
							failure["request_id"] = "other"
						case "conflict-head":
							failure["head"] = "other"
						case "failed":
							failure["error_reason"] = "UNKNOWN"
						}
						out = failure
					}
				case "review show":
					timeline := []map[string]string{{"Kind": "created"}, {"Kind": "queued"}, {"Kind": "landed"}}
					if mode == "requeued" {
						timeline = append(timeline, map[string]string{"Kind": "queued"})
					}
					if mode == "reopened" || mode == "bounced" {
						kind := mode
						if mode == "reopened" {
							kind = "reopened"
						}
						timeline = append(timeline, map[string]string{"Kind": kind})
					}
					target := q.Expected.Target.Branch.Name
					if mode == "wrong-target" {
						target = "unauthorized"
					}
					state, landed := "landed", f.q.Merge.Result.ID
					if mode == "pending" {
						state, landed = "open", ""
					}
					out = map[string]any{"schema": "scion.cli.review/v1", "repo": f.q.Task.Scope, "number": 23, "revision": 1, "head": q.Expected.Head.ID, "target": target, "state": state, "landed": landed, "timeline": timeline, "candidate_verification": map[string]string{"request_id": coreID, "state": "landed"}}
				case "land --status":
					if args[5] != "original-core" {
						t.Fatal("changed original Core request")
					}
					id := "original-core"
					if mode == "wrong-core-request" {
						id = "later-core"
					}
					state := "landed"
					if mode == "pending" {
						state = "verifying"
					}
					out = map[string]string{"schema": "scion.cli.land-status/v1", "repo": f.q.Task.Scope, "request_id": id, "state": state, "tip": f.q.Merge.Result.ID}
				default:
					if len(args) != 7 || args[3] != "log" || args[4] != f.q.Merge.Result.ID || args[5] != "-n" || args[6] != "3" {
						t.Fatal("unexpected native write", args)
					}
					parent := q.Expected.Head.ID
					if mode == "wrong-parent" {
						parent = "c1" + strings.Repeat("f", 64)
					}
					id, target := f.q.Merge.Result.ID, q.Expected.Target.Version.ID
					parents := []string{target, parent}
					switch mode {
					case "swapped":
						parents[0], parents[1] = parents[1], parents[0]
					case "missing":
						parents = parents[:1]
					case "extra":
						parents = append(parents, "c1"+strings.Repeat("d", 64))
					case "self-parent":
						parents[0] = id
					case "wrong-tip":
						id = target
					case "other-entry":
						target = "c1" + strings.Repeat("d", 64)
					}
					entries := []any{map[string]any{"id": id, "parents": parents}, map[string]string{"id": parent}, map[string]string{"id": target}}
					if mode == "short-log" {
						entries = entries[:1]
					}
					out = map[string]any{"schema": "scion.cli.log/v1", "entries": entries}
				}
				return json.Marshal(out)
			}
			a := &scionManagedReviews{r: r, a: f.a, task: f.q.Task, claim: f.q.ClaimRef}
			if mode == "pending" {
				a.operations = codeOperationMemory{}
				a.a = nil
				m, save, err := a.mergeRecord(t.Context(), q, true)
				if err != nil {
					t.Fatal(err)
				}
				*m = privateManagedMerge{Request: q, NativeRequestID: q.RequestID, Sent: true, TokenID: "id", Expires: time.Now().Add(-time.Minute).UnixMilli()}
				if err := save(); err != nil {
					t.Fatal(err)
				}
			}
			result, err := a.inspect(t.Context(), q)
			if mode == "conflict" {
				if err != nil || result.State != codeapi.MergeRejected || result.Rejection != codeapi.MergeConflict || reads != 1 {
					t.Fatal(result, err, reads)
				}
			} else if mode == "landed" || mode == "short-log" || mode == "other-entry" {
				if err != nil || reads != 4 || result.State != codeapi.MergeApplied || result.Result == nil || result.TargetBefore != q.Expected.Target.Version {
					t.Fatal(result, err, reads)
				}
				if mode == "landed" {
					want := codeapi.MergeParents{Result: *f.q.Merge.Result, TargetID: result.TargetBefore.ID, AuthorID: q.Expected.Head.ID}
					if result.DirectParents == nil || *result.DirectParents != want {
						t.Fatal(result.DirectParents)
					}
				} else if result.DirectParents != nil {
					t.Fatal("parent objects not both visible")
				}
			} else if mode == "pending" {
				if err != nil || result.State != codeapi.MergePending || result.Result != nil {
					t.Fatal(result, err)
				}
			} else if err == nil {
				t.Fatal("mismatched/replaced queued operation accepted", mode)
			}
			if mode == "pending" {
				coreID = "replacement"
				if _, err := a.inspect(t.Context(), q); !errors.Is(err, codeapi.ErrOutcomeUnknown) || reads != 5 {
					t.Fatal("changed queue identity reached Core", err, reads)
				}
			}
			if reads == 0 {
				t.Fatal("inspection did not read original evidence")
			}
			wrong := q
			wrong.Expected.Target.Branch.Name = "other"
			before := reads
			if _, err := a.inspect(t.Context(), wrong); err == nil || reads != before {
				t.Fatal("changed original parameters reached native read")
			}
		})
	}
}

func TestCodeMergePrivateBoundary(t *testing.T) {
	sent := map[string]bool{}
	for _, mode := range []string{"review", "authority", "issuer", "window", "lost-mint", "lost-land", "conflict", "permission", "independent-lost-mint", "independent-lost-land", "independent-lost-revoke", "independent-denied"} {
		t.Run(mode, func(t *testing.T) {
			f := codeAuthorityTest(t)
			q := codeapi.MergeRequest{RequestID: f.q.Merge.RequestID, Expected: f.q.Merge.Snapshot, Strategy: codeapi.MergeCommit}
			v, err := f.a.load(t.Context(), f.q.Task, f.q.ClaimRef)
			if err != nil {
				t.Fatal(err)
			}
			v.Code.Stage, v.Code.Review = "review", &q.Expected
			if err := f.a.save(t.Context(), f.q.ClaimRef, v); err != nil {
				t.Fatal(err)
			}
			r := &scionReviews{binding: codeapi.ReviewBinding{Provider: "scion", Instance: f.q.Task.Instance, Scope: f.q.Task.Scope, Repository: q.Expected.Head.Repository}}
			a := &scionManagedReviews{r: r, a: f.a, task: f.q.Task, claim: f.q.ClaimRef}
			r.managed = a
			mode, independent := strings.CutPrefix(mode, "independent-")
			operations := codeOperationMemory{}
			if independent {
				a.operations = operations
				a.a = nil
				a.access.Account.Identity.ID.Value = "author"
			}
			var nativeID string
			r.execute = func(_ context.Context, args ...string) ([]byte, error) {
				switch args[4] {
				case "show":
					if mode == "review" {
						return nil, context.DeadlineExceeded
					}
					return json.Marshal(map[string]any{"schema": "scion.cli.review/v1", "repo": a.task.Scope, "number": 23, "head": q.Expected.Head.ID, "revision": 1, "target": "epic", "state": "open", "readiness": map[string]bool{"ready": true}})
				case "ls":
					return json.Marshal(map[string]any{"schema": "scion.cli.branches/v1", "repo": a.task.Scope, "branches": []any{map[string]string{"name": "epic", "changeset": q.Expected.Target.Version.ID}}})
				case "op-status":
					if nativeID == "" || args[5] != nativeID {
						t.Fatal("recovery used a different land ID", args)
					}
					return nil, context.DeadlineExceeded
				default:
					t.Fatal("unexpected read", args)
				}
				return nil, nil
			}
			r.fence = func(context.Context) (native.TaskLease, error) {
				if independent {
					t.Fatal("independent merge requested a task lease")
				}
				if mode == "authority" {
					return native.TaskLease{}, taskapi.ErrUnavailable
				}
				return f.lease.Lease(), nil
			}
			mints, lands, prepared := 0, 0, 0
			a.access.WithPrepared = func(ctx context.Context, fn func(context.Context, platforms.PreparedAccount) error) error {
				prepared++
				if mode == "denied" {
					return native.ErrTaskPermission
				}
				if mode == "issuer" {
					return native.ErrTaskUnavailable
				}
				if prepared == 1 {
					return nil
				}
				return fn(ctx, platforms.PreparedAccount{Values: map[string]string{"instance": a.task.Instance}, Transport: mergeTestTransport(func(req *http.Request) (*http.Response, error) {
					lands++
					var body struct {
						RequestID string          `json:"requestId"`
						Guard     json.RawMessage `json:"issueGuard"`
					}
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if independent != (body.Guard == nil) {
						t.Fatal("wrong Issue fence")
					}
					nativeID = body.RequestID
					if nativeID == "" || nativeID == q.RequestID || sent[nativeID] {
						t.Fatal("missing or reused native land ID", nativeID)
					}
					sent[nativeID] = true
					if mode == "lost-land" {
						return nil, context.DeadlineExceeded
					}
					reason := "MERGE_CONFLICT"
					if mode == "permission" {
						reason = "PERMISSION_DENIED"
					}
					return &http.Response{StatusCode: 409, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"ABORTED","reason":"` + reason + `"}}`))}, nil
				})})
			}
			revokes := 0
			a.access.Execute = func(_ context.Context, args ...string) ([]byte, error) {
				if args[1] == "repo" {
					return json.Marshal(map[string]any{"schema": "scion.cli.repo/v1", "name": r.binding.Scope, "default_branch": "main", "auto_close_issues_on_land": false})
				}
				if args[2] == "revoke" {
					revokes++
					if args[3] != "id" {
						t.Fatal("wrong token")
					}
					if mode == "lost-revoke" {
						return nil, context.DeadlineExceeded
					}
					return nil, nil
				}
				mints++
				if mode == "lost-mint" {
					return nil, context.DeadlineExceeded
				}
				return json.Marshal(map[string]any{"schema": "scion.cli.token/v1", "id": "id", "subject": "author", "token": "private", "kind": "pat", "scope": []string{"land " + a.task.Scope + " refs=epic"}, "expires_at_ms": time.Now().Add(time.Minute).UnixMilli()})
			}
			ctx := t.Context()
			if mode == "window" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, time.Second)
				defer cancel()
			}
			result, err := a.merge(ctx, q)
			v, loadErr := f.a.load(t.Context(), a.task, a.claim)
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			stage := map[string]string{"denied": codeapi.MergeIssuerRead, "review": codeapi.MergeReviewRead, "authority": codeapi.MergeAuthorityRead, "issuer": codeapi.MergeIssuerRead, "window": codeapi.MergeWindow}[mode]
			if stage != "" {
				var op *codeapi.OperationError
				if !errors.As(err, &op) || op.Stage != stage || !op.MergePrewrite() || !errors.Is(err, codeapi.ErrNotApplied) || len(v.Code.Merges) != 0 || len(operations) != 0 || mints != 0 || lands != 0 {
					t.Fatal(err, mints, lands)
				}
				return
			}
			if independent {
				raw := operations["land/"+q.RequestID]
				var op independentOperation
				if len(v.Code.Merges) != 0 || json.Unmarshal(raw, &op) != nil || op.Merge == nil || op.Merge.Token != "" || op.Merge.Sent != (mode != "lost-mint") {
					t.Fatal("invalid independent merge journal")
				}
			} else if len(v.Code.Merges) != 1 || v.Code.Merges[0].Sent != (mode != "lost-mint") {
				t.Fatal("wrong private boundary")
			}
			// Reopen the private operation and repeat both entry points. Neither can mint again.
			restored := *a
			for i := 0; i < 3; i++ {
				if i == 1 {
					result, err = restored.inspect(ctx, q)
				}
				if i == 2 {
					result, err = restored.merge(ctx, q)
				}
				if mode == "permission" || mode == "conflict" {
					want := codeapi.MergeConflict
					if mode == "permission" {
						want = "permission_denied"
					}
					if err != nil || result.State != codeapi.MergeRejected || result.Rejection != want {
						t.Fatal(result, err)
					}
				} else if err == nil || errors.Is(err, codeapi.ErrNotApplied) || result.State == codeapi.MergeRejected {
					t.Fatal("lost response treated as refusal", err)
				}
			}
			wantLands := 1
			if mode == "lost-mint" {
				wantLands = 0
			}
			if independent && revokes != wantLands {
				t.Fatal("replayed or missing revoke", revokes)
			}
			if mints != 1 || lands != wantLands {
				t.Fatal(mints, lands)
			}
		})
	}
}

type mergeTestTransport func(*http.Request) (*http.Response, error)

func (fn mergeTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

type codeOperationMemory map[string][]byte

func (s codeOperationMemory) Load(key string) ([]byte, error) {
	data, ok := s[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	return data, nil
}
func (s codeOperationMemory) Save(key string, b []byte) error { s[key] = b; return nil }
