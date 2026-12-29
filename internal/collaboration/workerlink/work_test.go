package workerlink

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"

	"github.com/go-aie/teamx/agent"
)

func TestMemberReadOfferPreservesTextHandshake(t *testing.T) {
	// A v1 server strictly decodes the old request and ignores the offer.
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var old struct {
			Session, Revision string
			Hello             *Hello
			Report            *Report
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&old) != nil || old.Hello == nil || old.Hello.MemberTools != MemberTools || r.Header.Get(WorkRecoveryHeader) != RoomWorkRecovery || r.Header.Get(CodexRecoveryHeader) != CodexRecovery || r.Header.Get(RunningInputHeader) != CodexRunningInput || r.Header.Get(ClaudeRunningInputHeader) != ClaudeRunningInput || r.Header.Get(SelectionRecoveryHeader) != PrivateRecovery || r.Header.Get(SelectionHeader) != PrivateInbox || r.Header.Get(MemberInboxHeader) != RoomInbox || r.Header.Get(MemberReadHeader) != MemberReadTools || r.Header.Get(NotificationSendHeader) != NotificationSendTools || r.Header.Get(MemberSendHeader) != MemberSendTools || r.Header.Get(ClaudeSendHeader) != MemberSendTools || r.Header.Get(MemberRecoveryHeader) != ClaudeRecovery || r.Header.Get(MemberResumeHeader) != ClaudeRecovery {
			t.Error("incompatible member handshake")
		}
		_ = json.NewEncoder(w).Encode(State{Revision: "text"})
	}))
	defer s.Close()
	c := Connector{Origin: s.URL, Client: s.Client(), MemberOffer: MemberOffer{WorkRecovery: true, CodexRecovery: true, RunningInput: true, ClaudeRunning: true, SelectionRecovery: true, MemberSelection: true, MemberInbox: true, MemberRead: true, MemberSend: true, ClaudeSend: true, NotificationSend: true, MemberRecovery: true, MemberResume: true}, Hello: Hello{MemberTools: MemberTools, Scope: Scope{PerCollaboration: true}}}
	for _, action := range []string{"connect", "sync"} {
		if v, err := c.call(t.Context(), action, Request{Hello: &c.Hello}); err != nil || v.Revision != "text" {
			t.Fatal(action, err)
		}
	}
}

func TestGroupSendRequiresSelectedRuntimeOffers(t *testing.T) {
	job := Job{Member: "member", Tools: MemberSendTools}
	report := &Report{Agent: "codex", Version: "test", Capabilities: MemberCapabilities{PrivateNotifications: true}}
	for _, q := range []MemberOffer{{MemberRead: true}, {MemberSend: true}, {MemberRead: true, MemberSend: true}} {
		if q.AllowsInput(report, job) != (q.MemberRead && q.MemberSend) {
			t.Fatal("send negotiation", q)
		}
	}
	combined := Job{Member: "member", Tools: NotificationSendTools, Inbox: new("{}"), Selection: OptionalInput}
	q := MemberOffer{MemberInbox: true, MemberSelection: true, SelectionRecovery: true, MemberRead: true, MemberSend: true, NotificationSend: true}
	if !q.AllowsInput(report, combined) {
		t.Fatal("missing combined offer")
	}
	for _, flag := range []*bool{&q.MemberRead, &q.MemberSend, &q.NotificationSend, &q.MemberInbox, &q.SelectionRecovery, &q.MemberSelection} {
		*flag = false
		if q.AllowsInput(report, combined) {
			t.Fatal("incomplete offer", q)
		}
		*flag = true
	}
	if q.AllowsInput(&Report{Agent: "codex", Version: report.Version}, combined) {
		t.Fatal("connection granted notification actions to an unverified runtime")
	}
	job.Backend, job.Runtime = Claude, "writer"
	claude := &Report{Agent: Claude, Version: "2.1.132"}
	if q.AllowsInput(claude, job) {
		t.Fatal("legacy Codex offer enabled Claude sending")
	}
	q.ClaudeSend = true
	if !q.AllowsInput(claude, job) || q.AllowsInput(report, job) || q.AllowsInput(&Report{Agent: Claude, Version: "other"}, job) {
		t.Fatal("wrong manual send runtime")
	}
	for _, flag := range []*bool{&q.MemberRead, &q.MemberSend} {
		*flag = false
		if q.AllowsInput(claude, job) {
			t.Fatal("incomplete manual send offer", q)
		}
		*flag = true
	}
	combined.Backend, combined.Runtime = Claude, job.Runtime
	if q.AllowsInput(claude, combined) {
		t.Fatal("manual send granted notification actions")
	}
}

