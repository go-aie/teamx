package room

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
)

const (
	remoteOffline    = "设备离线"
	remoteAtCapacity = "名额已满"
)

// Zero preserves the original fixed model and the encoding of old approvals.
type remoteChoice struct {
	Backend string `json:"backend,omitempty"`
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	Runtime string `json:"runtime,omitempty"`
}

func (c remoteChoice) effective() remoteChoice {
	if c == (remoteChoice{}) {
		defaults := codex.DefaultSelection()
		c.Model, c.Effort = defaults.Model, defaults.Effort
	}
	return c
}
func (c remoteChoice) memberValid() bool {
	if c.Backend == link.Claude {
		return link.ValidRuntime(c.Runtime) && validText(c.Model) && len(c.Model) <= 256 && c.Effort == ""
	}
	return c.valid()
}
func (c remoteChoice) valid() bool {
	if c.Backend != "" {
		return false
	}
	if c == (remoteChoice{}) {
		return true
	}
	selection := codex.Selection{Model: c.Model, Effort: c.Effort}
	return validRuntimeID(c.Runtime) && selection.Valid() && (c.Runtime != "" || selection != codex.DefaultSelection())
}
func reportedChoice(s server.Status) remoteChoice {
	if s.Report != nil && s.Report.Agent == link.Claude {
		return remoteChoice{Backend: link.Claude, Runtime: s.Runtime, Model: s.Report.Model}
	}
	if s.Report == nil || s.Report.Effort == "" {
		return remoteChoice{}
	}
	c := remoteChoice{Runtime: s.Runtime, Model: s.Report.Model, Effort: s.Report.Effort}
	if c == (remoteChoice{}).effective() {
		return remoteChoice{}
	}
	return c
}

// Approval keys distinguish instances without changing legacy device keys.
// Only the physical ID participates in authorization and slot accounting.
func targetKey(device, runtime string) string {
	if runtime == "" {
		return device
	}
	return device + "/" + runtime
}
func splitTarget(key string) (string, string) {
	device, runtime, _ := strings.Cut(key, "/")
	return device, runtime
}
func (a collaborationMemberRecord) targetKey() string { return targetKey(a.Device, a.Runtime) }

type remoteDevice struct {
	Device     string       `json:"device,omitempty"` // physical ID for a named target
	Runtime    string       `json:"runtime,omitempty"`
	Choice     remoteChoice `json:"choice,omitzero"`
	Paused     bool         `json:"paused,omitempty"`
	Name       string       `json:"name,omitempty"`
	ID         string       `json:"id"`
	Host       string       `json:"host"`
	Model      string       `json:"model"`
	Reason     string       `json:"reason,omitempty"`
	Online     bool         `json:"online"`
	MaxWorkers int          `json:"max_workers,omitempty"`
	Available  int          `json:"available"`
	occupied   int          // journal occupancy, independent of transient transport capacity
}
type remoteWorker = server.Proxy

func (s collaborationSelection) remoteRepository() string {
	if s.CodePolicy != nil {
		r := s.CodePolicy.Bindings.Repository.Repository
		return r.Provider + "|" + r.Instance + "|" + r.RepositoryID
	}
	return remoteRepo(s.Root)
}

func remoteRepo(ref taskapi.TaskRef) string {
	return ref.Provider + "|" + ref.Instance + "|" + ref.Scope
}

// Caller holds the manager lock through the existing journal reservation.
// A device binding survives a settled pause, including across service restarts.
func (m *roomManager) remoteUsage() map[string]int {
	return m.remoteOccupancy(nil)
}

func (m *roomManager) remoteOccupancy(tasks map[string][]string) map[string]int {
	used := map[string]int{}
	// A claim replaces a transient reservation for the same owner. On
	// restart only the durable proxy turn remains.
	reserved := map[string]string{}
	// Read transient reservations first. They may disappear concurrently
	// only after Proxy.Run has published its durable obligation or returned.
	m.memberSlots.Range(func(k, v any) bool { reserved[k.(string)] = v.(string); used[v.(string)]++; return true })
	for device := range m.workers.hosts() {
		if p := m.workers.get(device); p != nil {
			for owner := range p.Status().PendingMembers() {
				if reserved[owner] != device {
					used[device]++
				}
			}
		}
	}
	for _, entry := range m.index.Rooms {
		if device := entry.Selection.MemberDevice; device != "" && tasks != nil {
			tasks[device] = append(tasks[device], "私信 · "+entry.Name+" · "+entry.RoomID)
		}
		if group := entry.Selection.Group; group != nil && tasks != nil {
			for _, member := range group.Members {
				if member.Device != "" {
					tasks[member.Device] = append(tasks[member.Device], "房间 · "+entry.Name+" · "+member.AgentID+" · "+entry.RoomID)
				}
			}
		}
		if !entry.Selection.Collaboration {
			continue
		}
		j, err := m.loadCollaborationJournal(entry.RoomIdentity)
		if errors.Is(err, os.ErrNotExist) && entry.Status == "creating" {
			continue
		}
		if err != nil {
			return nil
		}
		for _, a := range j.Assignments {
			if a.Device != "" && a.Phase != "archived" {
				if m.remoteSlotOccupied(entry.RoomIdentity, a) {
					used[a.Device]++
				}
				if tasks != nil {
					tasks[a.Device] = append(tasks[a.Device], entry.RoomID+" · "+a.Task.Scope+" #"+a.Task.NativeID+" · "+a.ID)
				}
			}
		}
	}
	return used
}

