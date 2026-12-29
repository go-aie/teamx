package workerlink

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
)

var ErrUnsettled = errors.New("original worker process settlement unknown")

const SourceTimeout = 5 * time.Minute
const sourceAttempts = 3

const Execute = "codex-turn/v1"

// TurnTimeout bounds one remote Codex turn, including model and tool calls.
const TurnTimeout = time.Hour

// MemberKey freezes one private conversation and generation for a single-slot grant.
func MemberKey(b agent.ExecutionBinding) string {
	if b.Probe || b.UserID == "" || b.SpaceID == "" || b.RoomID == "" || b.RoomInstance == "" || b.AgentID == "" || b.MembershipID == "" || b.Generation == "" {
		return ""
	}
	return "member:" + Digest(b)
}

const MemberCapability = "codex-member/r0"

const PublicationUnknown = "Publication outcome unknown. Stop and reconcile the original message before continuing."

const MemberTools = "room-text/v1"
const NotificationSendTools = "room-notification-send/v1"
const MemberSendTools = "room-send/v1"
const MemberReadTools = "room-read/v1"

// MemberOwner is stable across generation changes. Never use the R0
// single-generation grant as authority for an ordinary member.
func MemberOwner(b agent.ExecutionBinding) string {
	if b.Probe || b.UserID == "" || b.SpaceID == "" || b.RoomID == "" || b.RoomInstance == "" || b.AgentID == "" || b.MembershipID == "" {
		return ""
	}
	b.Generation = ""
	return "member:" + Digest(b)
}
func (t Turn) Owner() string {
	if t.Member != "" {
		return t.Member
	}
	return t.Assignment
}
func validGeneration(g string) bool {
	return g != "" && g != "." && g != ".." && len(g) <= 128 && !strings.ContainsAny(g, "/\\:\x00")
}
func (s Scope) allowsAssignment(id string) bool {
	// Single-slot legacy grants could omit the assignment.
	return !strings.HasPrefix(id, "member:") && (!s.Members || id != "" && (s.PerCollaboration || s.Repository != ""))
}
func (t Turn) ValidOwner(s Scope) bool {
	if t.Runtime != "" {
		if !ValidRuntime(t.Runtime) || s.Member != "" || len(t.Request) != 64 {
			return false
		}
		if t.Member == "" {
			_, err := hex.DecodeString(t.Request)
			return err == nil && t.Generation == "" && t.Assignment != "" && s.allowsAssignment(t.Assignment)
		}
	}
	if t.Member == "" {
		return t.Generation == "" && s.allowsAssignment(t.Assignment) && (s.Member != "" || t.Request == "")
	}
	key, err := hex.DecodeString(strings.TrimPrefix(t.Member, "member:"))
	req, e := hex.DecodeString(t.Request)
	return s.Members && s.Valid() && t.Assignment == "" && validGeneration(t.Generation) && strings.HasPrefix(t.Member, "member:") && err == nil && len(key) == 32 && e == nil && len(req) == 32
}
func (s Scope) AllowsJob(j Job) bool {
	if j.Backend != "" && (j.Backend != Claude || j.Runtime == "" || !s.Members || j.Member == "" || j.Model == "" || j.Effort != "" || !j.BriefActivity) {
		return false
	}
	if j.Runtime != "" && (!ValidRuntime(j.Runtime) || s.Member != "" || j.Member == "" && j.Assignment == "") {
		return false
	}
	unified := j.Tools == UnifiedDMTools && j.Backend == ""
	materials := j.Tools == MemberMaterials && j.Backend == "" && j.Inbox == nil && j.Selection == "" && !j.RunningInput
	if j.Work != "" && (len(j.Work) > 128 || !s.Members || j.Member == "" || !j.BriefActivity || j.Tools != "" && !unified && !materials || j.Previous != nil || j.Selection != "" || j.Recovery != nil) {
		return false
	}
	if j.RunningInput && (!s.Members || j.Member == "" || !j.BriefActivity || j.Backend == Claude && j.Work == "" || j.Tools != "" && !unified || j.Recovery != nil || j.Previous != nil || j.Selection != "" || j.Inbox != nil && *j.Inbox == "") {
		return false
	}
	if j.SelectionRecovery() {
		// The first step only reproves the previous page or receives a
		// new, separately bound Claude projection. No unread body in Job.
		if j.Inbox == nil || *j.Inbox != "" || j.Recovery.PreviousFailure != ErrMemberWorkPending.Error() ||
			j.Selection != AdvanceRoom && (j.Selection != RequiredRoom || !j.Resume) {
			return false
		}
	} else if j.Selection != "" && (j.Inbox == nil || *j.Inbox == "" || j.Recovery != nil || j.Selection != RequiredRoom && j.Selection != AdvanceRoom && j.Selection != OptionalInput) {
		return false
	}
	if j.Inbox != nil {
		if !s.Members || j.Member == "" || j.Tools != "" && !unified && j.Tools != NotificationSendTools || !j.BriefActivity || len(*j.Inbox) > 32<<10 {
			return false
		}
		if *j.Inbox == "" {
			if !j.Resume && !j.SelectionRecovery() || j.Previous != nil {
				return false
			}
		} else if j.Recovery != nil {
			return false
		}
	}
	if j.Tools != "" {
		manual := j.Tools == MemberSendTools
		notification := j.Tools == NotificationSendTools && j.Backend == ""
		if !s.Members || j.Member == "" || !j.BriefActivity || j.Tools != MemberReadTools && !manual && !notification && !materials && !unified {
			return false
		}
		if j.Recovery != nil && !unified && !(materials && j.Resume) && !(notification && j.SelectionRecovery() && j.Resume) {
			return false
		}
	}
	if r := j.Recovery; r != nil {
		// The original transfer contract has an implicit pending exit.
		// A bound resume or automatic transfer names its required exit.
		if r.Released {
			if !s.Members || j.Member == "" || !j.BriefActivity || j.Selection != "" || j.Inbox != nil || j.Call == r.Call ||
				!r.WorkExit().valid() || !validDigest(r.OriginalRole) ||
				r.PreviousFailure != WorkInterrupted && (j.Resume || r.PreviousFailure != ErrMemberHistoryMissing.Error()) {
				return false
			}
		} else if r.Supplemental || j.Resume && r.PreviousFailure != ErrMemberWorkPending.Error() ||
			r.PreviousFailure != "" && r.PreviousFailure != ErrMemberWorkPending.Error() && r.PreviousFailure != ErrMemberHistoryMissing.Error() {
			return false
		}
		if !r.Released && j.CodexPageRecovery() {
			if !s.Members || j.Member == "" || !j.BriefActivity || !validDigest(r.OriginalBody) || !validDigest(r.OriginalRole) || j.Resume && r.OriginalBody != r.ContextDigest {
				return false
			}
		} else if !r.Released && (r.OriginalBody != "" || r.OriginalRole != "" || j.Backend != Claude && !j.Resume) {
			return false
		}
		if j.Previous != nil || !validGeneration(r.Generation) || (r.Generation == j.Binding.Generation) != j.Resume ||
			len(r.Operation) != 26 || r.Operation == j.ID || len(r.Call) != 26 || (r.Call == j.Call) != (j.Resume && !r.Released) || r.Work == "" || !validDigest(r.Request) || !validDigest(r.ContextDigest) {
			return false
		}
	}
	if p := j.Previous; p != nil && (!s.Members || j.Member == "" || !j.Resume || len(p.Call) != 26 || p.Call == j.Call || len(p.BodySHA256) != 64) {
		return false
	}
	if s.Member == "" {
		if j.Member == "" {
			return !j.BriefActivity && s.allowsAssignment(j.Assignment)
		}
		if !s.Members || !s.Valid() || s.Account != j.Binding.UserID || s.Space != j.Binding.SpaceID || j.Member != MemberOwner(j.Binding) || !validGeneration(j.Binding.Generation) || j.Assignment != "" || j.Parent != "" || j.SourceDigest != "" || len(j.Call) != 26 || j.Instructions == "" {
			return false
		}
		for _, b := range j.Prompt {
			if b.Type != "text" || len(b.Data) > 0 || b.MIMEType != "" {
				return false
			}
		}
		return true
	}
	return s.Valid() && s.Account == j.Binding.UserID && s.Space == j.Binding.SpaceID && s.Member == j.Member && s.Member == MemberKey(j.Binding) &&
		j.Assignment == "" && j.Parent == "" && j.SourceDigest == "" && len(j.Call) == 26 && j.Instructions != ""
}

