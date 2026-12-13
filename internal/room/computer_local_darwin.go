package room

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/computer"
	"github.com/go-aie/teamx/internal/computer/browser"
	"github.com/go-aie/teamx/internal/computer/browser/registration"
	"github.com/go-aie/teamx/internal/computer/local"
)

type macAuthorization struct {
	BrowserDuration string         `json:"browser_duration,omitempty"`
	BrowserOnly     bool           `json:"browser_only,omitempty"`
	Owner           computer.Owner `json:"owner"`
	Enabled         bool           `json:"enabled"`
	Version         uint64         `json:"version"`
}

func (a macAuthorization) minutes() int {
	switch a.BrowserDuration {
	case "turn":
		return 0
	case "120":
		return 120
	default:
		return 30
	}
}

type macTurn struct {
	scope      computer.Scope
	capability computerCapability
	turn       *local.Turn
}
type macComputer struct {
	consent                                   browser.Consent
	members                                   *computerMembers
	path, root, binary, control, helper, name string
	last                                      map[MemberIdentity]local.Status
	mu                                        sync.Mutex
	device                                    *local.Device
	web                                       *local.Device
	combined                                  *local.Device
	installation                              browser.Installation
	turns                                     map[MemberIdentity]macTurn
}

func installLocalComputer(x *computerMembers) {
	c := x.connection
	if runtime.GOARCH != "arm64" || !filepath.IsAbs(c.localBinary) || filepath.Base(c.localBinary) != "dsh" {
		return
	}
	u, err := user.Current()
	if err != nil || !filepath.IsAbs(u.HomeDir) {
		return
	}
	teamx, err := spaceCLIPath("")
	if err != nil {
		return
	}
	control := filepath.Join(filepath.Dir(teamx), "teamx-mac-control")
	native := filepath.Join(filepath.Dir(filepath.Dir(c.localBinary)), "runtime/dsh/node_modules/@deepseek-ai/dsh-cua-macos/native/bin/darwin-arm64")
	var pointer struct {
		Bundle string `json:"bundle"`
	}
	helper := ""
	if readSnapshot(filepath.Join(native, "current.json"), &pointer, 4096) == nil && len(pointer.Bundle) == 64 {
		if _, err := hex.DecodeString(pointer.Bundle); err == nil {
			helper = filepath.Join(native, pointer.Bundle, "DSH Computer Use.app")
		}
	}
	installation := browser.Installation{Dir: filepath.Join(u.HomeDir, ".teamx-worktab", computer.Hash(c.owner.InstallationID)[:16]), Hosts: filepath.Join(u.HomeDir, "Library/Application Support/Google/Chrome/NativeMessagingHosts"), Binary: filepath.Join(filepath.Dir(teamx), browser.Relay)}
	name, _ := os.Hostname()
	if name == "" {
		name = "Mac"
	}
	x.local = &macComputer{installation: installation, members: x, path: filepath.Join(filepath.Dir(filepath.Dir(c.path)), "mac-access.json"), root: filepath.Join(u.HomeDir, "Library", "Application Support", "TeamX", "LocalComputer"), binary: c.localBinary, control: control, helper: helper, name: name, turns: make(map[MemberIdentity]macTurn), last: make(map[MemberIdentity]local.Status)}
}

func (m *macComputer) grantVersion() (uint64, error) {
	a, err := m.access()
	return a.Version, err
}