func TestMemberCapabilitiesByRuntime(t *testing.T) {
	offer := MemberOffer{MemberInbox: true, MemberSelection: true, SelectionRecovery: true, MemberRead: true, MemberSend: true, NotificationSend: true, CodexRecovery: true, RunningInput: true, WorkRecovery: true, Materials: true}
	r := Report{Agent: "codex", Version: "0.179.0", Model: "model", Effort: "low", Images: true}
	for _, caps := range []MemberCapabilities{
		{}, {PageRecovery: true}, {RunningInput: true}, {PrivateNotifications: true}, {Materials: true},
	} {
		r.Capabilities = caps
		c := offer.MemberInput(&r)
		if !c.Inbox || !c.ManualSend || c.Transfer != caps.PageRecovery || c.BoundResume != caps.PageRecovery ||
			c.WorkRecovery != caps.PageRecovery || c.RunningInput != caps.RunningInput ||
			c.PrivateNotifications != caps.PrivateNotifications || c.NotificationSend != caps.PrivateNotifications ||
			c.Materials != caps.Materials || c.Images != caps.Materials || c.CanTransfer(true, false) {
			t.Fatalf("reported %+v, negotiated %+v", caps, c)
		}
	}
}

func TestReportNegotiation(t *testing.T) {
	r := Report{Agent: "codex", Version: "test", Images: true, Capabilities: MemberCapabilities{PageRecovery: true, Materials: true, UnifiedDM: true}}
	for _, state := range []State{{}, {Materials: true}, {MemberCapabilities: true}, {MemberCapabilities: true, Materials: true}, {MemberCapabilities: true, Materials: true, UnifiedDM: true}} {
		raw, err := json.Marshal(r.forServer(state))
		if err != nil || bytes.Contains(raw, []byte(`"UnifiedDM"`)) != state.UnifiedDM || bytes.Contains(raw, []byte(`"Capabilities"`)) != state.MemberCapabilities || bytes.Contains(raw, []byte(`"Images"`)) != state.Materials {
			t.Fatal(state, string(raw), err)
		}
	}
}

func TestMemberToolEvent(t *testing.T) {
	check := Event{Kind: "input_update", Call: rand.Text()}
	if check.ValidMemberEvent() || check.ValidForJob(MemberTools, true, false, false) || !check.ValidForJob(MemberTools, false, false, true) {
		t.Fatal("unnegotiated running check")
	}
	check.Input = "{}"
	if check.ValidForJob(MemberTools, false, false, true) {
		t.Fatal("update check accepted a payload")
	}
	for _, kind := range []string{"inbox_read", "inbox_list", "inbox_authorize", "inbox_done", "inbox_page"} {
		e := Event{Kind: kind, Call: rand.Text()}
		if kind == "inbox_list" || kind == "inbox_read" {
			e.Input = "{}"
		}
		selection := kind == "inbox_done" || kind == "inbox_page"
		if e.ValidMemberEvent() || e.ValidForJob(MemberReadTools, true, selection, false) || e.ValidForJob(MemberSendTools, true, selection, false) || !e.ValidForJob(NotificationSendTools, true, selection, false) || !e.ValidForJob(MemberTools, true, selection, false) || selection && e.ValidForJob(MemberTools, true, false, false) {
			t.Fatal("unexpected Inbox access", kind)
		}
		e.Args = []string{"send"}
		if e.ValidForJob(MemberTools, true, selection, false) {
			t.Fatal("mixed Inbox payload", kind)
		}
	}
	if (Event{Kind: "page", Call: rand.Text()}).ValidForJob(MemberTools, true, false, false) {
		t.Fatal("active read downgraded to host delivery")
	}
	limit := strings.Repeat("x", 128<<10)
	for _, name := range []string{"propose_send", "send_approved", "check_send"} {
		event := Event{Kind: "cli", Args: []string{name}, Call: "c", Input: "{}"}
		if event.ValidMemberEvent() || event.ValidForTools(MemberReadTools) || !event.ValidForTools(MemberSendTools) || !event.ValidForTools(NotificationSendTools) {
			t.Fatal("unnegotiated send", name)
		}
	}
	for _, name := range []string{"tools_list", "tools_skill", "tools_run"} {
		event := Event{Kind: "cli", Args: []string{name}, Call: "c", Input: limit}
		if event.ValidMemberEvent() || event.ValidForTools("unknown") || !event.ValidForTools(MemberReadTools) || !event.ValidForTools(MemberSendTools) {
			t.Fatal("registration boundary", name)
		}
		event.Input += "x"
		if event.ValidForTools(MemberReadTools) {
			t.Fatal("excess read input")
		}
	}
	for _, tc := range []struct {
		args        []string
		call, input string
		valid       bool
	}{
		{[]string{"history_read"}, "call", limit, true},
		{[]string{"send"}, "call", limit + "x", false},
		{[]string{"send"}, "", "{}", false},
		{[]string{"send", "history_list"}, "call", "{}", false},
		{[]string{"collaboration"}, "call", "{}", false},
		{[]string{"example"}, "call", "{}", false},
	} {
		e := Event{Kind: "cli", Args: tc.args, Call: tc.call, Input: tc.input}
		if e.ValidMemberEvent() != tc.valid {
			t.Fatal(tc.args, tc.call, len(tc.input))
		}
	}
}