// MemberRecovery binds the exact original exit. Only pre-release resumes
// reprove the original call in place. Released work and replacement
// generations use an independent call for their read-only projection.
type MemberRecovery struct {
	Released, Supplemental bool `json:",omitempty"`
	// Digests of the original page and frozen instructions.
	OriginalBody, OriginalRole                                string `json:",omitempty"`
	PreviousFailure                                           string `json:",omitempty"`
	Operation, Request, Generation, Work, Call, ContextDigest string
}

func (r MemberRecovery) WorkExit() *WorkExit {
	if !r.Released {
		return nil
	}
	return &WorkExit{Work: r.Work, Call: r.Call, Body: r.OriginalBody, Supplemental: r.Supplemental}
}

func (r MemberRecovery) ExitFailure() string {
	if r.PreviousFailure != "" {
		return r.PreviousFailure
	}
	return ErrMemberWorkPending.Error()
}

func validDigest(s string) bool {
	_, err := hex.DecodeString(s)
	return len(s) == 64 && err == nil
}

const (
	RequiredRoom  = "room"
	AdvanceRoom   = "advance"
	OptionalInput = "choose"
)

// A fresh Call is issued only after the previous page has settled.
type InboxStep struct {
	Call, Directory, Selection string
}

func (j Job) AllowsMaterials() bool {
	return j.Tools == MemberMaterials || j.Tools == UnifiedDMTools
}

