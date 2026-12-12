package scion

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func TestManagedMergeInspectionKeepsOriginalQueuedLifecycle(t *testing.T) {
	for _, mode := range []string{"conflict", "conflict-other", "conflict-head", "failed", "landed", "pending", "requeued", "reopened", "bounced", "wrong-target", "wrong-core-request", "wrong-parent"} {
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
					out = map[string]any{"schema": "scion.cli.review/v1", "repo": f.q.Task.Scope, "number": 23, "revision": 1, "head": q.Expected.Head.ID, "target": target, "state": state, "landed": landed, "timeline": timeline, "candidate_verification": map[string]string{"request_id": "original-core", "state": "landed"}}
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
					if args[3] != "log" || args[4] != f.q.Merge.Result.ID {
						t.Fatal("unexpected native write", args)
					}
					parent := q.Expected.Head.ID
					if mode == "wrong-parent" {
						parent = "c1" + strings.Repeat("f", 64)
					}
					out = map[string]any{"schema": "scion.cli.log/v1", "entries": []any{map[string]any{"id": f.q.Merge.Result.ID, "parents": []string{q.Expected.Target.Version.ID, parent}}}}
				}
				return json.Marshal(out)
			}
			a := &scionManagedReviews{r: r, a: f.a, task: f.q.Task, claim: f.q.ClaimRef}
			result, err := a.inspect(t.Context(), q)
			if mode == "conflict" {
				if err != nil || result.State != codeapi.MergeRejected || reads != 1 {
					t.Fatal(result, err, reads)
				}
			} else if mode == "landed" {
				if err != nil || result.State != codeapi.MergeApplied || result.Result == nil || result.TargetBefore != q.Expected.Target.Version {
					t.Fatal(result, err)
				}
			} else if mode == "pending" {
				if err != nil || result.State != codeapi.MergePending || result.Result != nil {
					t.Fatal(result, err)
				}
			} else if err == nil {
				t.Fatal("mismatched/replaced queued operation accepted", mode)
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