// Missing execution records include new reservations. Release capacity only
// with positive evidence from the original assignment, even in a closed Room.
func (m *roomManager) remoteSlotOccupied(id RoomIdentity, a collaborationMemberRecord) bool {
	if m.remoteResuming[a.Worker] {
		return true
	}
	e, err := m.loadCollaborationExecution(id, a.ID)
	return err != nil || e.Assignment.Worker != a.Worker || e.Assignment.Task != a.Task || !e.SettledPause()
}

// Called under m.mu, before committing a Room continue or starting a single
// continuation. Reserve the entire batch on its original devices or none.
// The runner may persist a temporary settled pause during reconciliation.
// Bridge that interval without holding the catalog lock across platform I/O.
func (m *roomManager) reserveRemoteResumeLocked(id RoomIdentity, assignment string, stopped []taskapi.TaskRef) (func(), error) {
	// A restart without a Worker listener must still honor saved device bindings.
	j, err := m.loadCollaborationJournal(id)
	if err != nil {
		return nil, err
	}
	var members []MemberIdentity
	needed := map[string]int{}
	statuses := map[string]server.Status{}
	for _, a := range j.Assignments {
		if a.Device == "" || a.Phase == "archived" || assignment != "" && a.ID != assignment || slices.Contains(stopped, a.Task) {
			continue
		}
		e, err := m.loadCollaborationExecution(id, a.ID)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if e.Assignment.Worker != a.Worker || e.Assignment.Task != a.Task {
			return nil, ErrIdentity
		}
		if e.CodingEnded() {
			continue
		}
		if m.remoteResuming[a.Worker] {
			return nil, ErrBusy
		}
		status, ok := statuses[a.Device]
		if !ok {
			p := m.workers.get(a.Device)
			if p == nil {
				return nil, errRemoteOffline
			}
			status = p.Status()
			statuses[a.Device] = status
		}
		if !readyRemote(status.ForRuntime(a.Runtime)) {
			return nil, errRemoteOffline
		}
		members = append(members, a.Worker)
		if e.SettledPause() {
			needed[a.Device]++
		}
	}
	if len(members) == 0 {
		return nil, nil
	}
	if len(needed) != 0 {
		used := m.remoteUsage()
		for device, n := range needed {
			s := statuses[device]
			if used == nil || n > s.Capacity || used[device]+n > s.Hello.MaxWorkers {
				return nil, errRemoteFull
			}
		}
	}
	if m.remoteResuming == nil {
		m.remoteResuming = make(map[MemberIdentity]bool)
	}
	for _, member := range members {
		m.remoteResuming[member] = true
	}
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, member := range members {
			delete(m.remoteResuming, member)
		}
		m.wakeRemoteDispatchers(id)
	}, nil
}

func deviceHosts(devices []remoteDevice) map[string]string {
	hosts := make(map[string]string, len(devices))
	for _, d := range devices {
		if d.Host != "" && d.ID != "" {
			hosts[d.ID] = d.Host
		}
	}
	return hosts
}
func remoteLimit(devices []remoteDevice) int {
	n := 0
	seen := map[string]bool{}
	for _, d := range devices {
		id, _ := splitTarget(d.ID)
		if seen[id] {
			continue
		}
		seen[id] = true
		n += max(1, d.MaxWorkers)
	}
	return n
}

func anyReadyRemote(s server.Status) bool {
	if readyRemote(s) {
		return true
	}
	for id := range s.Runtimes {
		if readyMemberRuntime(s.ForRuntime(id)) {
			return true
		}
	}
	return false
}

func readyRemote(s server.Status) bool {
	r := s.Report
	if !s.Online || !s.Hello.Scope.Execution || r == nil || r.Failure != "" || r.Agent != "codex" || r.Version == "" {
		return false
	}
	if r.Effort == "" {
		return r.Model == codex.Model && !r.ModelFromFile && !r.EffortFromFile
	}
	return (codex.Selection{Model: r.Model, Effort: r.Effort}).Valid()
}

func (m *roomManager) workerOwner(id string) bool {
	a := m.config.access
	if a == nil || m.workers == nil || m.workers.access != a || id == "" || id != a.space.OwnerUserID {
		return false
	}
	_, err := a.authorizeSpace(a.subject(), a.space.SpaceID)
	return err == nil
}

// The accepted code policy already freezes the source human and Space.
// Never derive either from the caller that happens to reopen the Room.
func (m *roomManager) ownsRemote(x *managedCollaboration) bool {
	policy := x.Definition.CodePolicy
	return policy != nil && m.workerOwner(policy.Authorization.HumanID) &&
		policy.Bindings.Repository.Access.SpaceID == m.config.access.space.SpaceID
}