func (j Job) CodexPageRecovery() bool {
	return j.Backend == "" && j.Selection == "" && j.Recovery != nil
}

func (j Job) SelectionRecovery() bool { return j.Selection != "" && j.Recovery != nil }

// Isolation records loss of the native execution. It never certifies exit.
type Isolation struct{ Request string }

func (*Isolation) Error() string { return "worker_turn_failed" }

type Job struct {
	ClaimSession string `json:"-"`          // local to the locked Worker, outside the request digest
	Work         string `json:",omitempty"` // negotiated original operation only
	RunningInput bool   `json:",omitempty"`
	Selection    string `json:",omitempty"`
	// An empty directory withholds discovery until the original thread
	// reproves the page or a fresh Claude session proves its projection.
	// Legacy jobs omit Inbox entirely and retain their original digest.
	Inbox    *string         `json:",omitempty"`
	Recovery *MemberRecovery `json:",omitempty"`
	Backend  string          `json:",omitempty"`
	Runtime  string          `json:",omitempty"`
	// Omitted on legacy jobs to retain the exact original request digest.
	Model         string            `json:",omitempty"`
	Effort        string            `json:",omitempty"`
	Tools         string            `json:",omitempty"` // empty retains the exact room-text/v1 digest
	Previous      *agent.ClosedPage `json:",omitempty"`
	Member        string            `json:",omitempty"`
	BriefActivity bool              `json:",omitempty"`
	// Older servers strictly decode finish receipts. Send timing only
	// when the server advertised support on this job.
	ToolTiming                                               bool `json:",omitempty"`
	ID, Assignment, Instructions, Call, Parent, SourceDigest string
	Binding                                                  agent.ExecutionBinding
	Prompt                                                   []agent.ContentBlock
	Resume                                                   bool
}
type Event struct {
	IsolationRequest string    `json:",omitempty"`
	Interrupted      *WorkExit `json:",omitempty"`
	Runtime          string    `json:",omitempty"`
	Request          string    `json:",omitempty"`
	// Receive may be called again for a fresh response after a transport error.
	Receive             func(io.Reader) error `json:"-"`
	Revision            uint64
	Operation, ID, Kind string
	Call, Body          string
	Args                []string
	Input               string
	Delta               *Delta
	Checked, Output     string
	Exit                int
	Result              agent.TurnResult
	Failure             string
}

