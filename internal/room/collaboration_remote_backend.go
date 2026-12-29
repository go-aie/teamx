package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/persistence"
)

var (
	errRemoteIsolated           = errors.New("远端执行中断，旧工作区已隔离。请核对已完成的操作后手动继续")
	errMemberDeviceRevoked      = errors.New("设备已解除绑定，本次执行已中断，工作进度已保留")
	errRemotePublicationUnknown = errors.New(link.PublicationUnknown)
	errRemotePageUnconfirmed    = errors.New("original Room page awaits proof; restore the original session")
)

type remoteFactory struct {
	preferAdvance        func(inputstream.Directory) bool
	choice               remoteChoice
	materials, unifiedDM bool
	memberReads          bool
	memberSends          bool
	member               MemberIdentity
	manager              *roomManager
	input                func() *inputSession
	access               *serverAccess
	proxy                *remoteWorker
	device, host, repo   string
	worker               func(MemberIdentity) *collaboration.Runner
}
type remoteSession struct {
	Isolated bool `json:",omitempty"`
	// Codex registers dynamic tools at thread creation only. Upgrading a
	// device does not add Inbox callbacks to an existing page-only thread.
	CodexInbox                                  bool               `json:",omitempty"`
	Choice                                      remoteChoice       `json:",omitzero"`
	Publication                                 *memberPublication `json:",omitempty"`
	Member                                      string             `json:",omitempty"`
	Host                                        string             `json:",omitempty"`
	Tools                                       string             `json:",omitempty"`
	Request                                     string             `json:",omitempty"`
	Page                                        *memberCheckpoint  `json:",omitempty"`
	Started                                     bool
	Device, Assignment, Instructions, Operation string
	Binding                                     agent.ExecutionBinding
}

func (m *roomManager) remoteFactoryFor(x *managedCollaboration, id string) *remoteFactory {
	if !x.allowsDevice(id) || !m.ownsRemote(x) {
		return nil
	}
	device, runtime := splitTarget(id)
	if runtime != x.DeviceChoices[id].Runtime {
		return nil
	}
	return &remoteFactory{choice: x.DeviceChoices[id], access: m.config.access, proxy: m.workers.get(device), device: device, host: x.deviceHosts()[id], repo: x.Request.remoteRepository()}
}
func (f remoteFactory) memberToolSet() string {
	if f.unifiedDM {
		return link.UnifiedDMTools
	}
	if f.materials {
		return link.MemberMaterials
	}
	if f.memberSends {
		return link.MemberSendTools
	}
	if f.memberReads {
		return link.MemberReadTools
	}
	return link.MemberTools
}
func (f remoteFactory) ready() bool { return f.proxy != nil && f.accepts(f.status()) }

func (f remoteFactory) status() server.Status { return f.proxy.Status().ForRuntime(f.choice.Runtime) }

// Use one live report for both target validation and the caller's version
// or capacity check. The next operation must obtain a fresh report.
func (f remoteFactory) accepts(s server.Status) bool {
	if s.Runtime != f.choice.Runtime || f.access == nil || s.Device != f.device || s.Hello.Host != f.host ||
		s.Scope.Account != f.access.space.OwnerUserID || s.Scope.Space != f.access.space.SpaceID || !readyMemberRuntime(s) || reportedChoice(s).Backend != f.choice.Backend {
		return false
	}
	if _, err := f.access.authorizeSpace(f.access.subject(), s.Scope.Space); err != nil {
		return false
	}
	if f.member != (MemberIdentity{}) {
		return (!f.materials || f.materialsReady(s)) && s.Hello.ExecutionScope().Members && (!f.memberReads || s.MemberRead) && (!f.memberSends || s.MemberInput().ManualSend)
	}
	return f.choice.Backend == "" && s.Hello.Scope.AllowsRepository(f.repo)
}
func (f remoteFactory) InspectRuntime(ctx context.Context, _ agent.Launch) (agent.RuntimeIdentity, error) {
	if f.proxy == nil {
		return agent.RuntimeIdentity{}, link.ErrAuthorization
	}
	s := f.status()
	if !f.accepts(s) {
		return agent.RuntimeIdentity{}, link.ErrAuthorization
	}
	return agent.RuntimeIdentity{Version: s.Report.Version}, ctx.Err()
}

// Only the legacy Codex wire encoding fixes Inbox registrations at thread
// creation. Never infer registration on an existing thread from a new report.
func (v remoteSession) legacyCodexThread() bool {
	return v.Started && v.Choice.Backend == "" && !v.CodexInbox && v.Tools != link.UnifiedDMTools
}

func (v *remoteSession) threadInput(caps link.MemberInput) link.MemberInput {
	if v.legacyCodexThread() {
		return link.MemberInput{}
	} else if !v.Started && v.Choice.Backend == "" && v.Tools == link.MemberTools {
		v.CodexInbox = caps.Inbox
	}
	return caps
}

// The native tool registration is fixed at thread creation, including
// after a subscription is disabled. The live subscription grants access.
func (v remoteSession) jobTools() string {
	if v.Tools == link.MemberTools {
		return ""
	}
	if v.Tools == link.MemberSendTools && v.CodexInbox {
		return link.NotificationSendTools
	}
	return v.Tools
}