func TestDeviceRejectsDuplicateAndExcessTurns(t *testing.T) {
	jobs := make(activeJobs)
	defer jobs.stop()
	c := Connector{Hello: Hello{MaxWorkers: 2}, Execute: func(context.Context, Job, Send) (agent.TurnResult, error) { return agent.TurnResult{}, nil }}
	a, b, d := Turn{ID: rand.Text(), Assignment: "first"}, Turn{ID: rand.Text(), Assignment: "second"}, Turn{ID: rand.Text(), Assignment: "third"}
	for _, turns := range [][]Turn{{a, a}, {a, {ID: b.ID, Assignment: a.Assignment}}, {a, b, d}} {
		if err := jobs.update(t.Context(), &c, turns, nil); !errors.Is(err, ErrProtocol) || len(jobs) != 0 {
			t.Fatal("invalid claims started", err)
		}
	}
}

// A matching request digest cannot make an older runtime
// execute another instance's running input protocol.
func TestWorkerRejectsUnsupportedMemberInput(t *testing.T) {
	b := agent.ExecutionBinding{UserID: "u", SpaceID: "s", Generation: "g",
		MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "room", RoomInstance: "one"}, AgentID: "agent", MembershipID: "m"}}
	j := Job{Runtime: "old", ID: rand.Text(), Member: MemberOwner(b), Binding: b, Instructions: "role", BriefActivity: true, Call: rand.Text(), RunningInput: true}
	turn := Turn{ID: j.ID, Runtime: j.Runtime, Member: j.Member, Generation: b.Generation, Request: Digest(j)}
	c := Connector{Origin: "https://example.org", Hello: Hello{MemberTools: MemberTools, Scope: Scope{Account: "u", Space: "s", Execution: true, Members: true}}}
	c.MemberInbox, c.RunningInput = true, true
	c.Runtimes = map[string]Runtime{"old": {Execute: func(context.Context, Job, Send) (agent.TurnResult, error) {
		t.Fatal("unsupported job reached executor")
		return agent.TurnResult{}, nil
	}}}
	finished := false
	c.Client = &http.Client{Transport: sourceTransport(func(req *http.Request) (*http.Response, error) {
		defer req.Body.Close()
		var e Event
		if json.NewDecoder(req.Body).Decode(&e) != nil || e.Runtime != turn.Runtime || e.Operation != turn.ID {
			t.Fatal("wrong operation")
		}
		w := httptest.NewRecorder()
		switch e.Kind {
		case "claim":
			json.NewEncoder(w).Encode(Reply{Job: &j})
		case "finish":
			finished = e.Request == turn.Request && e.Failure == TurnFailure(ErrProtocol)
			json.NewEncoder(w).Encode(Reply{})
		default:
			t.Fatal(e.Kind)
		}
		return w.Result(), nil
	})}
	c.runJob(t.Context(), turn, Report{Agent: "codex", Version: "0.178.0"})
	if !finished {
		t.Fatal("rejected claim did not settle")
	}
	finished = false
	c.CodexRecovery = true
	j.RunningInput = false
	j.Recovery = &MemberRecovery{Operation: rand.Text(), Request: Digest("previous"), Generation: "prior", Work: rand.Text(), Call: rand.Text(), ContextDigest: Fingerprint("new"), OriginalBody: Fingerprint("old"), OriginalRole: Fingerprint("role")}
	checked := &Report{Agent: "codex", Version: "test", Capabilities: MemberCapabilities{PageRecovery: true}}
	if !c.Hello.ExecutionScope().AllowsJob(j) || !c.AllowsInput(checked, j) {
		t.Fatal("unsupported fixture")
	}
	turn.Request = Digest(j)
	c.runJob(t.Context(), turn, Report{Agent: "codex", Version: "0.178.0"})
	if !finished {
		t.Fatal("unsupported transfer did not settle")
	}
	j.Recovery.Released, j.Recovery.PreviousFailure = true, WorkInterrupted
	if !c.Hello.ExecutionScope().AllowsJob(j) || c.AllowsInput(checked, j) {
		t.Fatal("transfer or running input granted interrupted work")
	}
	c.WorkRecovery, c.CodexRecovery, c.RunningInput = true, false, false
	if !c.AllowsInput(checked, j) || c.AllowsInput(&Report{Agent: "codex", Version: "0.178.0"}, j) {
		t.Fatal("wrong capability for selected runtime")
	}
	x := j.Recovery.WorkExit()
	if TurnFailure(x) != WorkInterrupted || TurnFailure(errors.New(x.Error())) == WorkInterrupted || TurnFailure(errors.Join(x, ErrAuthorization)) == WorkInterrupted {
		t.Fatal("unverified failure identified as work exit")
	}
	t.Run("material delivery", func(t *testing.T) {
		job := j
		job.Recovery = nil
		job.Tools, job.Model, job.Effort = MemberMaterials, "gpt-6.3-astra", "high"
		r := Report{Agent: "codex", Version: "test", Capabilities: MemberCapabilities{Materials: true}, Model: job.Model, Effort: job.Effort}
		offer := MemberOffer{WorkRecovery: true, Materials: true}
		if !c.Hello.ExecutionScope().AllowsJob(job) || !offer.AllowsInput(&r, job) || c.AllowsInput(&r, job) || offer.AllowsInput(checked, job) {
			t.Fatal("materials require explicit support from the selected runtime and connection")
		}
		other := r
		other.Model, other.Effort = "another-model", "low"
		if caps := offer.MemberInput(&other); !caps.Materials || caps.Images {
			t.Fatal("text files must not require vision", caps)
		}
		other.Images = true
		if !offer.MemberInput(&other).Images {
			t.Fatal("lost checked image support")
		}
		other.Capabilities.Materials = false
		if caps := offer.MemberInput(&other); caps.Materials || caps.Images {
			t.Fatal("unverified protocol accepted", caps)
		}
		job.Tools, job.RunningInput, job.Work = UnifiedDMTools, true, "work"
		offer.MemberInbox, offer.RunningInput = true, true
		r.Capabilities.RunningInput, r.Capabilities.PageRecovery = true, true
		if offer.AllowsInput(&r, job) {
			t.Fatal("old registrations implied unified input")
		}
		r.Capabilities.UnifiedDM = true
		if !offer.AllowsInput(&r, job) || !c.Hello.ExecutionScope().AllowsJob(job) {
			t.Fatal("unified registration missing")
		}
		job.Tools = MemberMaterials
		if offer.AllowsInput(&r, job) || c.Hello.ExecutionScope().AllowsJob(job) {
			t.Fatal("retrofit an existing attachment thread")
		}
		job.Tools, job.RunningInput, job.Work = UnifiedDMTools, false, ""
		job.Inbox, job.Selection = new("{}"), AdvanceRoom
		offer.MemberSelection, offer.SelectionRecovery = true, true
		if offer.AllowsInput(&r, job) {
			t.Fatal("subscription protocol inferred from materials")
		}
		r.Capabilities.PrivateNotifications = true
		if !offer.AllowsInput(&r, job) || !c.Hello.ExecutionScope().AllowsJob(job) {
			t.Fatal("missing unified selection")
		}
		job.Inbox, job.Selection, job.Tools = nil, "", MemberMaterials
		job.Model = "gpt-6.1-sol"
		if offer.AllowsInput(&r, job) {
			t.Fatal("changed model accepted")
		}
	})
	t.Run("Claude running input", func(t *testing.T) {
		job := j
		job.Backend, job.Model = Claude, "model"
		r := &Report{Agent: Claude, Version: "2.1.132"}
		offer := MemberOffer{WorkRecovery: true, MemberInbox: true, RunningInput: true}
		job.Recovery = nil
		job.RunningInput, job.Work = true, rand.Text()
		if offer.AllowsInput(r, job) {
			t.Fatal("inherited Codex running input")
		}
		offer.ClaudeRunning, offer.RunningInput = true, false
		if !c.Hello.ExecutionScope().AllowsJob(job) || !offer.AllowsInput(r, job) || offer.MemberInput(checked).RunningInput ||
			offer.MemberInput(&Report{Agent: Claude, Version: "other"}).RunningInput {
			t.Fatal("wrong runtime capability")
		}
		job.Work = ""
		if c.Hello.ExecutionScope().AllowsJob(job) {
			t.Fatal("missing work binding")
		}
		rec := *j.Recovery
		rec.Supplemental = true
		job.Recovery, job.RunningInput = &rec, false
		if !c.Hello.ExecutionScope().AllowsJob(job) || !offer.AllowsInput(r, job) {
			t.Fatal("supplemental recovery denied")
		}
		offer.ClaudeRunning = false
		if offer.AllowsInput(r, job) {
			t.Fatal("legacy Claude accepted supplemental recovery")
		}
		rec.Supplemental = false
		if !offer.AllowsInput(r, job) {
			t.Fatal("ordinary recovery depends on running input")
		}
	})
	j.Call = j.Recovery.Call
	if c.Hello.ExecutionScope().AllowsJob(j) {
		t.Fatal("reused previous call for a new projection")
	}
}