// Delivery stays on the Server. Finish joins the original invocation
// after output. Only Check may be retained for operation-local retries.
type Delivery struct {
	Finish func()
	Check  func(context.Context) (context.Context, func(), error)
}

// RoomUpdate identifies one offered read. No content or receipt travels here.
type RoomUpdate struct {
	Call, Stream string
	Through      uint64
}
type Reply struct {
	Isolation       bool               `json:",omitempty"`
	Update          *RoomUpdate        `json:",omitempty"`
	Next            *InboxStep         `json:",omitempty"`
	Delivery        *Delivery          `json:"-"`
	Page            *agent.PageContent `json:",omitempty"`
	Revision        uint64
	Job             *Job
	Source          *Snapshot `json:"-"`
	Output, Failure string
}
type Send func(context.Context, Event) (Reply, error)
type Executor func(context.Context, Job, Send) (agent.TurnResult, error)

// Only an unsuccessful HTTP body read signals an interrupted transfer.
// A clean EOF with invalid gzip, tar or digest is a source failure.
type sourceBody struct {
	io.Reader
	interrupted bool
}

func (b *sourceBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if err != nil && err != io.EOF {
		b.interrupted = true
	}
	return n, err
}

// Older Workers used the same Room tools alongside a writable native
// environment. Only the claiming Worker knows which execution mode it uses.
const IsolationHeader = "X-TeamX-Codex-Isolation"
const ManagedCodexHeader = "X-TeamX-Managed-Codex"
const ManagedCodexMode = "tools-only/v1"