func readRemote(dir string) (remoteSession, error) {
	var v remoteSession
	err := persistence.ReadJSON(filepath.Join(dir, "remote.json"), &v, 128<<10)
	if err != nil {
		return v, err
	}
	if v.CodexInbox && (v.Choice.Backend != "" || v.Member == "" || v.Tools != link.MemberTools && v.Tools != link.MemberSendTools) {
		return v, ErrIdentity
	}
	if v.Isolated && (len(v.Operation) != 26 || v.Choice.Backend != "") {
		return v, ErrIdentity
	}
	if !v.Choice.memberValid() || v.Member == "" && !v.Choice.valid() || v.Binding.Generation != filepath.Base(dir) || v.Device == "" {
		return v, ErrIdentity
	}
	if v.Member != "" || v.Choice.Runtime != "" {
		if (v.Operation == "") != (v.Request == "") || v.Operation != "" && (len(v.Operation) != 26 || !validWorkerID(v.Request)) {
			return v, ErrIdentity
		}
	} else if v.Request != "" {
		return v, ErrIdentity
	}
	if v.Member != "" {
		unified := v.Tools == link.UnifiedDMTools
		ordinary := v.Tools == link.MemberTools || unified
		if unified && v.Choice.Backend != "" || v.Assignment != "" || v.Member != link.MemberOwner(v.Binding) || v.Host == "" ||
			!ordinary && v.Tools != link.MemberMaterials && v.Tools != link.MemberReadTools && v.Tools != link.MemberSendTools {
			return v, ErrIdentity
		}
		if p := v.Page; p != nil {
			notices := v.jobTools() == link.NotificationSendTools
			if !p.valid() || p.Inbox && !ordinary && !notices ||
				p.FirstBody != "" && !unified || unified && p.AfterWork && p.FirstBody == "" {
				return v, ErrIdentity
			}
			if p.PendingOperation != "" {
				// A sending thread may only resume the original Inbox selection.
				resumable := v.Tools == link.MemberMaterials && !p.Selecting || ordinary && (!v.legacyCodexThread() || p.Selecting) || notices && p.Selecting && p.Inbox
				if !resumable || v.Operation != "" || !v.Started || v.Publication != nil {
					return v, ErrIdentity
				}
			}
		}
		if p := v.Publication; p != nil {
			// Unified input keeps committed messages in the published segments.
			room, err := readPublishedRoom(filepath.Join(dir, "..", "..", ".."), v.Binding.RoomIdentity)
			if v.Operation != "" && v.Operation != p.Operation || v.Page != nil && v.Page.Interrupted != nil && p.Operation != v.Page.Interrupted.Operation || err != nil || !p.committed(room, v.Binding.MemberIdentity) {
				return v, fmt.Errorf("%w (%s)", errRemotePublicationUnknown, p.ID)
			}
			v.Publication = nil
		}
	} else if v.Assignment == "" || v.Publication != nil || v.Host != "" || v.Tools != "" || v.Page != nil {
		err = ErrIdentity
	}
	return v, err
}

// The catalog owns this closed Room. Match the original execution before
// releasing its reservation. Business receipts are checked separately.
func (m *roomManager) reconcileClosedWorker(opts SessionOptions, generation string, runner RunnerConfig) error {
	dir := filepath.Join(filepath.Dir(opts.StatePath), generation)
	v, err := readRemote(dir)
	if err != nil {
		return err
	}
	if v.Binding.MemberIdentity != opts.MemberIdentity {
		return ErrIdentity
	}
	// The caller matched the entire roster against the frozen configuration.
	// Assignment workers take their device from the journal below.
	if (v.Member != "") != (runner.Device != "") {
		return ErrIdentity
	}
	if v.Member != "" && (runner.Kind != v.Choice.runnerKind() || runner.Runtime != v.Choice.Runtime || runner.Device != v.Device || runner.Host != v.Host ||
		runner.UnifiedDM != (v.Tools == link.UnifiedDMTools) || runner.MemberMaterials != (v.Tools == link.MemberMaterials || v.Tools == link.UnifiedDMTools) ||
		runner.MemberReads != (v.Tools == link.MemberReadTools || v.Tools == link.MemberSendTools) || runner.MemberSends != (v.Tools == link.MemberSendTools)) {
		return ErrIdentity
	}
	if v.Member == "" && v.Operation != "" {
		j, err := m.loadCollaborationJournal(opts.RoomIdentity)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(j.Assignments, func(a collaborationMemberRecord) bool {
			return a.Worker == opts.MemberIdentity && a.ID == v.Assignment && a.Device == v.Device && a.Runtime == v.Choice.Runtime
		}) {
			return ErrIdentity
		}
	}
	if v.Operation == "" || v.Isolated {
		return nil
	}
	p := m.workers.get(v.Device)
	if p == nil {
		return agent.ErrExitPending
	}
	status := p.Status()
	if v.Binding.UserID != status.Scope.Account || v.Binding.SpaceID != status.Scope.Space {
		return ErrIdentity
	}
	if v.isolated(status) {
		v.Isolated = true
		return m.store.save(filepath.Join(dir, "remote.json"), v, 128<<10)
	}
	if status.Device != v.Device || !v.completed(status) && !v.interrupted(status) {
		return agent.ErrExitPending
	}
	v.Operation, v.Request = "", ""
	return m.store.save(filepath.Join(dir, "remote.json"), v, 128<<10)
}

