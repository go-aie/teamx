package room

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
)

type remoteFactory struct {
	access             *serverAccess
	proxy              *remoteWorker
	device, host, repo string
	worker             func(MemberIdentity) *collaboration.Runner
}
type remoteSession struct {
	Started                                     bool
	Device, Assignment, Instructions, Operation string
	Binding                                     agent.ExecutionBinding
}

func (f remoteFactory) Reference(h agent.Checkpoints, id agent.MemberIdentity, path string) (agent.Reference, bool, error) {
	return agent.SessionReference(h, id, path)
}
func (f remoteFactory) OpenSession(ctx context.Context, h agent.Host, resume bool) (*agent.Session, error) {
	return agent.OpenSession(ctx, f, h, resume)
}
func (m *roomManager) remoteFactoryFor(x *managedCollaboration, id string) *remoteFactory {
	if !x.allowsDevice(id) || !m.ownsRemote(x) {
		return nil
	}
	return &remoteFactory{access: m.config.access, proxy: m.workers.get(id), device: id, host: x.deviceHosts()[id], repo: remoteRepo(x.Definition.Root)}
}
func (f remoteFactory) ready() bool { return f.readyVersion() != "" }
func (f remoteFactory) readyVersion() string {
	if f.proxy == nil || f.access == nil {
		return ""
	}
	s := f.proxy.Status()
	_, err := f.access.authorizeSpace(f.access.subject(), s.Scope.Space)
	if err != nil || s.Scope.Account != f.access.space.OwnerUserID || !readyRemote(s) || s.Device != f.device || s.Hello.Host != f.host || !s.Hello.Scope.AllowsRepository(f.repo) {
		return ""
	}
	return s.Report.Version
}
func (f remoteFactory) InspectRuntime(ctx context.Context, _ agent.Launch) (agent.RuntimeIdentity, error) {
	version := f.readyVersion()
	if version == "" {
		return agent.RuntimeIdentity{}, link.ErrAuthorization
	}
	return agent.RuntimeIdentity{Version: version}, ctx.Err()
}
func readRemote(dir string) (remoteSession, error) {
	var v remoteSession
	err := persistence.ReadJSON(filepath.Join(dir, "remote.json"), &v, 128<<10)
	if err == nil && (v.Binding.Generation != filepath.Base(dir) || v.Device == "" || v.Assignment == "") {
		err = ErrIdentity
	}
	return v, err
}

// The catalog owns this closed Room. Consume only the original assignment's
// durable completion before another turn can replace it.
// This settles the device only. It does not certify any business outcome.
func (m *roomManager) reconcileClosedWorker(opts SessionOptions, generation string) error {
	dir := filepath.Join(filepath.Dir(opts.StatePath), generation)
	v, err := readRemote(dir)
	if err != nil {
		return err
	}
	if v.Binding.MemberIdentity != opts.MemberIdentity {
		return ErrIdentity
	}
	if v.Operation == "" {
		return nil
	}
	p := m.workers.get(v.Device)
	if p == nil {
		return codex.ErrPending
	}
	status := p.Status()
	if v.Binding.UserID != status.Scope.Account || v.Binding.SpaceID != status.Scope.Space {
		return ErrIdentity
	}
	if status.Device != v.Device || !status.Completed(v.Operation, v.Assignment) {
		return codex.ErrPending
	}
	j, err := m.loadCollaborationJournal(opts.RoomIdentity)
	if err != nil {
		return err
	}
	for _, a := range j.Assignments {
		if a.Worker == opts.MemberIdentity && a.ID == v.Assignment && a.Device == v.Device {
			v.Operation = ""
			return m.store.save(filepath.Join(dir, "remote.json"), v, 128<<10)
		}
	}
	return ErrIdentity
}