func (c *Connector) send(ctx context.Context, e Event) (Reply, error) {
	var v Reply
	b, err := json.Marshal(e)
	if err != nil || len(b) > MaxTransfer {
		return v, ErrSource
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.Origin+Prefix+"operation", bytes.NewReader(b))
	if err != nil {
		return v, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("X-Worker-Session", c.Session)
	if e.Kind == "claim" && c.Isolation {
		req.Header.Set(IsolationHeader, "1")
	}
	if e.Kind == "claim" && c.ManagedCodex {
		req.Header.Set(ManagedCodexHeader, ManagedCodexMode)
	}
	client := c.Client
	if e.Kind == "cli" && len(e.Args) == 1 && (membertools.IsRead(e.Args[0]) || membertools.IsSendAction(e.Args[0])) {
		read := *client
		read.Timeout = time.Minute
		client = &read
	}
	if e.Kind == "source" {
		download := *client
		download.Timeout = SourceTimeout
		client = &download
		req.Header.Set("Accept", ArchiveType)
	}
	resp, err := client.Do(req)
	if err != nil {
		return v, errRetry
	}
	defer resp.Body.Close()
	if e.Kind == "source" && resp.StatusCode == http.StatusNotAcceptable {
		return v, ErrSnapshotFormat
	}
	if resp.StatusCode != 200 {
		if retryableStatus(resp.StatusCode) {
			return v, errRetry
		}
		return v, ErrAuthorization
	}
	if e.Kind == "source" {
		if e.Receive == nil || resp.Header.Get("Content-Type") != ArchiveType {
			return v, ErrSource
		}
		body := sourceBody{Reader: resp.Body}
		err = e.Receive(&body)
		if body.interrupted && err == ErrSource {
			return v, errRetry
		}
		return v, err
	}
	b, err = io.ReadAll(io.LimitReader(resp.Body, MaxTransfer+1))
	if err != nil || len(b) > MaxTransfer || json.Unmarshal(b, &v) != nil {
		return v, errRetry
	}
	return v, nil
}
func (c *Connector) runJob(ctx context.Context, t Turn, report Report) {
	id := t.ID
	send := func(ctx context.Context, e Event) (Reply, error) {
		e.Runtime = t.Runtime
		e.Operation = id
		e.ID = rand.Text()
		for attempt := 1; ; attempt++ {
			if err := ctx.Err(); err != nil {
				return Reply{}, err
			}
			v, err := c.send(ctx, e)
			if e.Kind == "activity" || e.Kind == "input_update" || err != errRetry || e.Kind == "source" && attempt >= sourceAttempts {
				return v, err
			}
			select {
			case <-ctx.Done():
				return v, ctx.Err()
			case <-time.After(time.Second):
			}
		}
	}
	var result agent.TurnResult
	var err error
	if t.Reconcile {
		result, err = c.Recover(t)
	} else {
		v, claimErr := send(ctx, Event{Kind: "claim"})
		if claimErr != nil || v.Job == nil || v.Job.Runtime != t.Runtime || v.Job.ID != id || v.Job.Assignment != t.Assignment {
			return
		}
		scope := c.Hello.ExecutionScope()
		if !scope.AllowsJob(*v.Job) || (c.Hello.Scope.Member != "" || t.Member != "" || t.Runtime != "") && Digest(*v.Job) != t.Request || scope.Members && (v.Job.Member != t.Member || t.Member != "" && (v.Job.Binding.Generation != t.Generation || c.Hello.MemberTools != MemberTools)) {
			return
		}
		if (c.Runtimes[t.Runtime].Backend == Claude) != (v.Job.Backend == Claude) || !c.AllowsInput(&report, *v.Job) {
			err = ErrProtocol
		} else {
			if v.Isolation && c.Isolation {
				v.Job.ClaimSession = c.Session
			}
			result, err = c.executor(t.Runtime)(ctx, *v.Job, send)
		}
	}
	if errors.Is(err, ErrUnsettled) {
		return
	}
	e := Event{Kind: "finish", Request: t.Request, Result: result}
	if err != nil {
		e.Failure = TurnFailure(err)
		if isolated, ok := err.(*Isolation); ok {
			e.IsolationRequest = isolated.Request
		}
		if e.Failure == WorkInterrupted {
			e.Interrupted = err.(*WorkExit)
		}
	}
	// The heartbeat can stop advertising a turn as soon as finish commits,
	// even when its response was lost. Retry only the same receipt, including
	// on reconnect, independently of execution cancellation.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	reply, err := send(finish, e)
	if c.OnReceipt != nil {
		c.OnReceipt(t, err == nil && reply.Failure == "")
	}
}

type activeJob struct {
	turn   Turn
	cancel context.CancelFunc
	done   chan struct{}
	timer  *time.Timer
}

type activeJobs map[string]*activeJob

func (jobs activeJobs) stop() {
	for _, a := range jobs {
		a.timer.Stop()
		a.cancel()
	}
	for _, a := range jobs {
		<-a.done
	}
}

func (jobs activeJobs) update(ctx context.Context, c *Connector, turns []Turn, reports map[string]Report) error {
	wanted := make(map[string]Turn, len(turns))
	assignments := make(map[string]bool, len(turns))
	if len(turns) > MaxWorkers {
		return ErrProtocol
	}
	for _, t := range turns {
		if !t.ValidOwner(c.Hello.ExecutionScope()) || len(t.ID) != 26 || assignments[t.Owner()] || wanted[t.ID].ID != "" {
			return ErrProtocol
		}
		if t.Reconcile {
			if c.Recover == nil {
				continue
			}
		} else if c.executor(t.Runtime) == nil || len(turns) > c.Hello.MaxWorkers || c.Hello.MaxWorkers > 1 && t.Owner() == "" {
			return ErrProtocol
		}
		wanted[t.ID] = t
		assignments[t.Owner()] = true
	}
	// Never wait for a canceled process or a receipt upload on the heartbeat
	// loop. Retain its slot until the original goroutine has actually joined.
	busy := make(map[string]bool)
	for id, a := range jobs {
		select {
		case <-a.done:
			a.timer.Stop()
			a.cancel()
			delete(jobs, id)
		default:
			busy[a.turn.Owner()] = true
			if wanted[id] == a.turn {
				a.timer.Reset(20 * time.Second)
			} else {
				a.timer.Stop()
				a.cancel()
			}
			delete(wanted, id)
		}
	}
	for id, t := range wanted {
		// A lowered limit must still allow reconciliation of every old turn.
		if busy[t.Owner()] || !t.Reconcile && len(jobs) >= c.Hello.MaxWorkers {
			continue
		}
		use, cancel := context.WithCancel(ctx)
		a := &activeJob{turn: t, cancel: cancel, done: make(chan struct{}), timer: time.AfterFunc(20*time.Second, cancel)}
		jobs[id] = a
		// Copy before launching. Only the heartbeat owns the mutable inventory.
		report := reports[t.Runtime]
		go func() { defer close(a.done); c.runJob(use, t, report) }()
	}
	return nil
}

// Reject cross-purpose payloads before looking up a cached response.
func (e Event) ValidMemberEvent() bool { return e.ValidForTools(MemberTools) }
func (e Event) ValidForTools(tools string) bool {
	return e.ValidForJob(tools, false, false, false)
}
func (e Event) ValidForJob(tools string, inbox, selection, running bool) bool {
	if e.IsolationRequest != "" && (e.Kind != "finish" || !validDigest(e.IsolationRequest) || e.Failure != "worker_turn_failed" || Digest(e.Result) != Digest(agent.TurnResult{})) {
		return false
	}
	if e.Interrupted != nil || e.Failure == WorkInterrupted {
		if e.Kind != "finish" || e.Interrupted == nil || !e.Interrupted.valid() || e.Failure != WorkInterrupted || Digest(e.Result) != Digest(agent.TurnResult{}) {
			return false
		}
	}
	if e.Delta != nil || e.Checked != "" || e.Revision != 0 || e.Output != "" || e.Exit != 0 || len(e.Call) > 256 {
		return false
	}
	if e.Kind != "finish" && (e.Request != "" || e.Failure != "") {
		return false
	}
	if e.Kind != "activity" && e.Kind != "finish" && Digest(e.Result) != Digest(agent.TurnResult{}) {
		return false
	}
	ordinary := tools == "" || tools == MemberTools || tools == UnifiedDMTools
	if e.Kind == "input_update" {
		return running && ordinary && len(e.Args) == 0 && e.Body == "" && len(e.Call) == 26 && e.Input == ""
	}
	if e.Kind == "inbox_done" || e.Kind == "inbox_page" {
		return selection && inbox && (ordinary || tools == NotificationSendTools) && len(e.Args) == 0 && e.Body == "" && len(e.Call) == 26 && e.Input == ""
	}
	if e.Kind == "inbox_read" || e.Kind == "inbox_list" || e.Kind == "inbox_authorize" {
		return (inbox || running && e.Kind == "inbox_read") && (ordinary || inbox && tools == NotificationSendTools) && len(e.Args) == 0 && e.Body == "" && len(e.Call) == 26 && len(e.Input) <= 128<<10 && (e.Input == "") == (e.Kind == "inbox_authorize")
	}
	if inbox && e.Kind == "page" {
		return false
	}
	if e.Kind != "cli" && (len(e.Args) != 0 || e.Input != "") {
		return false
	}
	if e.Kind != "proof" && e.Body != "" {
		return false
	}
	switch e.Kind {
	case "claim":
		return e.Call == ""
	case "finish", "activity":
		if e.Call != "" || len(e.Result.Events) > MaxActivityEvents || e.Result.Text != "" || e.Result.TextTruncated || len(e.Result.StopReason) > 64 || e.Failure != "" && FailureCode(e.Failure) != e.Failure {
			return false
		}
		if e.Kind == "activity" {
			return Digest(e.Result) == Digest(ToolActivity(e.Result, true))
		}
		return Digest(e.Result) == Digest(FinishActivity(e.Result, true))
	case "authorize":
		return len(e.Call) == 26
	case "page", "proof":
		return len(e.Call) == 26 && len(e.Body) <= 4<<20
	case "cli":
		send := tools == MemberSendTools || tools == NotificationSendTools
		return len(e.Args) == 1 && e.Call != "" && len(e.Input) <= 128<<10 && (membertools.AllowsRoomTextV1(e.Args[0]) || (tools == MemberReadTools || send) && membertools.IsRead(e.Args[0]) || send && membertools.IsSendAction(e.Args[0]))
	}
	return false
}