func (v remoteSession) isolated(s server.Status) bool {
	owner := v.Assignment
	if v.Member != "" {
		if !v.matchesMemberDevice(s) {
			return false
		}
		owner = v.Member
	}
	return v.Choice.Backend == "" && v.Device == s.Device && v.Binding.UserID == s.Scope.Account && v.Binding.SpaceID == s.Scope.Space &&
		s.MatchesRequest(v.Operation, v.Choice.Runtime, v.Request) && s.Isolated(v.Operation, owner, v.Binding.Generation)
}

func (f remoteFactory) CheckResume(dir string) error {
	v, err := readRemote(dir)
	if err != nil {
		return err
	}
	return f.checkSettled(v, true)
}
func (f remoteFactory) checkSettled(v remoteSession, resume bool) error {
	if f.device != "" && (v.Device != f.device || v.Choice.Runtime != f.choice.Runtime || v.Choice.Backend != f.choice.Backend) {
		return ErrIdentity
	}
	if v.Operation == "" {
		return nil
	}
	if v.Isolated || f.proxy != nil && v.isolated(f.proxy.Status()) {
		if resume {
			return errRemoteIsolated
		}
		return nil
	}
	if f.proxy == nil || f.device != v.Device {
		return agent.ErrExitPending
	}
	s := f.proxy.Status()
	if v.interrupted(s) {
		if resume {
			return errMemberDeviceRevoked
		}
		return nil
	}
	if !v.completed(s) {
		return agent.ErrExitPending
	}
	return nil
}
func (f remoteFactory) CheckReset(dir string) error {
	v, err := readRemote(dir)
	if err != nil {
		return err
	}
	if v.Page != nil && !v.Page.Confirmed {
		return errRemotePageUnconfirmed
	}
	return f.checkSettled(v, false)
}

// Only later member rotations may adopt a new device default. The first
// generation and all assignments remain bound to the confirmed destination.
func (v remoteSession) matchesChoice(approved remoteChoice) bool {
	return v.Choice == approved || v.Choice.Backend == approved.Backend && v.Choice.Runtime == approved.Runtime && v.Member != "" && v.Binding.Generation != dshStateDir("session.json")
}

func (f remoteFactory) CheckResumeConfig(l agent.Launch) error {
	v, err := readRemote(l.StateDir)
	if err != nil {
		return err
	}
	if !v.matchesChoice(f.choice) {
		return ErrIdentity
	}
	if (v.Member != "") != (f.member != (MemberIdentity{})) || v.Member != "" && (v.Tools != f.memberToolSet() || v.Host != f.host || v.Binding.MemberIdentity != f.member) || v.Device != f.device || v.Assignment != l.ToolEnv["TEAMX_ASSIGNMENT_ID"] || v.Instructions != link.Fingerprint(l.Instructions) || v.Binding != l.ExecutionBinding {
		return ErrIdentity
	}
	return f.checkSettled(v, true)
}

type remoteComponent struct {
	activity atomic.Pointer[agent.TurnResult]
	remoteFactory
	l      agent.Launch
	run    *collaboration.Runner
	state  remoteSession
	writer *persistence.Writer
}

func (c *remoteComponent) save() error {
	return c.writer.Save(filepath.Join(c.l.StateDir, "remote.json"), c.state, 128<<10)
}
func (f remoteFactory) Open(ctx context.Context, l agent.Launch, resume bool) (agent.Component, error) {
	if _, err := f.InspectRuntime(ctx, l); err != nil {
		return nil, err
	}
	if l.ExecutionBinding.UserID != f.access.space.OwnerUserID || l.ExecutionBinding.SpaceID != f.access.space.SpaceID {
		return nil, ErrIdentity
	}
	if l.ExecutionToken == "" || l.ExecutionBinding.Generation != filepath.Base(l.StateDir) {
		return nil, ErrIdentity
	}
	var run *collaboration.Runner
	state := remoteSession{Device: f.device, Instructions: link.Fingerprint(l.Instructions), Binding: l.ExecutionBinding}
	if f.member != (MemberIdentity{}) {
		if f.input == nil || l.ExecutionBinding.MemberIdentity != f.member || l.ToolEnv["TEAMX_ASSIGNMENT_ID"] != "" {
			return nil, ErrIdentity
		}
		state.Member, state.Host, state.Tools = link.MemberOwner(l.ExecutionBinding), f.host, f.memberToolSet()
		if state.Member == "" {
			return nil, ErrIdentity
		}
	} else {
		if f.worker == nil {
			return nil, ErrIdentity
		}
		run = f.worker(l.ExecutionBinding.MemberIdentity)
		if run == nil || !run.ManagedCommit() || run.AssignmentID() != l.ToolEnv["TEAMX_ASSIGNMENT_ID"] {
			return nil, ErrIdentity
		}
		state.Assignment = run.AssignmentID()
	}
	if resume {
		if err := f.CheckResumeConfig(l); err != nil {
			return nil, err
		}
		saved, err := readRemote(l.StateDir)
		if err != nil {
			return nil, err
		}
		state.Started, state.Page, state.Choice = saved.Started, saved.Page, saved.Choice
		state.CodexInbox = saved.CodexInbox
	} else {
		s := f.status()
		if !f.accepts(s) {
			return nil, link.ErrAuthorization
		}
		state.Choice = reportedChoice(s)
		if !state.matchesChoice(f.choice) {
			return nil, errors.New("设备模型或推理强度已变化，请恢复确认时的配置后重连")
		}
		if err := os.Mkdir(l.StateDir, 0700); err != nil {
			return nil, err
		}
	}
	c := &remoteComponent{remoteFactory: f, l: l, run: run, state: state, writer: persistence.NewWriter(persistence.DefaultOperations())}
	return c, c.save()
}
func (c *remoteComponent) SupportsImages() bool { return c.acceptsMaterial(true) }
func (c *remoteComponent) Close(ctx context.Context) error {
	if c.state.Operation != "" {
		use, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if c.proxy.WaitSettled(use, c.state.Operation) != nil {
			return agent.ErrExitPending
		}
		status := c.proxy.Status()
		if c.state.isolated(status) {
			// A takeover may arrive after Run has lost its waiter.
			if !c.state.Isolated {
				c.state.Isolated = true
				if err := c.save(); err != nil {
					return errors.Join(errRemoteIsolated, err)
				}
				return &settledBackendClose{errors.Join(errBackendDisabled, errRemoteIsolated)}
			}
			return nil
		}
		if c.state.interrupted(status) {
			// Keep the original request and any unresolved publication intact.
			return nil
		}
		if !c.state.completed(status) {
			return agent.ErrExitPending
		}
		c.state.Operation, c.state.Request = "", ""
		return c.save()
	}
	return nil
}
func (c *remoteComponent) Activity() (agent.TurnResult, bool) {
	if r := c.activity.Load(); r != nil {
		return *r, true
	}
	return agent.TurnResult{}, false
}