func (f remoteFactory) CheckResume(dir string) error {
	v, err := readRemote(dir)
	if err == nil && v.Operation != "" && (f.proxy == nil || f.device != v.Device || !f.proxy.Status().Completed(v.Operation, v.Assignment)) {
		return codex.ErrPending
	}
	return err
}
func (f remoteFactory) CheckReset(dir string) error { return f.CheckResume(dir) }
func (f remoteFactory) CheckResumeConfig(l agent.Launch) error {
	v, err := readRemote(l.StateDir)
	if err != nil {
		return err
	}
	if v.Device != f.device || v.Assignment != l.ToolEnv["TEAMX_ASSIGNMENT_ID"] || v.Instructions != link.Fingerprint(l.Instructions) || v.Binding != l.ExecutionBinding {
		return ErrIdentity
	}
	if v.Operation != "" && (f.proxy == nil || !f.proxy.Status().Completed(v.Operation, v.Assignment)) {
		return codex.ErrPending
	}
	return nil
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
	run := f.worker(l.ExecutionBinding.MemberIdentity)
	if run == nil || !run.ManagedCommit() || l.ExecutionToken == "" || run.AssignmentID() != l.ToolEnv["TEAMX_ASSIGNMENT_ID"] || l.ExecutionBinding.Generation != filepath.Base(l.StateDir) {
		return nil, ErrIdentity
	}
	state := remoteSession{Device: f.device, Assignment: run.AssignmentID(), Instructions: link.Fingerprint(l.Instructions), Binding: l.ExecutionBinding}
	if resume {
		if err := f.CheckResumeConfig(l); err != nil {
			return nil, err
		}
		saved, err := readRemote(l.StateDir)
		if err != nil {
			return nil, err
		}
		state.Started = saved.Started
	} else if err := os.Mkdir(l.StateDir, 0700); err != nil {
		return nil, err
	}
	c := &remoteComponent{remoteFactory: f, l: l, run: run, state: state, writer: persistence.NewWriter(persistence.DefaultOperations())}
	return c, c.save()
}
func (*remoteComponent) SupportsImages() bool { return false }
func (c *remoteComponent) Close(ctx context.Context) error {
	if c.state.Operation != "" {
		use, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if c.proxy.WaitSettled(use, c.state.Operation) != nil {
			return codex.ErrPending
		}
		c.state.Operation = ""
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
	return link.Digest([]any{repo, q.RequestID, q.Base, q.Required, parent, job.Assignment, binding, job.SourceDigest})
}

func (c *remoteComponent) RunPage(ctx context.Context, p []agent.ContentBlock, page *agent.RoomPage) (agent.TurnResult, error) {
	var zero agent.TurnResult
	if c.state.Operation != "" {
		return zero, codex.ErrPending
	}
	var base link.Snapshot
	var applied string
	var before codeapi.Changes
	job := link.Job{ToolTiming: true, Resume: c.state.Started, ID: rand.Text(), Assignment: c.state.Assignment, Binding: c.state.Binding, Instructions: c.l.Instructions, Prompt: p}
	if page != nil {
		job.Call = page.Call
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
			if receipt.Parent != v.Parent || receipt.Assignment != job.Assignment || receipt.Generation != job.Binding.Generation || receipt.Device != c.device {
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
	if !c.ready() {
		return zero, link.ErrAuthorization
	}
	c.state.Operation = job.ID
	if err = c.save(); err != nil {
		return zero, err
	}
	// The device owns the Codex turn limit. Allow an extra minute for
	// transport and settlement, independent of the Room's DSH timeout.
	ctx, cancel := context.WithTimeout(ctx, link.TurnTimeout+time.Minute)
	defer cancel()
	t := remoteTurn{remoteComponent: c, base: base, applied: applied, parent: changes.Parent, manifest: link.Digest([]string{job.Parent, job.Binding.Generation}), page: page, confirmed: page == nil}
	defer c.activity.Store(nil)
	result, err := c.proxy.Run(ctx, c.device, job, t.handle)
	// Run has joined the event handlers. A failed turn can otherwise hide
	// the first server-side refusal behind the device's generic failure code.
	if err != nil && t.firstDenial != "" {
		err = fmt.Errorf("%w\n%s", err, t.firstDenial)
	}
	result = link.FinishActivity(result, job.ToolTiming)
	result.ActivitySummary = true
	if t.confirmed && page != nil {
		c.state.Started = true
	}
	if s := c.proxy.Status(); !s.Pending(job.ID) {
		c.state.Operation = ""
		// Run has joined every operation handler. Only a settled job that
		// never asked for this page can safely reuse the input continuation.
		// A missing proof, Started=false or a diagnostic alone proves nothing.
		if err != nil && page != nil && !t.requested && s.Completed(job.ID, job.Assignment) && ctx.Err() == nil {
			err = &inputNotSent{err}
		}
		err = errors.Join(err, c.save())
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
	Device, Assignment, Generation, Parent, Operation, Delivery string
	Revision                                                    uint64
	Input                                                       collaboration.DeliverySubmissionInput
	Undo                                                        link.Delta
}

func (c *remoteComponent) uploadPath() string {
	return filepath.Join(c.l.StateDir, "remote-upload.json")
}

type remoteTurn struct {
	*remoteComponent
	base                       link.Snapshot
	parent, manifest           string
	page                       *agent.RoomPage
	requested, more, confirmed bool
	upload                     *link.Delta
	applied                    string
	checked                    string
	observed                   string
	firstDenial                string
	revision                   uint64
}

func (t *remoteTurn) handle(ctx context.Context, e link.Event) (v link.Reply, err error) {
	if e.Kind == "activity" {
		// Diagnostics may be dropped during maintenance. Never wait for a
		// heartbeat while holding the operation lock for a status update.
		if !t.confirmed || t.more || ctx.Err() != nil || !t.run.Admitted() {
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
	if err := t.run.CheckWorkerAdmission(ctx); err != nil {
		denial := fmt.Errorf("worker operation not applied: %w", err)
		if t.firstDenial == "" {
			t.firstDenial = denial.Error()
		}
		return v, denial
	}
	if t.l.ObserveActivity != nil {
		t.l.ObserveActivity()
	}
	switch e.Kind {
	case "source":
		v.Source = &t.base
		return v, nil
	case "page":
		// Retransmissions with the same event ID reuse the operation receipt.
		if t.page == nil || t.requested || e.Call != t.page.Call {
			return v, ErrIdentity
		}
		t.requested = true
		content, err := t.page.Read(ctx)
		if err != nil {
			t.page = nil // A rejected read cannot accept a later proof.
			return v, err
		}
		t.more = content.More
		v.Page = &content
		return v, nil
	case "proof":
		if t.page == nil || !t.requested || t.confirmed || e.Call != t.page.Call {
			return v, ErrIdentity
		}
		err = t.page.Confirm(ctx, e.Call, e.Body)
		t.confirmed = err == nil
		return v, err
	}
	if !t.confirmed || t.more {
		return v, ErrIdentity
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
		record := uploadReceipt{Device: t.device, Assignment: t.state.Assignment, Generation: t.state.Binding.Generation, Parent: v.Parent, Operation: t.state.Operation, Delivery: req.OperationID, Revision: req.ExpectedRevision, Input: *in, Undo: undo}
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
