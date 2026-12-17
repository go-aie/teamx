package room

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	link "github.com/go-aie/teamx/internal/workerlink"
	"github.com/go-aie/teamx/internal/workerlink/server"
)

type remoteDevice struct {
	ID         string `json:"id"`
	Host       string `json:"host"`
	Model      string `json:"model"`
	Reason     string `json:"reason,omitempty"`
	Online     bool   `json:"online"`
	MaxWorkers int    `json:"max_workers,omitempty"`
	Available  int    `json:"available"`
	occupied   int    // journal occupancy, independent of transient transport capacity
}
type remoteWorker = server.Proxy

// The personal deployment has explicit per-device execution grants. It never
// upgrades a read-only grant, nor accepts browser credentials on this port.
func (r *SpaceRuntime) serveWorker(m *roomManager) (func(), error) {
	addr := os.Getenv("TEAMX_WORKER_ADDR")
	if addr == "" || !personalCodex(m.config.access) {
		return func() {}, nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" {
		return nil, ErrRequest
	}
	scope := link.Scope{Execution: true, Account: r.OwnerUserID, Space: r.SpaceID, Repository: os.Getenv("TEAMX_WORKER_REPO")}
	allow := os.Getenv("TEAMX_WORKER_ALLOW")
	if !scope.Valid() || allow == "" {
		return nil, ErrRequest
	}
	cert, err := tls.LoadX509KeyPair(os.Getenv("TEAMX_WORKER_CERT"), os.Getenv("TEAMX_WORKER_KEY"))
	if err != nil {
		return nil, err
	}
	workers, err := openRemoteWorkers(m.store.dir, scope, allow)
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	handler := workerHandler(m.store.dir, workers)
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}}
	m.workers = workers
	go func() { _ = srv.ServeTLS(l, "", "") }()
	return func() { _ = srv.Close() }, nil
}

// Keep the original grant file bound to its first device across allow-list
// changes. A revoked or expired grant must never be recreated by reordering.
func openRemoteWorkers(dir string, scope link.Scope, allow string) (map[string]*remoteWorker, error) {
	ids := strings.Split(allow, ",")
	workers := make(map[string]*remoteWorker, len(ids))
	for _, id := range ids {
		b, err := hex.DecodeString(id)
		if err != nil || len(b) != 32 || hex.EncodeToString(b) != id {
			return nil, ErrRequest
		}
		if _, ok := workers[id]; ok {
			return nil, ErrRequest
		}
		workers[id] = nil
	}
	first, err := server.Open(filepath.Join(dir, "worker-grant.json"), scope)
	if err != nil {
		return nil, err
	}
	original := first.Status().Device
	if original == "" {
		original = ids[0]
	}
	for _, id := range ids {
		p := first
		if id != original {
			p, err = server.Open(filepath.Join(dir, "worker-grant-"+id+".json"), scope)
			if err != nil {
				return nil, err
			}
		}
		if saved := p.Status().Device; saved == "" {
			if err = p.Allow(id); err != nil {
				return nil, err
			}
		} else if saved != id {
			return nil, ErrIdentity
		}
		workers[id] = p
	}
	return workers, nil
}

func workerHandler(dir string, workers map[string]*remoteWorker) http.Handler {
	marked := func(name string) bool {
		_, err := os.Lstat(filepath.Join(dir, name))
		return !errors.Is(err, os.ErrNotExist)
	}
	check := func(id string, p *remoteWorker) bool {
		if marked("worker-revoke") || marked("worker-revoke-"+id) {
			if p.Status().Authorized {
				_ = p.Revoke()
			}
			return false
		}
		return true
	}
	for id, p := range workers {
		check(id, p)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		id := link.Fingerprint(key)
		p := workers[id]
		if !ok || p == nil || !check(id, p) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p.ServeHTTP(w, r)
	})
}

func remoteRepo(ref taskapi.TaskRef) string {
	return ref.Provider + "|" + ref.Instance + "|" + ref.Scope
}

// Caller holds the manager lock through the existing journal reservation.
// Include preparing and retiring records even when their Room is offline.
func (m *roomManager) remoteUsage() map[string]int {
	used := map[string]int{}
	for _, entry := range m.index.Rooms {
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
				used[a.Device]++
			}
		}
	}
	return used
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
	for _, d := range devices {
		n += max(1, d.MaxWorkers)
	}
	return n
}

const remoteCodexVersion = "0.178.0"

func readyRemote(s server.Status) bool {
	return s.Online && s.Hello.Scope.Execution && s.Report != nil && s.Report.Failure == "" && s.Report.Agent == "codex" && s.Report.Version == remoteCodexVersion && s.Report.Model == codex.Model
}

// Only a new human card may discover all paired devices. Dispatch and
// refresh always supply the original allow-list, including an empty one.
func (m *roomManager) offeredDevices(ref taskapi.TaskRef) []remoteDevice {
	hosts := make(map[string]string, len(m.workers))
	for id := range m.workers {
		hosts[id] = ""
	}
	return m.remoteDevices(ref, hosts)
}

func (m *roomManager) remoteDevices(ref taskapi.TaskRef, allowed map[string]string) []remoteDevice {
	if len(allowed) == 0 {
		return nil
	}
	used := m.remoteUsage()
	var devices []remoteDevice
	for _, id := range slices.Sorted(maps.Keys(allowed)) {
		d := remoteDevice{ID: id, Host: allowed[id], Model: codex.Model, Reason: "授权或仓库准入失效"}
		if p := m.workers[id]; p != nil && personalCodex(m.config.access) {
			d.refresh(p.Status(), remoteRepo(ref), used)
		}
		if d.Host != "" {
			devices = append(devices, d)
		}
	}
	return devices
}

func (d *remoteDevice) refresh(s server.Status, repo string, used map[string]int) {
	if s.Device != d.ID || !s.Hello.Scope.Execution || s.Hello.Scope.Repository != repo || d.Host != "" && d.Host != s.Hello.Host {
		return
	}
	d.Host, d.MaxWorkers = s.Hello.Host, s.Hello.MaxWorkers
	switch {
	case !s.Authorized:
		return
	case !s.Online:
		d.Reason = "设备离线"
	case !readyRemote(s):
		d.Reason = "预检未通过"
	case used == nil:
		d.Reason = "等待核对占用记录"
	default:
		d.Online = true
		d.occupied = used[d.ID]
		d.Available = max(0, min(s.Capacity, d.MaxWorkers-d.occupied))
		d.Reason = ""
		if d.Available == 0 {
			d.Reason = "名额已满"
		}
	}
}

var errRemoteFull = invalidField("worker_backend", "所选远程设备暂无可用名额，等待重新核对。")
var errRemoteOffline = invalidField("worker_backend", "原远程 Codex 设备离线、授权失效或预检未通过，请恢复原设备连接。")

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
	return best.ID
}

func (m *roomManager) reserveDevice(x *managedCollaboration) (string, error) {
	id := chooseRemote(m.remoteDevices(x.Definition.Root, x.deviceHosts()))
	if id == "" {
		return "", errRemoteFull
	}
	return id, nil
}

func (m *roomManager) checkWorker(ctx context.Context, c *managedCollaboration) error {
	if !c.remote() {
		return m.checkCodexRuntime(ctx)
	}
	for _, d := range m.remoteDevices(c.Definition.Root, c.deviceHosts()) {
		if d.Online {
			return nil
		}
	}
	return errRemoteOffline
}
