package localtasks

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

// Version pins both the publication and its authenticated source.
type Version struct {
	Owner   Owner
	ID      string
	Version uint64
	Digest  string
}

// The slash is forbidden in package IDs, so no item can shadow the root.
const rootID = "/set"

func (v Version) Root() taskapi.TaskRef {
	return taskapi.TaskRef{Provider: "builtin", Instance: v.Owner.Space, Scope: v.ID, NativeID: rootID}
}

type runState struct {
	Intent   string                `json:"intent"`
	Version  uint64                `json:"version"`
	Digest   string                `json:"digest"`
	Room     identity.RoomIdentity `json:"room"`
	Active   map[string]holding    `json:"active"`
	Receipts map[string]receipt    `json:"receipts"`
}

type holding struct {
	Acquire   string          `json:"acquire"`
	Candidate json.RawMessage `json:"candidate,omitempty"`
}

type receipt struct {
	Task       string  `json:"task"`
	Generation uint64  `json:"generation"`
	Action     string  `json:"action"`
	Digest     string  `json:"digest"`
	Claim      string  `json:"claim"`
	Holder     *Holder `json:"holder,omitempty"`
	Binding    string  `json:"binding,omitempty"`
}

type Holder struct {
	Assignment string
	Worker     identity.MemberIdentity
}

func (s *Store) pinned(v Version) (snapshot, *Package, error) {
	st, p, err := s.current(v.Owner, v.ID)
	if err != nil {
		return st, nil, err
	}
	if st.Archived || v.Version != uint64(len(st.Versions)) || v.Digest != st.Versions[v.Version-1] {
		return st, nil, ErrConflict
	}
	if r := st.Run; r != nil && (r.Version != v.Version || r.Digest != v.Digest || r.Active == nil || r.Receipts == nil) {
		return st, nil, ErrConflict
	}
	return st, p, nil
}

// CheckReservation rejects stale confirmations before recording acceptance.
// Reserve repeats the check under the same lock as the write.
func (s *Store) CheckReservation(v Version, intent string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.reservable(v, intent)
	return err
}

func (s *Store) reservable(v Version, intent string) (st snapshot, err error) {
	if intent == "" || len(intent) > 4096 {
		return st, ErrDenied
	}
	st, p, err := s.pinned(v)
	if err != nil {
		return st, err
	}
	if st.Run != nil {
		if st.Run.Intent != intent {
			return st, ErrConflict
		}
		return st, s.writer.Check(true)
	}
	if len(st.Results) != 0 {
		return st, ErrConflict
	}
	for _, t := range p.Tasks {
		if len(t.ID) > 4096 {
			return st, ErrConflict
		}
	}
	return st, nil
}

// Reserve is idempotent only for the original durable creation intent.
func (s *Store) Reserve(v Version, intent string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.reservable(v, intent)
	if err != nil || st.Run != nil {
		return err
	}
	st.Run = &runState{Intent: intent, Version: v.Version, Digest: v.Digest, Active: map[string]holding{}, Receipts: map[string]receipt{}}
	return s.saveRun(&st, false)
}

func (s *Store) Bind(v Version, intent string, room identity.RoomIdentity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, _, err := s.pinned(v)
	if err != nil {
		return err
	}
	if room.RoomID == "" || room.RoomInstance == "" || st.Run == nil || st.Run.Intent != intent {
		return ErrDenied
	}
	if st.Run.Room == room {
		return s.writer.Check(true)
	}
	if st.Run.Room != (identity.RoomIdentity{}) {
		return ErrConflict
	}
	st.Run.Room = room
	return s.saveRun(&st, false)
}

func (s *Store) saveRun(st *snapshot, settling bool) error {
	st.Revision++
	// Leave space to release or complete all 255 active tasks even with
	// maximally escaped task IDs and request IDs. Settlement drops the active key.
	limit := int64(stateLimit)
	if !settling {
		limit /= 2
	}
	return s.save(*st, limit)
}

type Facts struct {
	integration taskapi.TaskRef
	limit       int
	store       *Store
	version     Version
	room        identity.RoomIdentity
}

// A zero Room is for source preview only. Execution reads require exact binding.
func (s *Store) Facts(v Version, room identity.RoomIdentity) Facts {
	return Facts{store: s, version: v, room: room}
}

// WithIntegration binds execution reads and grants to the trusted Room definition.
func (f Facts) WithIntegration(final taskapi.TaskRef, limit int) Facts {
	f.integration, f.limit = final, limit
	return f
}

