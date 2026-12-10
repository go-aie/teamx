//go:build integration || e2e

package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/platforms"
)

func gmailSelectionCLIArgs(s platformSelectionView) []string {
	return []string{"member", "notifications", "--from-selection", s.ID, "--result-version", strconv.FormatUint(s.ResultVersion, 10), "--source-seq", strconv.FormatUint(s.SourceSeq, 10)}
}

func TestGmailSelectionShortCLIRequestAndHistoricalRecovery(t *testing.T) {
	for _, existing := range []bool{false, true} {
		for _, oldWriterFirst := range []bool{false, true} {
			t.Run(strconv.FormatBool(existing)+"/old-writer-"+strconv.FormatBool(oldWriterFirst), func(t *testing.T) {
				m, svc, member, pick, _ := gmailSelectionFixture(t, existing)
				s := gmailConfirmedSelection(t, m, pick)
				apply := gmailSelectionApplyRequest(t, member, s)
				if oldWriterFirst {
					if w := managerHTTP(m, "/v1/platforms/member/notifications", apply); w.Code != 200 {
						t.Fatal(w.Body.String())
					}
				}
				before := selectionCall(t, m, "status", selectionQuery(pick, false), false)
				writes, reads := 0, 0
				client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/v1/platforms/member/notifications":
						writes++
						data, _ := io.ReadAll(r.Body)
						var got platformMemberRequest
						if json.Unmarshal(data, &got) != nil || !reflect.DeepEqual(normalizePlatformMemberInput(got.Input), normalizePlatformMemberInput(apply.Input)) || got.OperationID != apply.OperationID || got.SourceSeq != pick.SourceSeq || got.ObserveCurrent || bytes.Contains(data, []byte("from_selection")) {
							t.Error("short command changed the original HTTP request", string(data))
						}
						r.Body = io.NopCloser(bytes.NewReader(data))
					case "/v1/platforms/member/status":
						reads++
					case "/v1/platforms/selection/status":
					default:
						t.Error("unexpected CLI request", r.URL.Path)
					}
					m.ServeHTTP(w, r)
				}))
				env := cliToolEnv(endpoint, svc, MemberState{AgentID: member.Caller.ID, MembershipID: member.Caller.MembershipID})
				run := func() platformMemberOperation {
					t.Helper()
					var out bytes.Buffer
					if err := runPlatformMemberCLI(t.Context(), gmailSelectionCLIArgs(s), &out, &out, env, client); err != nil {
						t.Fatal(err, out.String())
					}
					var op platformMemberOperation
					if json.Unmarshal(out.Bytes(), &op) != nil || op.Status != "completed" || op.Schema != 6 || op.ID != apply.OperationID {
						t.Fatal(out.String())
					}
					return op
				}
				op := run()
				state := gmailSourceState(t, m, member.RoomIdentity)
				if state.Config.Enabled || len(state.Config.LabelFilter.ExcludeAny) != 2 || state.Baseline.IsZero() {
					t.Fatal("frozen intent or baseline lost", state)
				}
				// A later settings edit must not make a historical receipt reapply.
				settings := state.Config
				settings.IntervalSeconds = 75
				if code := configureGmailFilterHTTP(t, m, member.RoomIdentity, &state, settings); code != 200 {
					t.Fatal(code)
				}
				latest := gmailSourceState(t, m, member.RoomIdentity)
				if !reflect.DeepEqual(op, run()) || !reflect.DeepEqual(latest, gmailSourceState(t, m, member.RoomIdentity)) {
					t.Fatal("receipt recovery changed history or current settings")
				}
				wantWrites, wantReads := 1, 1
				if oldWriterFirst {
					wantWrites, wantReads = 0, 2
				}
				if writes != wantWrites || reads != wantReads {
					t.Fatal("unexpected submissions/receipt reads", writes, reads)
				}
				after := selectionCall(t, m, "status", selectionQuery(pick, false), false)
				// Inbox delivery advances independently while the CLI runs. Preserve
				// immutable intent, notification mode and acknowledgement authority;
				// transient delivery state/sequences are not CLI-owned invariants.
				if !reflect.DeepEqual(before.platformSelection, after.platformSelection) || before.Continuation.Mode != after.Continuation.Mode || before.Continuation.HandledVersion != after.Continuation.HandledVersion {
					t.Fatal("CLI changed selection or acknowledged its continuation")
				}
			})
		}
	}
}