func TestWorkerOrigin(t *testing.T) {
	for _, origin := range []string{"https://teamx.example", "https://teamx.example:8080", "http://127.0.0.1:8088", "http://[::1]:8088", "http://192.168.1.5:8088", "http://[fd00::5]:8088"} {
		if !ValidOrigin(origin) {
			t.Fatal("rejected", origin)
		}
	}
	for _, origin := range []string{"http://192.168.1.5:0", "http://192.168.1.5:65536", "http://203.0.113.5:8088", "http://169.254.1.2:8088", "http://worker.local:8088", "http://localhost:8088", "http://192.168.1.5", "http://127.0.0.1.example", "http://0.0.0.0", "http://127.0.0.1@external", "https://teamx.example/", "https://teamx.example?q", "https://teamx.example#fragment", "https://teamx.example;id"} {
		if ValidOrigin(origin) {
			t.Fatal("accepted", origin)
		}
	}
}

func TestWorkerRepositoryRestriction(t *testing.T) {
	s := Scope{Account: "owner", Space: "private", Execution: true, Repository: "a"}
	if !s.AllowsRepository("a") || s.AllowsRepository("b") {
		t.Fatal("fixed grant must remain restricted to its original repository")
	}
	s.PerCollaboration = true
	if s.Valid() {
		t.Fatal("ambiguous grant")
	}
	s.Repository, s.PerCollaboration = "", false
	if s.Valid() {
		t.Fatal("missing repository must not implicitly expand an existing grant")
	}
}