func (m *macComputer) access() (macAuthorization, error) {
	var a macAuthorization
	info, err := os.Lstat(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || readSnapshot(m.path, &a, 4096) != nil || a.Owner != m.members.connection.owner || a.Version == 0 {
		return macAuthorization{}, ErrIdentity
	}
	return a, nil
}

func (m *macComputer) verified(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", "-R", `=anchor apple generic and identifier "com.deepseek.harness.computer-use" and certificate leaf[subject.OU] = "NAN929V4UM"`, m.helper).Run() == nil
}

func (m *macComputer) open() (*local.Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.device == nil {
		ctx := m.members.connection.ctx
		if !m.verified(ctx) {
			return nil, ErrInvalid
		}
		d, err := local.OpenMac(ctx, m.root, m.binary, m.control)
		if err != nil {
			return nil, err
		}
		m.device = d
	}
	return m.device, nil
}

func (m *macComputer) openWeb() (*local.Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.web == nil {
		d, err := local.OpenBrowser(m.root, m.control, m.installation)
		if err != nil {
			return nil, err
		}
		m.web = d
	}
	return m.web, nil
}

func (m *macComputer) openCombined() (*local.Device, error) {
	desktop, err := m.open()
	if err != nil {
		return nil, err
	}
	web, err := m.openWeb()
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.combined == nil {
		m.combined, err = local.Combine(desktop, web)
	}
	return m.combined, err
}

func (m *macComputer) view(id MemberIdentity) *localSettingsView {
	a, err := m.access()
	issue := m.installation.BrowserIssue()
	v := &localSettingsView{Combined: true, Browser: true, BrowserOnly: a.BrowserOnly, Installed: issue != "browser_install", Name: m.name, Enabled: a.Enabled, Version: a.Version}
	v.BrowserStore = registration.StoreID != ""
	v.BrowserDuration = a.BrowserDuration
	if v.BrowserDuration == "" {
		v.BrowserDuration = "30"
	}
	if v.Installed {
		v.BrowserUpdate = issue == "browser_update"
		v.BrowserReload = issue == "browser_reload"
		v.BrowserConnected = issue == "" && registration.Held(m.installation.Dir, registration.Compatible)
	}
	if err != nil {
		v.Reason = "invalid"
		return v
	}
	if _, err := os.Stat(m.control); err != nil && a.Enabled {
		v.Reason = "device_unavailable"
		return v
	}
	if !local.Desktop(m.control) {
		if !a.Enabled {
			return nil
		}
		v.Reason = "locked"
		return v
	}
	if !a.Enabled {
		v.Reason = "disabled"
		return v
	}
	web := a.BrowserOnly || id.MembershipID == ""
	if !web {
		pref, e := m.members.preference(id, m.members.memberDirectory(id))
		web = e != nil || pref.ComputerTarget != "local" || pref.ComputerAccess == "browser"
	}
	var d *local.Device
	if web {
		d, err = m.openWeb()
	} else {
		d, err = m.open()
	}
	if err != nil {
		v.Reason = "device_unavailable"
		return v
	}
	m.mu.Lock()
	t, last := m.turns[id].turn, m.last[id]
	m.mu.Unlock()
	s := d.Status(t)
	if s.Reason == "" && t == nil && last.Reason != "" {
		s = last
	}
	if web && (a.BrowserOnly || id.MembershipID != "") && s.Reason == "" {
		s.Reason = issue
		if issue == "" && t == nil {
			s.Reason = "browser_waiting"
		}
	}
	if web && s.Reason == "confirming" {
		s.Reason = "browser_confirming"
	}
	if web && s.Reason == "confirm_or_running" {
		s.Reason = "browser_running"
	}
	v.Available = s.Reason == ""
	v.Reason, v.Pending, v.Unknown = s.Reason, s.Pending, s.Unknown
	return v
}

// Send the URL through Launch Services, then select the folder for dragging.
func prepareBrowser(ctx context.Context, dir string, command func(context.Context, string, ...string) *exec.Cmd) error {
	if err := command(ctx, "/usr/bin/open", "-a", "Google Chrome", "chrome://extensions/").Run(); err != nil {
		return err
	}
	return command(ctx, "/usr/bin/open", "-R", dir).Run()
}

func (m *macComputer) change(ctx context.Context, action string, version uint64) error {
	c := m.members.connection
	if action == "stop" {
		m.consent.Revoke()
		return local.EmergencyStop(m.root)
	}
	a, err := m.access()
	if err != nil {
		return err
	}
	if a.Version != version {
		return ErrConflict
	}
	switch action {
	case "install_browser":
		if !local.Desktop(m.control) {
			return ErrBusy
		}
		if registration.StoreID != "" || !m.installation.Installed() || m.installation.NeedsUpdate() {
			if err := m.installation.Install(); err != nil {
				return ErrInvalid
			}
		}
		if registration.StoreID != "" {
			return exec.CommandContext(ctx, "/usr/bin/open", "-a", "Google Chrome").Run()
		}
		dir := filepath.Join(m.installation.Dir, "extension")
		return prepareBrowser(ctx, dir, exec.CommandContext)
	case "enable_browser":
		if !local.Desktop(m.control) || !m.installation.Installed() {
			return ErrBusy
		}
		if _, err = m.openWeb(); err != nil {
			return err
		}
	case "recover":
		m.consent.Revoke()
		d, err := m.openWeb()
		if err != nil {
			return err
		}
		if err = d.Recover(func() bool {
			return local.Authenticate(ctx, m.control, "请先确认旧程序已退出、键鼠已释放，并核对实际操作结果。恢复此 Mac 的新请求？不会重做旧操作。")
		}); err != nil {
			return ErrBusy
		}
		return nil
	case "reveal":
		if !m.verified(ctx) {
			return ErrInvalid
		}
		return exec.CommandContext(ctx, "/usr/bin/open", "-R", m.helper).Run()
	case "enable":
		permissions, err := m.permissions(ctx, "permissions", version)
		if err != nil || !permissions.Accessibility || !permissions.ScreenRecording {
			return ErrBusy
		}
		if _, err = m.open(); err != nil {
			return err
		}
	case "disable", "browser_duration_turn", "browser_duration_30", "browser_duration_120":
	default:
		return ErrRequest
	}
	c.changeMu.Lock()
	defer c.changeMu.Unlock()
	current, err := m.access()
	if ctx.Err() != nil || err != nil || current != a {
		return ErrConflict
	}
	duration := action == "browser_duration_turn" || action == "browser_duration_30" || action == "browser_duration_120"
	if duration {
		a.BrowserDuration = action[len("browser_duration_"):]
	} else {
		enable := action == "enable" || action == "enable_browser"
		if a.Enabled == enable && !(action == "enable" && a.BrowserOnly) {
			return ErrConflict
		}
		a.Enabled = enable
		a.BrowserOnly = action == "enable_browser"
	}
	a.Owner = c.owner
	// Space reset retains the computer operation journal but removes this
	// private file. Never reuse the first grant generation after a reset.
	if a.Version == 0 {
		var seed [8]byte
		if _, err := rand.Read(seed[:]); err != nil {
			return err
		}
		a.Version = binary.BigEndian.Uint64(seed[:]) >> 12
	}
	if !duration || current.Version == 0 {
		a.Version++
	}
	if err = c.writer.Save(m.path, a, 4096); err != nil {
		return err
	}
	m.consent.Revoke()
	c.signal()
	return nil
}

// Match the durable human selection to this exact membership, preference
// version and access generation. Re-enabling never restores an old grant.
func (m *macComputer) selected(id MemberIdentity, pref, version uint64, access string) bool {
	x := m.members
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, op := range x.changes {
		if op.MemberIdentity == id && op.Access == access && op.Target == "local" && op.BeforeVersion+1 == pref && op.GrantVersion == version && op.Status == "completed" {
			return true
		}
	}
	return false
}

func (m *macComputer) reconcile() {
	x := m.members
	c := x.connection
	a, err := m.access()
	if err != nil {
		return
	}
	x.mu.Lock()
	latest := map[MemberIdentity]memberComputerChange{}
	for _, op := range x.changes {
		if prev, ok := latest[op.MemberIdentity]; !op.Global && op.Status == "completed" && (!ok || op.BeforeVersion > prev.BeforeVersion || op.BeforeVersion == prev.BeforeVersion && op.Target == "local") {
			latest[op.MemberIdentity] = op
		}
	}
	x.mu.Unlock()
	for _, op := range latest {
		if op.Target != "local" || a.Enabled && op.GrantVersion == a.Version {
			continue
		}
		id := op.MemberIdentity
		pref, err := x.preference(id, x.memberDirectory(id))
		if err != nil || pref.ComputerTarget != "local" || pref.ComputerSettingsVersion != op.BeforeVersion+1 {
			continue
		}
		_, _ = x.request(memberComputerInput{MemberIdentity: id, Caller: Caller{Author: Author{Kind: "human", ID: c.owner.OwnerID}}, ServiceEpoch: c.service.ServiceEpoch, ExpectedVersion: pref.ComputerSettingsVersion, OperationID: newComputerID(), ExpectedGrant: &a.Version, Target: "off"}, c.owner.OwnerID)
	}
}

func (m *macComputer) Grant(o computer.Owner, id MemberIdentity, access string) (localComputerGrant, error) {
	a, err := m.access()
	if err != nil || !a.Enabled || a.Owner != o || m.members.connection.ctx.Err() != nil {
		return localComputerGrant{}, computer.Fail(computer.Disabled, "Mac access disabled")
	}
	var d *local.Device
	if access == "browser" {
		d, err = m.openWeb()
	} else if a.BrowserOnly || access != "" && access != "full" {
		return localComputerGrant{}, computer.Fail(computer.Disabled, "Desktop access disabled")
	} else if access == "full" {
		d, err = m.openCombined()
	} else {
		d, err = m.open()
	}
	if err != nil {
		return localComputerGrant{}, computer.Fail(computer.Unavailable, "Mac tool catalog unavailable")
	}
	m.mu.Lock()
	t := m.turns[id].turn
	m.mu.Unlock()
	status := d.Status(t)
	if status.Reason == "" && !local.Desktop(m.control) {
		status.Reason = "locked"
	}
	var issue string
	if access != "" && status.Reason == "" {
		issue = m.installation.BrowserIssue()
		if access == "browser" {
			status.Reason = issue
		}
	}
	return localComputerGrant{BrowserIssue: issue, DeviceID: "mac", Version: a.Version, Contract: d.Contract(), Available: status.Reason == "", Reason: status.Reason, Pending: status.Pending, Unknown: status.Unknown}, nil
}

func (m *macComputer) Begin(ctx context.Context, o computer.Owner, id MemberIdentity, s computer.Scope, cap computerCapability) error {
	c := m.members.connection
	valid := func() bool {
		a, err := m.access()
		if err != nil || !a.Enabled || a.Owner != o || m.members.memberPending(id) || a.Version != cap.AuthorizationVersion || a.BrowserOnly && cap.Access != "browser" {
			return false
		}
		pref, err := m.members.preference(id, m.members.memberDirectory(id))
		return err == nil && pref.ComputerTarget == "local" && pref.ComputerDeviceID == cap.DeviceID && pref.ComputerAccess == cap.Access && (cap.Access == "" || cap.BrowserSettingsVersion == pref.ComputerSettingsVersion) && m.selected(id, pref.ComputerSettingsVersion, cap.AuthorizationVersion, cap.Access)
	}
	if ctx.Err() != nil || !valid() || cap.AuthorizationVersion == 0 || cap.DeviceID != "mac" || cap.Access != "browser" && !cap.Images {
		return ErrIdentity
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.device
	if cap.Access == "browser" {
		d = m.web
	} else if cap.Access == "full" {
		d = m.combined
	}
	if d == nil || cap.ContractDigest != d.Contract().Digest {
		return ErrIdentity
	}
	if _, ok := m.turns[id]; ok {
		return ErrBusy
	}
	a, err := m.access()
	if err != nil || a.Version != cap.AuthorizationVersion {
		return ErrIdentity
	}
	binding := computer.Binding{Admission: computer.AdmissionVersion{Member: cap.BrowserSettingsVersion}, Owner: o, Member: id, Service: c.service.ServiceEpoch, Lease: strconv.FormatUint(cap.AuthorizationVersion, 10)}
	turn, err := d.Begin(c.ctx, binding, s, valid)
	if err != nil {
		return err
	}
	turn.ConfigureBrowser(&m.consent, a.minutes())
	delete(m.last, id)
	m.turns[id] = macTurn{s, cap, turn}
	return nil
}
func (m *macComputer) Call(ctx context.Context, o computer.Owner, id MemberIdentity, cap computerCapability, q computer.Call) (json.RawMessage, error) {
	m.mu.Lock()
	t, ok := m.turns[id]
	m.mu.Unlock()
	if !ok || o != m.members.connection.owner || t.capability != cap || q.Scope != t.scope {
		return nil, ErrIdentity
	}
	return t.turn.Call(ctx, q)
}
func (m *macComputer) Settle(ctx context.Context, o computer.Owner, id MemberIdentity, s computer.Scope, stop bool) error {
	if o != m.members.connection.owner {
		return ErrIdentity
	}
	m.mu.Lock()
	t, ok := m.turns[id]
	m.mu.Unlock()
	normal := !stop && s.Turn != "" && s.Session != ""
	if !normal {
		m.consent.RevokeMember(id)
	}
	if !ok || !s.Matches(t.scope) {
		return nil
	}
	end := t.turn.Stop
	if normal {
		end = t.turn.Finish
	}
	if err := end(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	if m.turns[id].turn == t.turn {
		d := m.device
		if t.capability.Access == "browser" {
			d = m.web
		} else if t.capability.Access == "full" {
			d = m.combined
		}
		status := d.Status(t.turn)
		switch status.Reason {
		case "browser_closed", "declined", "accessibility", "screen_recording", "locked", "device_unavailable":
			m.last[id] = status
		}
		delete(m.turns, id)
	}
	m.mu.Unlock()
	return nil
}
func (m *macComputer) Close(ctx context.Context) error {
	m.consent.Revoke()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.turns {
		if err := t.turn.Stop(ctx); err != nil {
			return err
		}
	}
	return nil
}