func TestGmailSelectionShortCLIRejectsBothStaleEntryOrders(t *testing.T) {
	for _, settingsFirst := range []bool{false, true} {
		t.Run(strconv.FormatBool(settingsFirst), func(t *testing.T) {
			m, svc, member, pick, _ := gmailSelectionFixture(t, true)
			s := gmailConfirmedSelection(t, m, pick)
			old := gmailSourceState(t, m, member.RoomIdentity)
			settings := old.Config
			settings.IntervalSeconds = 75
			if settingsFirst && configureGmailFilterHTTP(t, m, member.RoomIdentity, &old, settings) != 200 {
				t.Fatal("settings save failed")
			}
			client, endpoint := toolPipeServer(t, m)
			env := cliToolEnv(endpoint, svc, MemberState{AgentID: member.Caller.ID, MembershipID: member.Caller.MembershipID})
			var out bytes.Buffer
			if err := runPlatformMemberCLI(t.Context(), gmailSelectionCLIArgs(s), &out, &out, env, client); err != nil {
				t.Fatal(err)
			}
			var op platformMemberOperation
			if json.Unmarshal(out.Bytes(), &op) != nil {
				t.Fatal(out.String())
			}
			if settingsFirst {
				if op.Status != "failed" || op.Result.ErrorCode != "conflict" || gmailSourceState(t, m, member.RoomIdentity).Config.IntervalSeconds != 75 {
					t.Fatal(op)
				}
				// Failure is a durable original receipt, not a second submission.
				before := gmailSourceState(t, m, member.RoomIdentity)
				out.Reset()
				if err := runPlatformMemberCLI(t.Context(), gmailSelectionCLIArgs(s), &out, &out, env, client); err != nil || !reflect.DeepEqual(before, gmailSourceState(t, m, member.RoomIdentity)) {
					t.Fatal(err, out.String())
				}
			} else if op.Status != "completed" || configureGmailFilterHTTP(t, m, member.RoomIdentity, &old, settings) != 409 {
				t.Fatal("settings overwrote confirmed card", op)
			}
		})
	}
}

func TestGmailSelectionShortCLILostResponseUsesOriginalReceipt(t *testing.T) {
	m, svc, member, pick, _ := gmailSelectionFixture(t, false)
	s := gmailConfirmedSelection(t, m, pick)
	writes := 0
	client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/platforms/member/notifications" {
			writes++
		}
		m.ServeHTTP(w, r)
	}))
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
	env := cliToolEnv(endpoint, svc, MemberState{AgentID: member.Caller.ID, MembershipID: member.Caller.MembershipID})
	var out bytes.Buffer
	err := runPlatformMemberCLI(t.Context(), gmailSelectionCLIArgs(s), &out, &out, env, client)
	if err == nil || !strings.Contains(err.Error(), selectionApplicationID(s.ID, 1)) {
		t.Fatal("lost response omitted original recovery ID", err)
	}
	before := gmailSourceState(t, m, member.RoomIdentity)
	out.Reset()
	if err = runPlatformMemberCLI(t.Context(), gmailSelectionCLIArgs(s), &out, &out, env, client); err != nil || writes != 1 || !reflect.DeepEqual(before, gmailSourceState(t, m, member.RoomIdentity)) {
		t.Fatal("lost response replayed writer", writes, err)
	}
}