func (c *remoteComponent) RunPrompt(ctx context.Context, p []agent.ContentBlock) (agent.TurnResult, error) {
	return c.RunPage(ctx, p, nil)
}

// The assignment owns the workspace across session rotations. Use the
// original generation's encoding so existing first-turn edits survive an
// upgrade. The actual job, check proofs and upload receipts remain session-bound.
func remoteWorkspaceParent(repo string, q codeapi.PrepareRequest, parent string, job link.Job) string {
	binding := job.Binding
	binding.Generation = dshStateDir("session.json")
	parts := []any{repo, q.RequestID, q.Base, q.Required, parent, job.Assignment, binding, job.SourceDigest}
	if job.Runtime != "" {
		parts = append(parts, job.Runtime)
	}
	return link.Digest(parts)
}

func (c *remoteComponent) RunPage(ctx context.Context, p []agent.ContentBlock, page *agent.RoomPage) (agent.TurnResult, error) {
	var zero agent.TurnResult
	// A cancelled turn may settle after Run returned. Reuse the live
	// component only with the same receipt required for a cold resume.
	if c.state.Member != "" && c.state.Operation != "" && c.state.Publication == nil && c.state.completed(c.proxy.Status()) {
		c.state.Operation, c.state.Request = "", ""
	}
	if c.state.Publication != nil {
		return zero, errRemotePublicationUnknown
	}
	if c.state.Operation != "" {
		return zero, agent.ErrExitPending
	}
	var base link.Snapshot
	var applied string
	var before codeapi.Changes
	job := link.Job{Runtime: c.state.Choice.Runtime, ToolTiming: true, Resume: c.state.Started, ID: rand.Text(), Assignment: c.state.Assignment, Binding: c.state.Binding, Instructions: c.l.Instructions, Prompt: p}
	if page != nil {
		job.Call = page.Call
	}
	if c.state.Member != "" {
		job.Member, job.BriefActivity = c.state.Member, true
		t := remoteTurn{remoteComponent: c, page: page}
		if err := t.prepareMember(ctx, &job); err != nil {
			return zero, err
		}
		return t.dispatch(ctx, job)
	}
	changes, err := c.run.WithWorkspace(ctx, func(_ context.Context, q codeapi.PrepareRequest, v codeapi.Changes) error {
		before = v
		if q.Directory != c.l.Workspace || v.Excluded != 0 {
			return link.ErrSource
		}
		var e error
		base, e = link.Scan(q.Directory, true)
		if e != nil {
			return e
		}
		if len(v.Files) > 0 {
			var receipt uploadReceipt
			if err := persistence.ReadJSON(c.uploadPath(), &receipt, link.MaxTransfer); err != nil {
				return link.ErrSource
			}
			if receipt.Parent != v.Parent || receipt.Assignment != job.Assignment || receipt.Generation != job.Binding.Generation || receipt.Runtime != job.Runtime || receipt.Device != c.device {
				return link.ErrSource
			}
			applied = link.Digest(base.Files)
			base, e = base.Target(receipt.Undo)
			if e != nil {
				return e
			}
		}
		job.SourceDigest = link.Digest(base.Files)
		job.Parent = remoteWorkspaceParent(c.repo, q, v.Parent, job)
		return e
	})
	if err != nil {
		return zero, err
	}
	if changes.Digest != before.Digest || changes.Parent != before.Parent || changes.Excluded != 0 {
		return zero, link.ErrSource
	}
	if !job.Resume && page == nil {
		// A fresh Codex thread requires a proven page. Reuse the saved
		// assignment and checkpoint without consuming the Room input twice.
		v := c.run.Snapshot()
		if v.WorkID == "" || v.HandoffSeq == 0 || v.HandoffText == "" || v.Assignment.ID != job.Assignment {
			return zero, ErrIdentity
		}
		body, e := json.Marshal(map[string]any{"assignment": v.HandoffText, "checkpoint": v.Checkpoint, "constraints": v.Constraints})
		if e != nil {
			return zero, e
		}
		job.Call = rand.Text()
		page = &agent.RoomPage{Call: job.Call, Read: func(ctx context.Context) (agent.PageContent, error) {
			return agent.PageContent{Body: string(body)}, ctx.Err()
		}, Confirm: func(ctx context.Context, call, received string) error {
			if call != job.Call || received != string(body) {
				return ErrIdentity
			}
			return ctx.Err()
		}}
	}
	t := remoteTurn{remoteComponent: c, base: base, applied: applied, parent: changes.Parent, manifest: link.Digest([]string{job.Parent, job.Binding.Generation}), page: page, confirmed: page == nil}
	return t.dispatch(ctx, job)
}
func (t *remoteTurn) dispatch(ctx context.Context, job link.Job) (agent.TurnResult, error) {
	c, page := t.remoteComponent, t.page
	t.trackWork = job.Work != ""
	t.releasedRecovery = job.Recovery != nil && job.Recovery.Released
	var zero agent.TurnResult
	var err error
	if c.proxy == nil {
		return zero, link.ErrAuthorization
	}
	s := c.status()
	if job.Runtime != c.choice.Runtime || !c.accepts(s) {
		return zero, link.ErrAuthorization
	}
	if !job.Resume && c.state.Choice != reportedChoice(s) {
		return zero, errors.New("设备模型或推理强度与已确认的会话不符，请恢复原配置后重连")
	}
	if c.state.Choice.Backend != "" {
		job.Backend, job.Model = c.state.Choice.Backend, c.state.Choice.Model
	} else if s.Report.Effort != "" {
		choice := c.state.Choice.effective()
		job.Model, job.Effort = choice.Model, choice.Effort
	} else if c.state.Choice != (remoteChoice{}) {
		return zero, errors.New("请升级原设备的 TeamX Worker，以核对已有会话的模型和推理强度")
	}
	// Reject a changed runtime or missing exit before clearing the original
	// association. The proxy checks again under its reservation lock.
	if !s.AllowsMemberInput(job) {
		return zero, link.ErrAuthorization
	}
	// Keep the original association only in this invocation while the
	// bound resume is running. A crash cannot inherit its release decision.
	var pendingPage string
	if p := c.state.Page; p != nil {
		pendingPage = p.PendingPage
		p.PendingOperation, p.PendingRequest, p.PendingPage = "", "", ""
	}
	c.state.Operation = job.ID
	if job.Member != "" || job.Runtime != "" {
		c.state.Request = link.Digest(job)
	}
	if err = c.save(); err != nil {
		return zero, err
	}
	// The device owns the Codex turn limit. Allow an extra minute for
	// transport and settlement, independent of the Room's DSH timeout.
	ctx, cancel := context.WithTimeout(ctx, link.TurnTimeout+time.Minute)
	defer cancel()
	defer c.activity.Store(nil)
	var result agent.TurnResult
	if job.Member != "" {
		authorize := t.memberAuthorized
		if job.Recovery != nil || t.isolatedRecovery {
			authorize = t.authorizeMemberRecovery
		}
		result, err = c.proxy.RunMember(ctx, c.device, job, t.handle, authorize)
	} else {
		result, err = c.proxy.Run(ctx, c.device, job, t.handle)
	}
	// Run has joined the event handlers. A failed turn can otherwise hide
	// the first server-side refusal behind the device's generic failure code.
	if err != nil && t.firstDenial != "" {
		err = fmt.Errorf("%w\n%s", err, t.firstDenial)
	}
	if c.state.Publication != nil && job.Work != "" {
		// A lost Room acknowledgement can still have a committed original ID.
		if saved, e := readRemote(c.l.StateDir); e == nil && saved.Operation == job.ID && saved.Request == c.state.Request && saved.Publication == nil {
			c.state.Publication = nil
		}
	}
	if c.state.Publication != nil {
		err = errors.Join(err, errRemotePublicationUnknown)
	}
	result = link.FinishActivity(result, job.ToolTiming)
	result.ActivitySummary = true
	if t.confirmed && page != nil {
		c.state.Started = true
	}
	if settled := c.status(); c.state.isolated(settled) {
		c.state.Isolated = true
		return result, errors.Join(errBackendDisabled, errRemoteIsolated, err, c.save())
	} else if c.state.interrupted(settled) {
		// All callbacks have joined. Close the disabled Session now, without
		// turning revocation into a receipt that could authorize recovery.
		return result, errors.Join(errBackendDisabled, errMemberDeviceRevoked, err, c.save())
	} else if !settled.Pending(job.ID) {
		completed := c.state.completed(settled)
		before, after := s.MemberInput(), settled.MemberInput()
		exitMatches := func(failure error) bool {
			return settled.MemberExitMatches(job.Member, link.MemberRecovery{
				Operation: job.ID, Request: c.state.Request, Generation: job.Binding.Generation, PreviousFailure: failure.Error(),
			})
		}
		if err == link.ErrMemberHistoryMissing && job.Resume && job.Recovery != nil && job.Recovery.Released && completed && exitMatches(err) && !t.requested && !t.usedTool && ctx.Err() == nil {
			x := c.state.Page.Interrupted
			x.Operation, x.Request, x.Missing = job.ID, c.state.Request, true
			err = errMemberHistoryMissing
		}
		if err == link.ErrMemberHistoryMissing && !job.SelectionRecovery() && job.Resume && job.Recovery != nil && pendingPage != "" &&
			completed && exitMatches(err) &&
			!t.confirmed && !t.usedTool && ctx.Err() == nil && c.state.Page != nil {
			p := c.state.Page
			p.PendingOperation, p.PendingRequest, p.PendingPage = job.ID, c.state.Request, pendingPage
			err = errMemberHistoryMissing
		}
		if t.selection != "" && err == link.ErrMemberWorkPending && completed && !t.usedTool && ctx.Err() == nil &&
			job.Recovery == nil && before.SelectionRecovery && after.SelectionRecovery && c.state.Page != nil &&
			exitMatches(err) && t.rememberSelection(ctx) {
			err = &memberWorkPending{err}
		}
		if t.selection == "" && !t.releasedRecovery && err == link.ErrMemberWorkPending && completed && t.confirmed && !t.more && !t.usedTool && ctx.Err() == nil && c.state.Page != nil && !c.state.Page.AfterWork && c.state.Page.Confirmed && c.state.Page.Work != "" {
			c.state.Page.Interrupted = nil
			if (before.Transfer && after.Transfer && job.Tools == "" && !job.Resume || t.materials && before.Materials && after.Materials) && exitMatches(err) && job.Recovery == nil && t.input().service.isDirect {
				t.rememberUnreleasedPage(ctx)
			}
			err = &memberWorkPending{err}
		}
		if _, ok := err.(*link.WorkExit); ok && completed && job.Work != "" && c.state.matchesInterruptedExit(settled) {
			if e := t.settleInterrupted(ctx); e != nil {
				err = errors.Join(err, e)
			} else {
				err = errMemberWorkInterrupted
			}
		}
		if job.Member != "" && err == nil && t.confirmed && !t.more {
			c.state.Page = nil
		}
		c.state.Operation, c.state.Request = "", ""
		// Run has joined every operation handler. Only a settled job that
		// never asked for this page can safely reuse the input continuation.
		// A missing proof, Started=false or a diagnostic alone proves nothing.
		if err != nil && job.Recovery == nil && page != nil && !t.requested && (t.selection == "" || c.state.Page == nil) && completed && ctx.Err() == nil {
			err = &inputNotSent{err}
		}
		err = errors.Join(err, c.save())
	} else if settled.IsolationPending(job.ID) && ctx.Err() == nil {
		// Reconciliation still owns the slot. Join a late receipt in Close.
		err = errors.Join(errBackendDisabled, err)
	} else if job.Member != "" && errors.Is(err, context.Canceled) {
		// A local cancellation does not prove that the device has stopped.
		err = errors.Join(err, c.Close(context.WithoutCancel(ctx)))
	}
	if !t.confirmed && err == nil {
		err = ErrIdentity
	}
	return result, err
}