type sourceTransport func(*http.Request) (*http.Response, error)

func (f sourceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSavedWorkerFailure(t *testing.T) {
	for _, err := range []error{errors.New(ErrMemberHistoryMissing.Error()), errors.Join(ErrMemberHistoryMissing, context.DeadlineExceeded)} {
		if TurnFailure(err) != "worker_turn_failed" {
			t.Fatal("diagnostic certified an unopened resume")
		}
	}
	for diagnostic, want := range map[string]string{
		"worker_snapshot_invalid": "worker_snapshot_invalid",
		"remote Codex turn failed; inspect original device and operation": "worker_turn_failed",
		"worker_snapshot_invalid: private/path":                           "",
	} {
		if got := FailureCode("DSH member paused; inspect backend failure before continuing\n" + diagnostic + "\ninput_page_pending"); got != want {
			t.Fatal(got)
		}
	}
}

func TestSourceRetry(t *testing.T) {
	snap := Snapshot{Files: Manifest{}}
	var data bytes.Buffer
	if err := snap.WriteArchive(t.Context(), &data); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		want    int
		failure bool
	}{
		{"format rejected", 1, true}, {"recover", 2, false}, {"exhaust", 3, true}, {"revoked", 2, true}, {"wrong digest", 1, true}, {"invalid archive", 1, true}, {"canceled", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				job := Job{ID: rand.Text(), SourceDigest: Digest(snap.Files)}
				if tc.name == "wrong digest" {
					job.SourceDigest = Fingerprint("other")
				}
				attempts, finished := 0, 0
				lostFinish := tc.name == "recover"
				rejectedFinish := tc.name == "revoked"
				var id string
				c := Connector{Origin: "https://example.org", Client: &http.Client{Transport: sourceTransport(func(req *http.Request) (*http.Response, error) {
					defer req.Body.Close()
					var e Event
					if err := json.NewDecoder(req.Body).Decode(&e); err != nil {
						t.Fatal(err)
					}
					w := httptest.NewRecorder()
					switch e.Kind {
					case "claim":
						json.NewEncoder(w).Encode(Reply{Job: &job})
					case "source":
						attempts++
						if id == "" {
							id = e.ID
						}
						if e.Operation != job.ID || id != e.ID || attempts > tc.want {
							t.Fatal("unexpected retry", attempts)
						}
						if tc.name == "format rejected" {
							w.WriteHeader(http.StatusNotAcceptable)
							break
						}
						if tc.name == "revoked" && attempts == 2 {
							w.WriteHeader(401)
							break
						}
						w.Header().Set("Content-Type", ArchiveType)
						if tc.name == "invalid archive" {
							w.Write(data.Bytes()[:data.Len()-1])
							break
						}
						if tc.name == "exhaust" || attempts == 1 && tc.name != "wrong digest" {
							if tc.name == "canceled" {
								cancel()
							}
							res := w.Result()
							res.Body = io.NopCloser(io.MultiReader(bytes.NewReader(data.Bytes()[:data.Len()-1]), iotest.ErrReader(io.ErrUnexpectedEOF)))
							return res, nil
						}
						w.Write(data.Bytes())
					case "finish":
						finished++
						if tc.name == "format rejected" && e.Failure != "worker_snapshot_format" {
							t.Fatal(e.Failure)
						}
						if (e.Failure != "") != tc.failure {
							t.Errorf("unexpected finish: %q", e.Failure)
						}
						if lostFinish && finished == 1 {
							w.WriteHeader(http.StatusServiceUnavailable)
							break
						}
						if rejectedFinish {
							w.WriteHeader(http.StatusUnauthorized)
							break
						}
						json.NewEncoder(w).Encode(Reply{})
					default:
						t.Fatal(e.Kind)
					}
					return w.Result(), nil
				})}}
				c.Execute = func(ctx context.Context, j Job, send Send) (agent.TurnResult, error) {
					_, err := send(ctx, Event{Kind: "source", Receive: func(r io.Reader) error {
						_, err := ReceiveArchive(r, t.TempDir(), j.SourceDigest)
						return err
					}})
					return agent.TurnResult{}, err
				}
				receipts := 0
				c.OnReceipt = func(turn Turn, confirmed bool) {
					receipts++
					if turn.ID != job.ID || confirmed == rejectedFinish {
						t.Fatal(turn, confirmed)
					}
				}
				c.runJob(ctx, Turn{ID: job.ID}, Report{})
				wantFinish := 1
				if lostFinish {
					wantFinish++
				}
				if attempts != tc.want || finished != wantFinish || receipts != 1 {
					t.Fatal(attempts, finished, receipts)
				}
			})
		})
	}
}

