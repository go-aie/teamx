package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
)

const maxGroupConfigBytes = 1 << 20
const notificationGroupSchema = 4

type platformNotificationKey struct {
	Owner      RoomIdentity
	PlatformID string
	Target     string
}

type notificationGroupFile struct {
	RoomIdentity
	Schema    int                                  `json:"schema"`
	Platforms map[string][]notificationGroupRecord `json:"platforms"`
}

// Desired user settings have one durable owner. Source snapshots keep the
// configuration accepted with their progress and frozen item routes.
type notificationGroupRecord struct {
	RoomIdentity
	Schema         int                               `json:"schema"`
	Version        uint64                            `json:"version"`
	Config         platforms.NotificationGroupConfig `json:"config"`
	Errors         map[string]string                 `json:"errors,omitempty"`
	BackfillLocked bool                              `json:"backfill_locked,omitempty"`
}

type notificationGroupView struct {
	PlatformID     string                            `json:"platform_id"`
	Version        uint64                            `json:"version"`
	Config         platforms.NotificationGroupConfig `json:"config"`
	Channels       map[string]notificationView       `json:"-"`
	Pending        map[string]bool                   `json:"pending"`
	Errors         map[string]string                 `json:"errors"`
	Applying       bool                              `json:"applying"`
	BackfillLocked bool                              `json:"backfill_locked"`
}

func (v notificationGroupView) MarshalJSON() ([]byte, error) {
	type wire notificationGroupView
	b, err := json.Marshal(wire(v))
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(b, &fields); err != nil {
		return nil, err
	}
	for k, c := range v.Channels {
		raw, e := json.Marshal(c)
		if e != nil {
			return nil, e
		}
		fields[k] = raw
	}
	return json.Marshal(fields)
}
func (m *roomManager) notificationGroup() *platforms.NotificationGroup {
	for _, d := range m.platformCatalog.Definitions() {
		if d.NotificationGroup != nil {
			return d.NotificationGroup
		}
	}
	return nil
}

func (m *roomManager) notificationGroupPath(owner RoomIdentity) string {
	return filepath.Join(m.roomDir(owner.RoomID), m.notificationGroup().File)
}

func groupRetired(state notification.State) bool {
	return state.Metadata().Retired
}