// Retain the original report and only the changed baseline files. If the
// Server stops between apply and admission, compare the entire target before
// reconstructing the original manifest. Never replay a submission here.
type uploadReceipt struct {
	Runtime                                                     string `json:",omitempty"`
	Device, Assignment, Generation, Parent, Operation, Delivery string
	Revision                                                    uint64
	Input                                                       collaboration.DeliverySubmissionInput
	Undo                                                        link.Delta
}

func (c *remoteComponent) uploadPath() string {
	return filepath.Join(c.l.StateDir, "remote-upload.json")
}

type remoteTurn struct {
	previousReplies []agentRoomMessage
	*remoteComponent
	base                                 link.Snapshot
	parent, manifest                     string
	page                                 *agent.RoomPage
	releasedRecovery, isolatedRecovery   bool
	inbox, runningInput, trackWork       bool
	update                               *link.RoomUpdate
	selection, rootCall, remainingStream string
	selected                             bool
	requested, more, confirmed, usedTool bool
	upload                               *link.Delta
	applied                              string
	checked                              string
	observed                             string
	firstDenial                          string
	revision                             uint64
}

func (t *remoteTurn) workEnabled() bool {
	return t.confirmed && !t.more && (t.selection == "" || t.selected && t.state.Page != nil && t.state.Page.Confirmed && t.state.Page.Work == t.input().inputWorkID())
}
func (t *remoteTurn) handle(ctx context.Context, e link.Event) (v link.Reply, err error) {
	if t.state.Member != "" {
		if e.Operation != t.state.Operation || !e.ValidForJob(t.state.jobTools(), t.inbox, t.selection != "", t.runningInput) {
			return v, link.ErrAuthorization
		}
	}
	if e.Kind == "activity" {
		// Diagnostics may be dropped during maintenance. Never wait for a
		// heartbeat while holding the operation lock for a status update.
		if !t.workEnabled() || ctx.Err() != nil || t.run != nil && !t.run.Admitted() {
			return v, ErrIdentity
		}
		previous, _ := t.Activity()
		next := link.MergeActivity(previous, e.Result)
		if len(next.Events) == 0 {
			return v, ErrRequest
		}
		next.ActivitySummary = true
		t.activity.Store(&next)
		if t.l.ObserveActivity != nil {
			t.l.ObserveActivity()
		}
		return v, nil
	}
	if t.run != nil {
		if err := t.run.CheckWorkerAdmission(ctx); err != nil {
			denial := fmt.Errorf("worker operation not applied: %w", err)
			if t.firstDenial == "" {
				t.firstDenial = denial.Error()
			}
			return v, denial
		}
	}
	if t.l.ObserveActivity != nil {
		t.l.ObserveActivity()
	}
	switch e.Kind {
	case "source":
		if t.run == nil {
			return v, ErrIdentity
		}
		v.Source = &t.base
		return v, nil
	case "input_update":
		return t.roomUpdate(ctx, e.Call)
	case "inbox_done":
		if t.remainingStream != "" || t.selection != link.OptionalInput || t.selected || t.requested || t.page == nil || t.page.Call != e.Call {
			return v, ErrIdentity
		}
		s := t.input()
		if err = s.mutateInput(ctx, func(r *inputstream.Repository) error {
			return r.FinishSelection(s.execution)
		}); err != nil {
			return v, err
		}
		t.selected, t.confirmed, t.more = true, true, false
		return v, nil
	case "inbox_authorize", "inbox_list":
		if t.selected || t.selection == link.AdvanceRoom {
			return v, ErrIdentity
		}
		if e.Kind == "inbox_authorize" && t.selection != "" && e.Call == t.rootCall && !t.requested && t.page != nil {
			return v, nil
		}
		if !t.inbox || t.page == nil || t.requested || e.Call != t.page.Call {
			return v, ErrIdentity
		}
		if e.Kind == "inbox_authorize" {
			return v, nil
		}
		list, err := t.input().listInputStreams(ctx, []byte(e.Input))
		if err != nil {
			return v, err
		}
		b, err := json.Marshal(list)
		v.Output = string(b)
		return v, err
	case "page", "inbox_read", "inbox_page":
		additional := e.Kind == "inbox_read" && t.update != nil && e.Call == t.update.Call
		if t.selected || !additional && (e.Kind != "page") != t.inbox || (e.Kind == "inbox_page") != (t.selection == link.AdvanceRoom) {
			return v, ErrIdentity
		}
		// Retransmissions with the same event ID reuse the operation receipt.
		if !additional && (t.page == nil || t.requested || e.Call != t.page.Call) {
			return v, ErrIdentity
		}
		if e.Kind == "inbox_read" {
			q, err := inputstream.DecodeStreamRead([]byte(e.Input))
			if err != nil {
				return v, err
			}
			if t.remainingStream != "" && q.Stream != t.remainingStream || t.selection != "" && (q.Stream == roomStreamRef(t.member)) != (t.selection == link.RequiredRoom) {
				return v, ErrIdentity
			}
			if additional {
				if q.Stream != t.update.Stream || !t.canReadUpdate() {
					return v, ErrIdentity
				}
				// The first page stays confirmed. Withhold tools for the
				// additional handoff until the new Call is independently proven.
				t.confirmed = false
				t.input().roomThrough = t.update.Through
			}
			t.page = t.input().workerStreamPage(e.Call, q, roomTextPageBytes)
			if t.selection == link.OptionalInput {
				t.remainingStream = q.Stream
			}
		}
		t.requested = true
		content, err := t.page.Read(ctx)
		if err != nil {
			var unavailable *inputSourceUnavailable
			if t.materials && errors.As(err, &unavailable) {
				t.firstDenial = unavailable.Reason
			}
			t.page = nil // A rejected read cannot accept a later proof.
			return v, err
		}
		if t.state.Member != "" {
			if content.PNG != "" && !t.acceptsMaterial(true) {
				t.page = nil
				return v, link.ErrAuthorization
			}
			var firstBody string
			if prior := t.state.Page; t.unifiedDM && prior != nil && prior.Work == t.input().inputWorkID() &&
				(additional || t.selection == link.OptionalInput && prior.Selecting) {
				firstBody = prior.FirstBody
				if firstBody == "" {
					firstBody = prior.Body
				}
			}
			t.state.Page = &memberCheckpoint{FirstBody: firstBody, AfterWork: additional, Selecting: t.selection != "", Inbox: e.Kind == "inbox_read", Call: e.Call, Body: link.Fingerprint(content.ReceiptBody()), More: content.More, Through: t.input().roomThrough, Work: t.input().inputWorkID()}
			if t.trackWork && !content.More {
				t.state.Page.Interrupted = &memberInterruption{Operation: t.state.Operation, Request: t.state.Request, Turn: t.input().execution.Turn}
			}
			t.state.Started = true
			if err = t.save(); err != nil {
				t.page = nil
				return v, err
			}
		}
		t.more = content.More
		if !t.more {
			t.remainingStream = ""
		}
		v.Page = &content
		return v, nil
	case "proof":
		if t.page == nil || !t.requested || t.confirmed || e.Call != t.page.Call {
			return v, ErrIdentity
		}
		err = t.page.Confirm(ctx, e.Call, e.Body)
		if err == nil && t.state.Member != "" {
			t.state.Page.Confirmed = true
			err = t.save()
		}
		if err == nil && t.unifiedDM && t.more && t.selection == "" && t.input().private != nil {
			// This execution must end without offering optional streams. Leave
			// them unread for the last Room page, not a stalled notification retry.
			s := t.input()
			err = s.mutateInput(ctx, func(r *inputstream.Repository) error { return r.FinishSelection(s.execution) })
		}
		if err == nil && t.selection != "" {
			directory, err := t.input().pendingDirectory(ctx)
			if err != nil {
				return v, err
			}
			mode, err := t.input().roomSelection(ctx)
			if err != nil {
				return v, err
			}
			if mode == link.OptionalInput {
				t.selection = link.OptionalInput
			} else {
				t.selection = link.RequiredRoom
			}
			t.requested = false
			t.page = &agent.RoomPage{Call: rand.Text()}
			v.Next = &link.InboxStep{Call: t.page.Call, Directory: directory, Selection: t.selection}
			return v, nil
		}
		t.confirmed = err == nil
		return v, err
	}
	if !t.workEnabled() {
		return v, ErrIdentity
	}
	if t.state.Member != "" {
		if e.Kind == "authorize" && t.page != nil && (e.Call == t.page.Call && t.selection == "" || e.Call == t.rootCall) {
			if t.releasedRecovery {
				return v, t.input().service.checkSessionBusiness(t.member)
			}
			return v, nil // Proxy checked the live grant under the operation lock.
		}
		t.usedTool = true
		return t.memberCall(ctx, e)
	}
	switch e.Kind {
	case "upload":
		if e.Delta == nil {
			return v, ErrRequest
		}
		if _, err = t.base.Target(*e.Delta); err == nil {
			t.upload = e.Delta
		}
		return v, err
	case "observe":
		if len(e.Checked) != 64 {
			return v, ErrRequest
		}
		t.observed = e.Checked
		t.revision = t.run.Snapshot().Revision
		v.Revision = t.revision
		return v, nil
	case "cli":
		if len(e.Args) == 0 {
			return v, ErrRequest
		}
		check := func([]string) (string, int, error) { return "", -1, ErrRequest }
		if e.Args[0] == "status" && e.Checked != "" {
			if len(e.Args) < 4 || e.Args[1] != "--check" || e.Args[2] != "--" || e.Checked != t.observed || e.Revision != t.revision || len(e.Checked) != 64 || e.Revision != t.run.Snapshot().Revision || len(e.Output) > 32768 {
				return v, ErrConflict
			}
			t.observed = ""
			t.checked = link.Digest([]string{t.manifest, e.Checked})
			v.Output = fmt.Sprintf("%s\nTest exit=%d revision=%d checked_digest=%s\n", e.Output, e.Exit, e.Revision, t.checked)
			if e.Exit != 0 {
				return v, fmt.Errorf("test exit %d", e.Exit)
			}
			return v, nil
		}
		v.Output, err = boundCLI(t.l, func(req *collaborationExecutionRequest) error { return t.apply(ctx, req) })(ctx, e.Args, e.Input, check)
		return v, err
	}
	return v, ErrRequest
}
func (t *remoteTurn) apply(ctx context.Context, req *collaborationExecutionRequest) error {
	d := t.upload
	in := req.Submission
	if d == nil || in == nil || req.OperationID == "" || req.ExpectedRevision != t.run.Snapshot().Revision {
		return ErrConflict
	}
	if err := in.ValidateManaged(); err != nil {
		return err
	}
	if in.CheckedDigest != "" && (in.CheckedDigest != t.checked || t.checked != link.Digest([]string{t.manifest, d.Target})) {
		return errors.New("workspace changed; repeat status --check before submission")
	}
	paths := slices.Clone(d.Remove)
	for n := range d.Put {
		paths = append(paths, n)
	}
	slices.Sort(paths)
	if !slices.Equal(paths, slices.Sorted(slices.Values(in.Paths))) {
		return errors.New("include every changed path exactly once")
	}
	changes, err := t.run.WithWorkspace(ctx, func(use context.Context, q codeapi.PrepareRequest, v codeapi.Changes) error {
		if q.Directory != t.l.Workspace || v.Parent != t.parent || v.Excluded != 0 {
			return link.ErrSource
		}
		current, e := link.Scan(q.Directory, true)
		if e != nil {
			return e
		}
		if link.Digest(current.Files) == d.Target && (d.Base == d.Target || t.applied == d.Target) {
			return nil
		}
		if len(v.Files) > 0 || link.Digest(current.Files) != d.Base {
			return link.ErrSource
		}
		target, e := t.base.Target(*d)
		if e != nil {
			return e
		}
		undo, e := target.Files.Diff(t.base)
		if e != nil {
			return e
		}
		record := uploadReceipt{Runtime: t.state.Choice.Runtime, Device: t.device, Assignment: t.state.Assignment, Generation: t.state.Binding.Generation, Parent: v.Parent, Operation: t.state.Operation, Delivery: req.OperationID, Revision: req.ExpectedRevision, Input: *in, Undo: undo}
		if err := t.writer.Save(t.uploadPath(), record, link.MaxTransfer); err != nil {
			return err
		}
		if err := link.Apply(use, q.Directory, filepath.Join(t.l.StateDir, "upload-"+t.state.Operation), t.base, *d); err != nil {
			return err
		}
		t.applied = d.Target
		return nil
	})
	if err != nil {
		return err
	}
	if len(changes.Files) != len(paths) || changes.Excluded != 0 || changes.Parent != t.parent {
		return link.ErrSource
	}
	for i, f := range changes.Files {
		if f.Path != paths[i] {
			return link.ErrSource
		}
	}
	if in.CheckedDigest != "" {
		in.CheckedDigest = changes.Digest
	}
	return nil
}