func TestConnectionTransitions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var states []bool
		calls := 0
		c := Connector{Origin: "https://example.org", OnConnection: func(online bool) { states = append(states, online) }, Client: &http.Client{Transport: sourceTransport(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			calls++
			w := httptest.NewRecorder()
			switch calls {
			case 3, 4:
				w.WriteHeader(http.StatusServiceUnavailable)
			case 7:
				w.WriteHeader(http.StatusUnauthorized)
			default:
				json.NewEncoder(w).Encode(State{Revision: "1", Recorded: true})
			}
			return w.Result(), nil
		})}}
		if err := c.Run(t.Context()); !errors.Is(err, ErrAuthorization) || len(states) != 3 || !states[0] || states[1] || !states[2] {
			t.Fatal(states, err)
		}
	})
}

// A successful commit removes the operation from sync. Its lost HTTP response
// must be recoverable even after the heartbeat cancels the old job context.
func TestReconcileLostReceipt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		turn := Turn{ID: rand.Text(), Assignment: "original", Reconcile: true}
		recovered, sent, acknowledged := 0, 0, 0
		var first string
		c := Connector{Origin: "https://example.org", Client: &http.Client{Transport: sourceTransport(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			var e Event
			if json.NewDecoder(req.Body).Decode(&e) != nil || e.Kind != "finish" || e.Operation != turn.ID || e.Result.Text != "saved" || e.Failure != "" {
				t.Fatal("unexpected reconciliation event")
			}
			sent++
			if sent == 1 {
				first = Digest(e)
				cancel()
				return nil, io.ErrUnexpectedEOF
			}
			if sent != 2 || Digest(e) != first || req.Context().Err() != nil {
				t.Fatal("lost receipt identity or retry context")
			}
			w := httptest.NewRecorder()
			json.NewEncoder(w).Encode(Reply{})
			return w.Result(), nil
		})}}
		c.Recover = func(got Turn) (agent.TurnResult, error) {
			recovered++
			if got != turn {
				t.Fatal("wrong operation")
			}
			return agent.TurnResult{Text: "saved"}, nil
		}
		c.OnReceipt = func(got Turn, ok bool) {
			if got != turn || !ok {
				t.Fatal("missing confirmation")
			}
			acknowledged++
		}
		c.runJob(ctx, turn, Report{})
		if recovered != 1 || sent != 2 || acknowledged != 1 {
			t.Fatal(recovered, sent, acknowledged)
		}
	})
}