func (m *roomManager) loadNotificationGroupLocked(owner RoomIdentity) error {
	var raw struct {
		Schema int `json:"schema"`
	}
	path := m.notificationGroupPath(owner)
	data, err := readPrivateNotificationJSON(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(data, &raw) != nil {
		return ErrInvalid
	}
	if raw.Schema != notificationGroupSchema {
		return fmt.Errorf("%w: notification settings require offline upgrade: teamx notifications upgrade --rooms-dir ROOT", ErrInvalid)
	}
	var saved notificationGroupFile
	if err := readSnapshot(path, &saved, maxGroupConfigBytes); err != nil {
		return err
	}
	records, err := indexNotificationGroup(m.notificationGroup(), owner, saved)
	if err != nil {
		return err
	}
	if err := m.checkNotificationMembershipsLocked(owner, records); err != nil {
		return err
	}
	m.notificationGroups[owner] = records
	return nil
}

type notificationScope struct{ PlatformID, Target string }

func notificationScopeFor(id string, target notification.Target) notificationScope {
	return notificationScope{id, target.ScopeKey()}
}
func notificationApplyKey(owner RoomIdentity, id string, target notification.Target) platformNotificationKey {
	return platformNotificationKey{owner, id, target.ScopeKey()}
}
func indexNotificationGroup(group *platforms.NotificationGroup, owner RoomIdentity, saved notificationGroupFile) (map[notificationScope]notificationGroupRecord, error) {
	if saved.Schema != notificationGroupSchema || saved.RoomIdentity != owner || saved.Platforms == nil {
		return nil, ErrInvalid
	}
	records := map[notificationScope]notificationGroupRecord{}
	agents := map[string]string{}
	for id, entries := range saved.Platforms {
		if len(entries) == 0 {
			return nil, ErrInvalid
		}
		for _, record := range entries {
			if record.Config.PlatformID != id || record.Schema != notificationGroupSchema || record.Version == 0 || record.RoomIdentity != owner {
				return nil, ErrInvalid
			}
			if record.Config.Target.RetiredRoom() {
				continue
			}
			cfg, err := group.Normalize(record.Config)
			if err != nil || !equalNotificationGroupConfig(cfg, record.Config) {
				return nil, ErrInvalid
			}
			if agent, ok := agents[cfg.Target.MembershipID]; ok && agent != cfg.Target.AgentID {
				return nil, ErrIdentity
			}
			agents[cfg.Target.MembershipID] = cfg.Target.AgentID
			key := notificationScopeFor(id, cfg.Target)
			if prior, exists := records[key]; exists {
				if prior.Config.Target != cfg.Target {
					return nil, ErrIdentity
				}
				return nil, ErrConflict
			}
			records[key] = record
		}
	}
	return records, nil
}
func validateNotificationGroupFile(group *platforms.NotificationGroup, owner RoomIdentity, saved notificationGroupFile) error {
	_, err := indexNotificationGroup(group, owner, saved)
	return err
}
func notificationGroupFileFor(owner RoomIdentity, records map[notificationScope]notificationGroupRecord) notificationGroupFile {
	saved := notificationGroupFile{RoomIdentity: owner, Schema: notificationGroupSchema, Platforms: map[string][]notificationGroupRecord{}}
	for key, record := range records {
		saved.Platforms[key.PlatformID] = append(saved.Platforms[key.PlatformID], record)
	}
	for id := range saved.Platforms {
		sort.Slice(saved.Platforms[id], func(i, j int) bool {
			return saved.Platforms[id][i].Config.Target.ScopeKey() < saved.Platforms[id][j].Config.Target.ScopeKey()
		})
	}
	return saved
}
func (m *roomManager) saveNotificationGroupLocked(owner RoomIdentity, record notificationGroupRecord) error {
	records := maps.Clone(m.notificationGroups[owner])
	if records == nil {
		records = map[notificationScope]notificationGroupRecord{}
	}
	key := notificationScopeFor(record.Config.PlatformID, record.Config.Target)
	if prior, ok := records[key]; ok && prior.Config.Target != record.Config.Target {
		return ErrIdentity
	}
	records[key] = record
	if err := m.checkNotificationMembershipsLocked(owner, records); err != nil {
		return err
	}
	saved := notificationGroupFileFor(owner, records)
	if err := validateNotificationGroupFile(m.notificationGroup(), owner, saved); err != nil {
		return err
	}
	if err := m.store.save(m.notificationGroupPath(owner), saved, maxGroupConfigBytes); err != nil {
		return err
	}
	m.notificationGroups[owner] = records
	return nil
}

func (m *roomManager) checkNotificationMembershipsLocked(owner RoomIdentity, records map[notificationScope]notificationGroupRecord) error {
	agents := map[string]string{}
	check := func(target notification.Target) error {
		if agent, exists := agents[target.MembershipID]; exists && agent != target.AgentID {
			return ErrIdentity
		}
		agents[target.MembershipID] = target.AgentID
		return nil
	}
	for _, record := range records {
		if err := check(record.Config.Target); err != nil {
			return err
		}
	}
	for _, state := range m.notifications.StatesLocked(owner) {
		if err := check(state.Metadata().Target); err != nil {
			return err
		}
	}
	return nil
}

func (m *roomManager) subscriptionPlatformLocked(key notification.Key, fallback string) string {
	if state, ok := m.notifications.StateLocked(key); ok {
		return state.Metadata().PlatformID
	}
	return fallback
}
func (m *roomManager) notificationGroupViewForTargetLocked(owner RoomIdentity, id string, target notification.Target) (notificationGroupView, error) {
	g := m.notificationGroup()
	if g == nil {
		return notificationGroupView{}, ErrRequest
	}
	target, err := target.Normalize()
	if err != nil {
		return notificationGroupView{}, notificationRoomError(err)
	}
	v := notificationGroupView{PlatformID: id, Channels: map[string]notificationView{}, Pending: map[string]bool{}, Errors: map[string]string{}, Applying: m.notificationGroupApplying[notificationApplyKey(owner, id, target)]}
	states := []notification.State{}
	for _, ch := range g.Channels {
		source := notification.SourceID{Provider: g.Provider, Channel: ch}
		current, e := m.currentGroupChannelLocked(owner, source, id, target)
		if e != nil {
			return v, e
		}
		view, e := m.notificationViewLocked(owner, source, current)
		if e != nil {
			return v, e
		}
		if current == nil {
			app, _ := m.platformCatalog.NotificationApplication(source)
			if app.ChannelConfiguration == nil {
				return v, ErrInvalid
			}
			view.Config = app.ChannelConfiguration.Defaults(target)
		}
		view.PlatformID = id
		m.setNotificationTargetViewLocked(&view, target)
		v.Channels[ch] = view
		if current != nil {
			states = append(states, platforms.NotificationNative(current))
		}
	}
	if saved, ok := m.notificationGroups[owner][notificationScopeFor(id, target)]; ok {
		if saved.Config.Target != target {
			return v, ErrIdentity
		}
		v.Version, v.Config, v.BackfillLocked = saved.Version, saved.Config, saved.BackfillLocked || len(states) > 0
		if saved.Errors != nil {
			v.Errors = maps.Clone(saved.Errors)
		}
		for _, ch := range g.Channels {
			v.Pending[ch] = !m.groupSettingsAppliedLocked(owner, saved.Config, ch)
		}
		return v, nil
	}
	cfg, found, e := g.Legacy(id, target, states)
	if e != nil && !errors.Is(e, notification.ErrConflict) {
		return v, notificationRoomError(e)
	}
	v.Config, v.BackfillLocked = cfg, found
	if e != nil {
		v.Errors["config"] = "settings_mismatch"
	}
	return v, nil
}
func equalNotificationGroupConfig(a, b platforms.NotificationGroupConfig) bool {
	x, e := json.Marshal(a)
	y, f := json.Marshal(b)
	return e == nil && f == nil && bytes.Equal(x, y)
}
func (m *roomManager) groupSettingsAppliedLocked(owner RoomIdentity, cfg platforms.NotificationGroupConfig, channel string) bool {
	for _, state := range m.notifications.StatesLocked(owner) {
		if state.Metadata().Key.Source.Provider != m.notificationGroup().Provider || state.Metadata().Key.Source.Channel != channel || state.Metadata().PlatformID != cfg.PlatformID || state.Metadata().Target != cfg.Target || groupRetired(state) {
			continue
		}
		return m.groupStateAppliedLocked(owner, cfg, state)
	}
	return !m.notificationGroup().ChannelEnabled(cfg, channel)
}

func (m *roomManager) groupStateAppliedLocked(owner RoomIdentity, cfg platforms.NotificationGroupConfig, state notification.State) bool {
	g := m.notificationGroup()
	if g == nil || !g.ConfigApplied(cfg, platforms.NotificationNative(state)) {
		return false
	}
	if !g.ChannelEnabled(cfg, state.Metadata().Key.Source.Channel) {
		return !state.Metadata().Enabled
	}
	a, _, e := m.resolvePlatformAccountLocked(owner, cfg.PlatformID, g.Provider)
	return e == nil && g.AccountApplied(platforms.NotificationNative(state), a)
}
func (m *roomManager) groupConfigApplied(cfg platforms.NotificationGroupConfig, state notification.State) bool {
	g := m.notificationGroup()
	return g != nil && g.ConfigApplied(cfg, platforms.NotificationNative(state))
}
func (m *roomManager) checkNotificationGroupSources(cfg platforms.NotificationGroupConfig) error {
	g := m.notificationGroup()
	if g == nil {
		return ErrRequest
	}
	return notificationRoomError(toolRuntimeError(g.ValidateSources(cfg)))
}
func (m *roomManager) groupEnabled(cfg platforms.NotificationGroupConfig) bool {
	g := m.notificationGroup()
	if g != nil {
		for _, ch := range g.Channels {
			if g.ChannelEnabled(cfg, ch) {
				return true
			}
		}
	}
	return false
}
func (m *roomManager) configureNotificationGroup(ctx context.Context, owner RoomIdentity, version uint64, cfg platforms.NotificationGroupConfig) (result notificationGroupView, returnedErr error) {
	g := m.notificationGroup()
	if g == nil {
		return notificationGroupView{}, ErrRequest
	}
	for _, ch := range g.Channels {
		if _, ok := m.platformCatalog.NotificationApplication(notification.SourceID{Provider: g.Provider, Channel: ch}); !ok {
			return notificationGroupView{}, ErrRequest
		}
	}
	if err := m.checkNotificationGroupSources(cfg); err != nil {
		return notificationGroupView{}, err
	}
	// Once desired settings are confirmed saved, retain that exact effect even
	// if admission is subsequently revoked or collector settlement is interrupted.
	var accepted notificationGroupView
	defer func() {
		if returnedErr != nil && result.Version == 0 && accepted.Version != 0 {
			result = accepted
		}
	}()
	var normalizeErr error
	cfg.Target, normalizeErr = cfg.Target.Normalize()
	if normalizeErr != nil {
		return notificationGroupView{}, notificationRoomError(normalizeErr)
	}
	m.mu.Lock()
	if cfg.Target.Mode == "shared_inbox" && m.groupEnabled(cfg) {
		for _, saved := range m.notificationGroups[owner] {
			if saved.Config.Target.Mode == "shared_inbox" && saved.Config.PlatformID != cfg.PlatformID && m.groupEnabled(saved.Config) {
				m.mu.Unlock()
				return notificationGroupView{}, ErrConflict
			}
		}
	}
	prior, exists := m.notificationGroups[owner][notificationScopeFor(cfg.PlatformID, cfg.Target)]
	if !exists {
		if err := m.checkNotificationTargetLocked(ctx, owner, cfg.Target); err != nil {
			m.mu.Unlock()
			return notificationGroupView{}, err
		}
	}
	if exists && prior.Config.Target != cfg.Target {
		m.mu.Unlock()
		return notificationGroupView{}, ErrIdentity
	}
	if err := m.checkOnboardingContextLocked(ctx); err != nil {
		m.mu.Unlock()
		return notificationGroupView{}, err
	}
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		m.mu.Unlock()
		return notificationGroupView{}, err
	}

	if m.closing || m.roomBusyLocked(owner) || m.notificationGroupApplying[notificationApplyKey(owner, cfg.PlatformID, cfg.Target)] {
		m.mu.Unlock()
		return notificationGroupView{}, ErrBusy
	}
	if err := m.store.check(true); err != nil {
		m.mu.Unlock()
		return notificationGroupView{}, err
	}
	if err := ctx.Err(); err != nil {
		m.mu.Unlock()
		return notificationGroupView{}, err
	}
	if entry, err := m.workspaceRoom(owner); err != nil || entry.Status != "ready" {
		m.mu.Unlock()
		return notificationGroupView{}, ErrIdentity
	}
	if actual := m.notificationGroups[owner][notificationScopeFor(cfg.PlatformID, cfg.Target)].Version; actual != version {
		m.mu.Unlock()
		return notificationGroupView{}, versionConflict("version", version, actual, "Read the exact account/recipient desired configuration and reconcile; no configuration was saved.")
	}
	file, loadErr := m.platforms.Load()
	validPlatform := false
	if loadErr == nil {
		for _, c := range file.Platforms {
			if c.ID == cfg.PlatformID && c.Provider == g.Provider {
				validPlatform = true
			}
		}
	}
	if loadErr != nil || !validPlatform {
		m.mu.Unlock()
		if loadErr != nil {
			return notificationGroupView{}, loadErr
		}
		return notificationGroupView{}, ErrRequest
	}
	if m.groupEnabled(cfg) {
		account, _, err := m.resolvePlatformAccountLocked(owner, cfg.PlatformID, g.Provider)
		if err != nil {
			m.mu.Unlock()
			return notificationGroupView{}, notificationRoomError(err)
		}
		var prepareErr error
		cfg, prepareErr = g.Prepare(cfg, account.URL)
		if prepareErr != nil {
			m.mu.Unlock()
			return notificationGroupView{}, notificationRoomError(prepareErr)
		}
	}

	cfg, err := g.Normalize(cfg)
	previous, viewErr := m.notificationGroupViewForTargetLocked(owner, cfg.PlatformID, cfg.Target)
	if err == nil {
		err = viewErr
	}
	locked := previous.BackfillLocked
	if err == nil && locked && (cfg.BackfillSeconds != previous.Config.BackfillSeconds || !cfg.BackfillStart.Equal(previous.Config.BackfillStart)) {
		err = ErrConflict
	}
	if err == nil && !locked {
		// Freeze a relative choice before either collector starts, so retries and
		// enabling the second channel later use exactly the same reception start.
		start, startErr := notification.BackfillBaseline(cfg.BackfillSeconds, cfg.BackfillStart, m.notifications.Now())
		err = startErr
		if err == nil && (m.groupEnabled(cfg)) {
			cfg.BackfillSeconds, cfg.BackfillStart = 0, start.UTC().Truncate(time.Second)
			locked = true
		}
	}
	if err == nil {
		err = m.validateNotificationTargetLocked(ctx, owner, cfg.Target, m.groupEnabled(cfg))
	}
	if err != nil {
		m.mu.Unlock()
		return notificationGroupView{}, notificationRoomError(err)
	}
	if err := ctx.Err(); err != nil {
		m.mu.Unlock()
		return notificationGroupView{}, err
	}
	saved := m.notificationGroups[owner][notificationScopeFor(cfg.PlatformID, cfg.Target)]
	if saved.Version == 0 || !equalNotificationGroupConfig(saved.Config, cfg) || saved.BackfillLocked != locked {
		if saved.Version == ^uint64(0) {
			m.mu.Unlock()
			return notificationGroupView{}, ErrCapacity
		}
		saved = notificationGroupRecord{RoomIdentity: owner, Schema: notificationGroupSchema, Version: saved.Version + 1, Config: cfg, BackfillLocked: locked}
		if err = m.saveNotificationGroupLocked(owner, saved); err != nil {
			m.mu.Unlock()
			return notificationGroupView{}, err
		}
	}
	m.notificationGroupApplying[notificationApplyKey(owner, cfg.PlatformID, cfg.Target)] = true
	accepted = notificationGroupView{PlatformID: cfg.PlatformID, Version: saved.Version, Config: saved.Config, Applying: true}
	ctx = platformMemberNotificationContext(ctx, saved.Version)
	var waits []<-chan struct{}
	for _, state := range m.notifications.StatesLocked(owner) {
		if state.Metadata().Key.Source.Provider != m.notificationGroup().Provider || state.Metadata().PlatformID != cfg.PlatformID || state.Metadata().Target != cfg.Target {
			continue
		}
		if m.groupStateAppliedLocked(owner, cfg, state) {
			continue
		}
		key := state.Metadata().Key
		if done := m.notifications.CancelLocked(key); done != nil {
			waits = append(waits, done)
		}
		waits = append(waits, m.cancelAttachmentCallsLocked(key)...)
	}
	m.mu.Unlock()
	defer m.finishNotificationGroup(owner, cfg.PlatformID, cfg.Target)
	applyErrors := map[string]string{}
	if err = platforms.WaitCalls(ctx, waits); err != nil {
		applyErrors["config"] = "apply_interrupted"
	} else {
		for _, channel := range m.notificationGroup().Channels {
			m.mu.Lock()
			if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
				m.mu.Unlock()
				return notificationGroupView{}, err
			}
			applied := m.groupSettingsAppliedLocked(owner, cfg, channel)
			var key notification.Key
			var revision uint64
			for _, state := range m.notifications.StatesLocked(owner) {
				meta := state.Metadata()
				if meta.Key.Source.Provider == m.notificationGroup().Provider && meta.Key.Source.Channel == channel && meta.PlatformID == cfg.PlatformID && meta.Target == cfg.Target && !groupRetired(state) {
					key, revision = meta.Key, meta.Version
				}
			}
			m.mu.Unlock()
			if applied {
				continue
			}
			if key.Source.Provider == "" {
				key = notification.Key{Owner: owner, Source: notification.SourceID{Provider: g.Provider, Channel: channel}}
			}
			config, configErr := g.Channel(cfg, channel)
			if configErr != nil {
				err = configErr
			} else {
				seconds, start := m.groupChannelBackfill(owner, cfg, key)
				native, _ := m.platformCatalog.NotificationApplication(key.Source)
				config = native.ChannelConfiguration.WithBackfill(config, seconds, start)
				_, err = m.configureGroupChannel(ctx, key, revision, config)
			}

			if err != nil {
				applyErrors[channel] = "apply_failed"
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return notificationGroupView{}, err
	}
	if m.closing {
		return notificationGroupView{}, ErrClosing
	}
	if entry, err := m.workspaceRoom(owner); err != nil || entry.Status != "ready" || m.notificationGroups[owner][notificationScopeFor(cfg.PlatformID, cfg.Target)].Version != saved.Version {
		return notificationGroupView{}, ErrIdentity
	}
	for _, channel := range m.notificationGroup().Channels {
		if m.groupSettingsAppliedLocked(owner, cfg, channel) {
			delete(applyErrors, channel)
		}
	}
	saved.Errors = applyErrors
	if err := m.saveNotificationGroupLocked(owner, saved); err != nil {
		return notificationGroupView{}, err
	}
	v, err := m.notificationGroupViewForTargetLocked(owner, cfg.PlatformID, cfg.Target)
	v.Applying = false
	return v, err
}

func (m *roomManager) finishNotificationGroup(owner RoomIdentity, platformID string, target notification.Target) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.notificationGroupApplying, notificationApplyKey(owner, platformID, target))
	for _, state := range m.notifications.StatesLocked(owner) {
		if state.Metadata().Key.Source.Provider == m.notificationGroup().Provider && state.Metadata().PlatformID == platformID && state.Metadata().Target == target {
			m.notifications.EnsureLocked(state.Metadata().Key)
		}
	}
}