func TestGmailSelectionShortCLIRejectsUnconfirmedAndMismatchedEvidence(t *testing.T) {
	m, svc, member, pick, _ := gmailSelectionFixture(t, true)
	s := gmailConfirmedSelection(t, m, pick)
	for _, change := range []string{"waiting", "cancelled", "expired", "result", "member", "room-instance", "source", "actor", "account", "kind", "config", "application", "binding"} {
		t.Run(change, func(t *testing.T) {
			bad := s
			switch change {
			case "waiting", "cancelled", "expired":
				bad.Status = change
			case "result":
				bad.ResultVersion++
			case "member":
				bad.MembershipID = "replaced"
			case "room-instance":
				bad.RoomInstance = strings.Repeat("b", 32)
			case "source":
				bad.SourceSeq++
			case "actor":
				bad.ResultActor.ID = "another-human"
			case "account":
				bad.Account.Provider = "scion"
			case "kind":
				bad.Input.Kind = "account"
			case "config":
				bad.Input.Context = platforms.SelectionValue(map[string]int{"unexpected": 1})
			case "application":
				bad.Application = nil
			case "binding":
				app := *bad.Application
				app.OperationID = strings.Repeat("c", 32)
				bad.Application = &app
			}
			client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/platforms/selection/status" {
					t.Error("invalid evidence proceeded beyond selection read", r.URL.Path)
				}
				_ = json.NewEncoder(w).Encode(bad)
			}))
			env := cliToolEnv(endpoint, svc, MemberState{AgentID: member.Caller.ID, MembershipID: member.Caller.MembershipID})
			err := runPlatformMemberCLI(t.Context(), gmailSelectionCLIArgs(s), io.Discard, io.Discard, env, client)
			if err == nil {
				t.Fatal("invalid evidence accepted")
			}
			if (change == "waiting" || change == "cancelled" || change == "expired") && !strings.Contains(err.Error(), "selection is "+change) {
				t.Fatal("selection status missing from diagnostic", err)
			}
		})
	}
	// The actual service also refuses a selection from another source human seq.
	client, endpoint := toolPipeServer(t, m)
	env := cliToolEnv(endpoint, svc, MemberState{AgentID: member.Caller.ID, MembershipID: member.Caller.MembershipID})
	args := gmailSelectionCLIArgs(s)
	args[len(args)-1] = strconv.FormatUint(s.SourceSeq+1, 10)
	if err := runPlatformMemberCLI(t.Context(), args, io.Discard, io.Discard, env, client); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
}

func TestGmailSelectionShortCLIDoesNotTrustReceiptIDAlone(t *testing.T) {
	m, svc, member, pick, _ := gmailSelectionFixture(t, true)
	s := gmailConfirmedSelection(t, m, pick)
	apply := gmailSelectionApplyRequest(t, member, s)
	w := managerHTTP(m, "/v1/platforms/member/notifications", apply)
	var original platformMemberOperation
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &original) != nil {
		t.Fatal(w.Body.String())
	}
	for _, change := range []string{"source", "member", "account", "input", "empty"} {
		t.Run(change, func(t *testing.T) {
			bad := original
			switch change {
			case "source":
				bad.Source.Seq++
			case "member":
				bad.MembershipID = "replaced"
			case "account":
				bad.Account.Instance = "https://other.invalid"
			case "input":
				bad.Input.NotificationVersion++
			}
			client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/platforms/member/status" {
					ops := []platformMemberOperation{bad}
					if change == "empty" {
						ops = nil
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"operations": ops})
					return
				}
				if r.URL.Path != "/v1/platforms/selection/status" {
					t.Error("mismatched receipt triggered a write", r.URL.Path)
				}
				m.ServeHTTP(w, r)
			}))
			env := cliToolEnv(endpoint, svc, MemberState{AgentID: member.Caller.ID, MembershipID: member.Caller.MembershipID})
			err := runPlatformMemberCLI(t.Context(), gmailSelectionCLIArgs(s), io.Discard, io.Discard, env, client)
			if !errors.Is(err, ErrConflict) && !errors.Is(err, ErrInvalid) {
				t.Fatal("different business input accepted under the same ID", err)
			}
		})
	}
}