// Only waiting human cards discover devices. Dispatch uses the frozen set.
func (m *roomManager) offeredDevices(ref taskapi.TaskRef) []remoteDevice {
	return m.remoteDevices(remoteRepo(ref), m.workers.hosts())
}

func (m *roomManager) remoteDevices(repo string, allowed map[string]string) []remoteDevice {
	if len(allowed) == 0 {
		return nil
	}
	used := m.remoteUsage()
	var devices []remoteDevice
	statuses := map[string]server.Status{}
	for _, key := range slices.Sorted(maps.Keys(allowed)) {
		id, runtime := splitTarget(key)
		host := allowed[key]
		s, ok := statuses[id]
		if !ok {
			if p := m.workers.get(id); p != nil {
				s = p.Status()
				if s.Scope.Account != m.config.access.space.OwnerUserID || s.Scope.Space != m.config.access.space.SpaceID || s.Revoked && host == "" {
					continue
				}
				statuses[id] = s
			}
		}
		// Only discovery expands an inventory. A frozen key always denotes
		// exactly one target, even when the original report has disappeared.
		ids := []string{runtime}
		if host == "" && s.Runtimes != nil {
			ids = slices.Sorted(maps.Keys(s.Runtimes))
		}
		for _, rid := range ids {
			if host == "" && s.Runtimes[rid].Agent == link.Claude {
				continue
			}
			d := remoteDevice{ID: targetKey(id, rid), Runtime: rid, Host: host, Reason: "授权或仓库准入失效"}
			if rid != "" {
				d.Device = id
			}
			d.refresh(s.ForRuntime(rid), repo, used)
			if d.Host != "" {
				devices = append(devices, d)
			}
		}
	}
	return devices
}

func (d *remoteDevice) refresh(s server.Status, repo string, used map[string]int) {
	if targetKey(s.Device, s.Runtime) != d.ID || !s.Hello.Scope.AllowsRepository(repo) || d.Host != "" && d.Host != s.Hello.Host {
		return
	}
	d.Name, d.Host, d.MaxWorkers = s.Name, s.Hello.Host, s.Hello.MaxWorkers
	switch {
	case !s.Authorized:
		return
	case !s.Online:
		d.Reason = remoteOffline
	case !readyRemote(s):
		d.Reason = runtimeIssue(s)
	case used == nil:
		d.Reason = "等待核对占用记录"
	default:
		d.Choice = reportedChoice(s)
		d.Model = d.Choice.effective().Model
		d.Online = true
		if s.Paused {
			d.Paused = true
			d.Reason = "已暂停派工"
			return
		}
		d.occupied = used[s.Device]
		d.Available = max(0, min(s.Capacity, d.MaxWorkers-d.occupied))
		d.Reason = ""
		if d.Available == 0 {
			d.Reason = remoteAtCapacity
		}
	}
}

var errRemoteFull = invalidField("worker_backend", "所选远程设备暂无可用名额，等待重新核对。")
var errRemoteOffline = invalidField("worker_backend", "请在「协作」的「已绑定的设备」中核对原设备的连接、授权、预检和派工状态。")

func chooseRemote(devices []remoteDevice) string {
	var best remoteDevice
	for _, d := range devices {
		if !d.Online || d.Available <= 0 {
			continue
		}
		// Transport capacity gates admission. Rank only durable reservations.
		delta := d.occupied*best.MaxWorkers - best.occupied*d.MaxWorkers
		if best.ID == "" || delta < 0 || delta == 0 && d.ID < best.ID {
			best = d
		}
	}
	// Equal choices on the selected host share its existing occupancy.
	// Spread a parallel batch without introducing instance counters.
	if best.Runtime != "" {
		var eligible []string
		for _, d := range devices {
			if d.Device == best.Device && d.Online && d.Available > 0 {
				eligible = append(eligible, d.ID)
			}
		}
		return eligible[best.occupied%len(eligible)]
	}
	return best.ID
}

func (m *roomManager) approvedDevices(x *managedCollaboration) []remoteDevice {
	devices := m.remoteDevices(x.Request.remoteRepository(), x.deviceHosts())
	for i := range devices {
		d := &devices[i]
		if d.Online && d.Choice != x.DeviceChoices[d.ID] {
			d.Available, d.Online, d.Reason = 0, false, "新会话模型或推理强度已变化，请恢复确认时的配置后重连"
		}
	}
	return devices
}

func (m *roomManager) reserveDevice(x *managedCollaboration) (string, error) {
	if !m.ownsRemote(x) {
		return "", ErrIdentity
	}
	id := chooseRemote(m.approvedDevices(x))
	if id == "" {
		return "", errRemoteFull
	}
	return id, nil
}

func (m *roomManager) checkWorker(ctx context.Context, c *managedCollaboration) error {
	if !c.remote() {
		return m.checkCodexRuntime(ctx)
	}
	if !m.ownsRemote(c) {
		return ErrIdentity
	}
	for _, d := range m.approvedDevices(c) {
		if d.Online && !d.Paused {
			return nil
		}
	}
	return errRemoteOffline
}