func (f Facts) read() (snapshot, *Package, View, error) {
	if f.room != (identity.RoomIdentity{}) {
		if err := f.store.writer.Check(true); err != nil {
			return snapshot{}, nil, View{}, err
		}
	}
	st, p, err := f.store.pinned(f.version)
	if err != nil {
		return st, nil, View{}, err
	}
	if f.room != (identity.RoomIdentity{}) && (st.Run == nil || st.Run.Room != f.room) {
		return st, nil, View{}, taskapi.ErrPermissionDenied
	}
	view, err := st.view(p)
	return st, p, view, err
}

func (f Facts) ReadScope(ctx context.Context, q taskapi.Scope) (taskapi.Observation, error) {
	return f.observe(ctx, q, false)
}

func (f Facts) Ready(ctx context.Context, q taskapi.Scope) (taskapi.Observation, error) {
	return f.observe(ctx, q, true)
}

func (f Facts) observe(ctx context.Context, q taskapi.Scope, ready bool) (taskapi.Observation, error) {
	f.store.mu.RLock()
	defer f.store.mu.RUnlock()
	var o taskapi.Observation
	if err := ctx.Err(); err != nil {
		return o, err
	}
	if q.Root != f.version.Root() || q.Limit < 0 {
		return o, taskapi.ErrInvalid
	}
	st, p, v, err := f.read()
	if err != nil {
		return o, err
	}
	o.Root = q.Root
	// When the integration is ready all original tasks are complete. Until
	// then Ready can keep using the package's ordinary ready list.
	derived := f.integration.NativeID == IntegrationID && f.room.RoomInstance != "" && (!ready || st.integrationReady(v))
	if !ready || derived {
		o.Tasks = append(o.Tasks, taskapi.Task{Ref: q.Root, Kind: "epic", Title: p.Title, Body: p.Body, Acceptance: p.Acceptance, DesignDoc: p.DesignDoc, State: taskapi.Open})
	}
	for _, t := range p.Tasks {
		if ready && !derived {
			if _, ok := slices.BinarySearch(v.Ready, t.ID); !ok {
				continue
			}
		}
		o.Tasks = append(o.Tasks, st.fact(q.Root, t))
	}
	if derived {
		var final taskapi.TaskRef
		o, final, err = CodeScope(o, f.integration, f.limit)
		if err != nil || final != f.integration {
			return taskapi.Observation{}, taskapi.ErrConflict
		}
		t := &o.Tasks[len(o.Tasks)-1]
		t.State = st.state(IntegrationID)
		_, t.Claimed = st.Run.Active[IntegrationID]
		if ready {
			o.Tasks = []taskapi.Task{*t}
		}
	}
	if q.Limit > 0 && len(o.Tasks) > q.Limit {
		o.Tasks = o.Tasks[:q.Limit]
		o.Truncated = true
	}
	o.ObservedAt = time.Now().UTC()
	return o, nil
}

func (st snapshot) integrationReady(v View) bool {
	return v.Done == v.Count && len(st.Run.Active) == 0 && st.state(IntegrationID) == taskapi.Open
}

func (st snapshot) state(id string) taskapi.State {
	if id == IntegrationID && st.Run != nil {
		for _, r := range st.Run.Receipts {
			if r.Task == id && r.Action == "complete" {
				return taskapi.Completed
			}
		}
	}
	switch st.Results[id].State {
	case Completed:
		return taskapi.Completed
	case Cancelled:
		return taskapi.NotPlanned
	}
	return taskapi.Open
}

func (st snapshot) fact(root taskapi.TaskRef, t Task) taskapi.Task {
	x := taskapi.Task{Ref: root, Parent: &root, Kind: "task", Title: t.Title, Body: t.Body, Acceptance: t.Acceptance, DesignDoc: t.DesignDoc, State: st.state(t.ID), UpdatedAt: st.Results[t.ID].At}
	x.Ref.NativeID = t.ID
	if st.Run != nil {
		_, x.Claimed = st.Run.Active[t.ID]
	}
	for _, id := range t.DependsOn {
		ref := root
		ref.NativeID = id
		x.Relations = append(x.Relations, taskapi.Relation{Kind: "blocked_by", Target: &ref, State: st.state(id)})
	}
	return x
}

// BoundPackage verifies the publication and run together, including after a
// restart. No Room or member identity is accepted from a package path.
func (s *Store) BoundPackage(v Version, room identity.RoomIdentity) (*Package, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if room.RoomInstance == "" {
		return nil, ErrDenied
	}
	_, p, _, err := s.Facts(v, room).read()
	return p, err
}