func TestRuntimeReportsOnLegacyServer(t *testing.T) {
	for _, mode := range []string{"named", "default"} {
		t.Run(mode, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			named := mode == "named"
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var q struct {
					Session, Revision string
					Hello             *Hello
					Report            *struct{ Agent, Version, Model, Failure string }
				}
				dec := json.NewDecoder(r.Body)
				dec.DisallowUnknownFields()
				if err := dec.Decode(&q); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				switch r.URL.Path {
				case Prefix + "connect":
					if r.Header.Get(RuntimeHeader) != RuntimeProtocol || r.Header.Get(MemberReadHeader) != "" {
						t.Error("missing independent offer")
					}
				case Prefix + "report":
					if q.Report == nil || named != (q.Report.Failure != "") || !named && q.Report.Version != "test" {
						t.Error("unexpected legacy report", q.Report)
					}
				case Prefix + "wait":
					stop()
				}
				json.NewEncoder(w).Encode(State{Revision: "legacy", Recorded: q.Report != nil})
			}))
			defer ts.Close()
			incompatible := false
			c := Connector{Client: ts.Client(), Origin: ts.URL, Session: rand.Text(), OnIncompatible: func() { incompatible = true }}
			if named {
				c.Runtimes = map[string]Runtime{"work": {}}
			} else {
				c.Probe = func(context.Context, State) Report {
					return Report{Agent: "codex", Version: "test", Images: true, Capabilities: MemberCapabilities{Materials: true}}
				}
			}
			if err := c.Run(ctx); !errors.Is(err, context.Canceled) || incompatible != named {
				t.Fatal(err, incompatible)
			}
		})
	}
}

func TestRuntimeProbesAreIndependent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		login := make(chan struct{})
		good := Report{Agent: "codex", Version: "test", Model: "test", Effort: "low", Images: true, Capabilities: MemberCapabilities{Materials: true}}
		instances := map[string]Runtime{
			"work": {Probe: func(_ context.Context, s State) Report {
				if !s.ModelPreferences || !s.Materials || !s.MemberCapabilities {
					t.Error("named probe lost server capabilities")
				}
				return good
			}},
			"writer": {Backend: Claude, Probe: func(context.Context, State) Report { t.Error("Claude probe without server support"); return Report{} }},
			"other": {Probe: func(context.Context, State) Report {
				<-login
				return Report{Agent: "codex", Failure: "login"}
			}},
		}
		var p runtimeProbes
		p.refresh(t.Context(), instances, State{ModelPreferences: true, Materials: true, MemberCapabilities: true})
		synctest.Wait()
		p.refresh(t.Context(), instances, State{Recorded: true})
		if len(p.reports) != 2 || p.reports["work"] != good || p.reports["other"].Failure != "checking" {
			t.Error("slow login blocked healthy instance", p.reports)
		}
		close(login)
		p.wg.Wait()
		p.refresh(t.Context(), instances, State{Recorded: true})
		if p.reports["work"] != good || p.reports["other"].Failure != "login" {
			t.Fatal("lost independent probe result", p.reports)
		}
	})
}