func (m *roomManager) syncNotificationGroup(ctx context.Context, owner RoomIdentity, version uint64, platformID string, target notification.Target) (notificationGroupView, error) {
	m.mu.Lock()
	v, err := m.notificationGroupViewForTargetLocked(owner, platformID, target)
	cfg := v.Config
	if err == nil {
		err = m.store.check(true)
	}
	if err == nil {
		err = m.validateNotificationTargetLocked(ctx, owner, target, true)
	}
	if err == nil && !groupHasConfiguration(v) {
		err = ErrIdentity
	}
	if err == nil && v.Version != version {
		err = ErrConflict
	}
	if err == nil && (m.closing || m.notificationGroupApplying[notificationApplyKey(owner, cfg.PlatformID, cfg.Target)] || m.roomBusyLocked(owner)) {
		err = ErrBusy
	}
	if err == nil && (groupPending(v)) {
		err = ErrConflict
	}
	if err != nil {
		m.mu.Unlock()
		return v, err
	}
	m.notificationGroupApplying[notificationApplyKey(owner, cfg.PlatformID, cfg.Target)] = true
	m.mu.Unlock()
	defer m.finishNotificationGroup(owner, cfg.PlatformID, cfg.Target)
	v.Errors = map[string]string{}
	for _, source := range v.Channels {
		enabled := m.notificationGroup().ChannelEnabled(v.Config, source.Channel)
		if !enabled {
			continue
		}
		key := notification.Key{Owner: owner, Source: source.SourceID, SubscriptionID: source.SubscriptionID}
		err = m.syncGroupChannel(ctx, key, source.Version)
		if err != nil {
			v.Errors[source.Channel] = "sync_failed"
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing {
		return notificationGroupView{}, ErrClosing
	}
	if entry, err := m.workspaceRoom(owner); err != nil || entry.Status != "ready" {
		return notificationGroupView{}, ErrIdentity
	}
	if saved, ok := m.notificationGroups[owner][notificationScopeFor(cfg.PlatformID, cfg.Target)]; ok {
		if saved.Version != version || saved.Config.Target != cfg.Target {
			return notificationGroupView{}, ErrConflict
		}
		saved.Errors = maps.Clone(v.Errors)
		if err := m.saveNotificationGroupLocked(owner, saved); err != nil {
			return notificationGroupView{}, err
		}
	}
	result, readErr := m.notificationGroupViewForTargetLocked(owner, cfg.PlatformID, cfg.Target)
	result.Errors, result.Applying = v.Errors, false
	return result, readErr
}

func (m *roomManager) serveNotificationGroup(w http.ResponseWriter, r *http.Request) {
	var owner RoomIdentity
	var version uint64
	var cfg platforms.NotificationGroupConfig
	if r.URL.Path == m.notificationGroup().Path {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		if q.Get("service_epoch") != m.epoch || !validText(q.Get("caller_id")) {
			writeAPIError(w, ErrIdentity)
			return
		}
		owner = RoomIdentity{RoomID: q.Get("room_id"), RoomInstance: q.Get("room_instance")}
		m.mu.Lock()
		defer m.mu.Unlock()
		if err := m.store.check(false); err != nil {
			writeAPIError(w, err)
			return
		}
		target, err := notificationQueryTarget(q, true)
		if err != nil || !validText(q.Get("platform_id")) {
			if err == nil {
				err = ErrRequest
			}
			writeAPIError(w, err)
			return
		}
		file, err := m.platforms.Load()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		found := false
		for _, p := range file.Platforms {
			if p.ID == q.Get("platform_id") && p.Provider == m.notificationGroup().Provider {
				found = true
				break
			}
		}
		if !found {
			writeAPIError(w, ErrRequest)
			return
		}
		v, err := m.notificationGroupViewForTargetLocked(owner, q.Get("platform_id"), *target)
		if err == nil && !groupHasConfiguration(v) {
			err = m.checkNotificationTargetLocked(r.Context(), owner, *target)
		}
		if err != nil {
			writeAPIError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(v)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		RoomIdentity
		ServiceEpoch string               `json:"service_epoch"`
		PlatformID   string               `json:"platform_id,omitempty"`
		Caller       Caller               `json:"caller"`
		Version      *uint64              `json:"version"`
		Config       json.RawMessage      `json:"config,omitempty"`
		Target       *notification.Target `json:"target,omitempty"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxGroupConfigBytes))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		writeAPIError(w, ErrRequest)
		return
	}
	if req.ServiceEpoch != m.epoch || req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	if req.Version == nil {
		writeAPIError(w, configurationNotApplied(invalidField("version", "required observed desired configuration version; explicit 0 means absent")))
		return
	}
	owner, version = req.RoomIdentity, *req.Version
	var v notificationGroupView
	var err error
	if r.URL.Path == m.notificationGroup().Path+"/configure" {
		if req.Target != nil || !notificationConfigHasTarget(req.Config) {
			writeAPIError(w, ErrRequest)
			return
		}
		cfg, err = m.notificationGroup().Decode(req.Config)
		if err != nil {
			writeAPIError(w, ErrRequest)
			return
		}
		if req.PlatformID != "" && req.PlatformID != cfg.PlatformID {
			writeAPIError(w, ErrConflict)
			return
		}
		v, err = m.configureNotificationGroup(r.Context(), owner, version, cfg)
	} else {
		if len(req.Config) != 0 || req.Target == nil || req.Target.Mode == "" || !validText(req.PlatformID) {
			writeAPIError(w, ErrRequest)
			return
		}
		v, err = m.syncNotificationGroup(r.Context(), owner, version, req.PlatformID, *req.Target)
	}
	if err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// Legacy channel snapshots may store a relative history choice. Preserve their
// exact config and baseline; a channel enabled later starts from the original
// reception baseline instead of interpreting that relative choice again.
func (m *roomManager) groupChannelBackfill(owner RoomIdentity, cfg platforms.NotificationGroupConfig, key notification.Key) (int, time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.notificationGroup()
	if !cfg.BackfillStart.IsZero() {
		return cfg.BackfillSeconds, cfg.BackfillStart
	}
	if state, ok := m.notifications.StateLocked(key); ok {
		seconds, start, _ := g.Backfill(platforms.NotificationNative(state))
		return seconds, start
	}
	var start time.Time
	for _, state := range m.notifications.StatesLocked(owner) {
		meta := state.Metadata()
		if meta.Key.Source.Provider != g.Provider || meta.PlatformID != cfg.PlatformID || meta.Target != cfg.Target {
			continue
		}
		_, _, baseline := g.Backfill(platforms.NotificationNative(state))
		if !baseline.IsZero() && (start.IsZero() || baseline.Before(start)) {
			start = baseline
		}
	}
	if !start.IsZero() {
		return 0, start
	}
	return cfg.BackfillSeconds, cfg.BackfillStart
}
func (m *roomManager) notificationGroupScopesLocked(owner RoomIdentity) []notificationScope {
	if m.notificationGroup() == nil {
		return nil
	}
	scopes := map[notificationScope]bool{}
	for key := range m.notificationGroups[owner] {
		scopes[key] = true
	}
	for _, state := range m.notifications.StatesLocked(owner) {
		meta := state.Metadata()
		if meta.Key.Source.Provider == m.notificationGroup().Provider && !meta.Retired {
			scopes[notificationScopeFor(meta.PlatformID, meta.Target)] = true
		}
	}
	out := make([]notificationScope, 0, len(scopes))
	for scope := range scopes {
		out = append(out, scope)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PlatformID != out[j].PlatformID {
			return out[i].PlatformID < out[j].PlatformID
		}
		return out[i].Target < out[j].Target
	})
	return out
}
func (m *roomManager) notificationGroupScopeTargetLocked(owner RoomIdentity, scope notificationScope) notification.Target {
	if record, ok := m.notificationGroups[owner][scope]; ok {
		return record.Config.Target
	}
	for _, state := range m.notifications.StatesLocked(owner) {
		meta := state.Metadata()
		if !meta.Retired && meta.Key.Source.Provider == m.notificationGroup().Provider && notificationScopeFor(meta.PlatformID, meta.Target) == scope {
			return meta.Target
		}
	}
	return notification.Target{}
}

func groupHasConfiguration(v notificationGroupView) bool {
	if v.Version != 0 || v.BackfillLocked {
		return true
	}
	for _, c := range v.Channels {
		if c.SubscriptionID != "" {
			return true
		}
	}
	return false
}
func groupPending(v notificationGroupView) bool {
	for _, p := range v.Pending {
		if p {
			return true
		}
	}
	return false
}
