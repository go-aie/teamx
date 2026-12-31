package room

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	conversationShareKeyFilename = "conversation-share-key.json"
	conversationShareFilename    = "conversation-shares.json"
	conversationShareVersion     = 1
	shareContentVersion          = 1
	// A preview fits the current roster (32 members with agent and membership
	// IDs plus display names). Reserve another 4 KiB per Room for the envelope.
	maxSharePreviewBytes = 32 << 10
	maxShareFileBytes    = maxRooms * (maxSharePreviewBytes + 4<<10)
)

var errShareUnavailable = errors.New("conversation share unavailable")

// The runtime supplies the current, verified root and active owner's auth
// version on every request. Runtime epochs and ordinary Space edits may change.
type conversationShareRoot struct {
	InstallationID string `json:"installation_id"`
	SpaceID        string `json:"space_id"`
	OwnerUserID    string `json:"owner_user_id"`
	ResetID        string `json:"reset_id"`
}

type conversationShareScope struct {
	conversationShareRoot
	AuthVersion uint64
}

// Historical authors may lack a membership ID. Preserve both identity fields
// so they can never inherit a replacement member's display name.
type conversationShareMember struct {
	AgentID      string `json:"agent_id"`
	MembershipID string `json:"membership_id,omitempty"`
	Name         string `json:"name"`
}

func compareShareMembers(a, b conversationShareMember) int {
	return cmp.Or(cmp.Compare(a.AgentID, b.AgentID), cmp.Compare(a.MembershipID, b.MembershipID))
}

// Projection inputs confirmed at preview time, never a visitor response.
type conversationSharePreview struct {
	ClearedThrough uint64                    `json:"cleared_through"`
	ThroughSeq     uint64                    `json:"through_seq"`
	RestartID      string                    `json:"restart_id"`
	AsOf           time.Time                 `json:"as_of"`
	Title          string                    `json:"title"`
	SharerName     string                    `json:"sharer_name"`
	MemberNames    []conversationShareMember `json:"member_names,omitempty"`
}

// Supplied separately from the preview, from current committed history and
// the discussion restart marker. New messages do not advance a fixed cutoff.
type conversationShareSource struct {
	RoomIdentity
	ClearedThrough uint64
	LatestSeq      uint64
	RestartID      string
	Restarting     bool
}

func (p conversationSharePreview) matches(src conversationShareSource) bool {
	return !src.Restarting && p.RestartID == src.RestartID &&
		p.ClearedThrough == src.ClearedThrough && p.ThroughSeq <= src.LatestSeq
}

type conversationShareOptions struct {
	Audience     string `json:"audience"`
	Mode         string `json:"mode"`
	IncludeTasks bool   `json:"include_tasks,omitempty"`
	ValidDays    int    `json:"valid_days"`
}

type conversationShareChange struct {
	RoomIdentity
	RequestID        string `json:"request_id"`
	ExpectedRevision uint64 `json:"expected_revision"`
	Action           string `json:"action"`
	ShareID          string `json:"share_id,omitempty"`
	conversationShareOptions
	shareFileSelection
	MessageSeqs []uint64 `json:"message_seqs,omitzero"`
	preparedID  string
	files       []sharedFile
	Preview     *conversationSharePreview `json:"preview,omitempty"`
	Tasks       *sharedTaskGrant          `json:"tasks,omitempty"`
}

type conversationShareGrant struct {
	ShareID        string    `json:"share_id"`
	AuthVersion    uint64    `json:"auth_version"`
	ContentVersion int       `json:"content_version"`
	CreatedAt      time.Time `json:"created_at"`
	ExpiresAt      time.Time `json:"expires_at"`
	conversationShareOptions
	conversationSharePreview
	Tasks       *sharedTaskGrant `json:"tasks,omitempty"`
	MessageSeqs []uint64         `json:"message_seqs,omitzero"`
	FilesDigest string           `json:"files_digest,omitempty"`
	Files       []sharedFile     `json:"files,omitempty"`
}

func (g conversationShareGrant) clone() conversationShareGrant {
	g.MessageSeqs = slices.Clone(g.MessageSeqs)
	g.MemberNames = slices.Clone(g.MemberNames)
	g.Files = slices.Clone(g.Files)
	for i := range g.Files {
		g.Files[i].Refs = slices.Clone(g.Files[i].Refs)
		g.Files[i].Messages = slices.Clone(g.Files[i].Messages)
	}
	return g
}

type conversationShareReceipt struct {
	RoomIdentity
	Revision  uint64 `json:"revision"`
	RequestID string `json:"request_id"`
	Action    string `json:"action"` // Last committed action. A stop retains only the receipt and request digest.
}

type conversationShareRecord struct {
	conversationShareReceipt
	RequestDigest string                  `json:"request_digest"`
	TokenDigest   string                  `json:"token_digest,omitempty"`
	Expired       bool                    `json:"expired,omitempty"`
	Grant         *conversationShareGrant `json:"grant,omitempty"`
}

type conversationShareFile struct {
	Version int `json:"version"`
	conversationShareRoot
	Records  []conversationShareRecord `json:"records"`
	Checksum string                    `json:"checksum,omitempty"`
}

// Management state never contains a digest or a link. Only the original
// commit and an explicit owner link request return the token separately.
type conversationShareState struct {
	conversationShareReceipt
	Grant       *conversationShareGrant
	Expired     bool
	AuthChanged bool
}

func (r conversationShareRecord) state(scope conversationShareScope, now time.Time) conversationShareState {
	state := conversationShareState{conversationShareReceipt: r.conversationShareReceipt, Expired: r.Expired}
	if r.Grant != nil {
		g := r.Grant.clone()
		state.Grant = &g
		state.Expired = !now.Before(g.ExpiresAt)
		state.AuthChanged = scope.AuthVersion != g.AuthVersion
	}
	return state
}

type conversationShareAccess struct {
	RoomIdentity
	Revision uint64
	conversationShareGrant
}

// One store under the manager's existing Data directory lock. Neither the
// Room store nor manager.mu participates in share commits or recovery.
type conversationShareStore struct {
	fileReads    chan struct{}
	copiesMu     sync.Mutex
	readers      chan struct{}
	publications map[RoomIdentity]sharePublication
	mu           sync.Mutex
	path         string
	root         conversationShareRoot
	catalog      func() *roomsCatalogSnapshot // atomic catalog.Load, never a manager lock
	now          func() time.Time
	ops          snapshotOps

	file    conversationShareFile
	byToken map[string]int
	pending string
	loadErr error
}

func newConversationShareStore(dir string, root conversationShareRoot, catalog func() *roomsCatalogSnapshot) *conversationShareStore {
	s := &conversationShareStore{
		fileReads: make(chan struct{}, 2), readers: make(chan struct{}, 4), path: filepath.Join(dir, conversationShareFilename), root: root,
		catalog: catalog, now: time.Now, ops: defaultSnapshotOps(),
	}
	// This store never creates or restores a missing Space directory.
	s.ops.makeDir = syncDirectory
	if !validText(root.InstallationID) || !validSpaceID(root.SpaceID) || !validOperatorID(root.OwnerUserID) ||
		root.ResetID != "" && !validSpaceID(root.ResetID) {
		s.loadErr = ErrIdentity
		return s
	}
	s.loadErr = s.reload()
	return s
}

func shareDigest(v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func shareTokenDigest(secret string) string {
	sum := tokenDigest(secret)
	return hex.EncodeToString(sum[:])
}

func validShareMode(mode string) bool {
	return mode == "snapshot" || mode == "live"
}

func (o conversationShareOptions) allowedIn(room roomRuntimeSummary) bool {
	if room.IsDirect {
		return o.Mode != "live" && !o.IncludeTasks
	}
	return !o.IncludeTasks || room.selection.Collaboration
}

func (g conversationShareGrant) validate() error {
	if g.Audience != "authenticated_link" || !validShareMode(g.Mode) || g.IncludeTasks != (g.Tasks != nil) ||
		(g.ValidDays != 1 && g.ValidDays != 7 && g.ValidDays != 30) ||
		g.AuthVersion == 0 || g.ContentVersion != shareContentVersion || !validSpaceID(g.ShareID) ||
		g.CreatedAt.IsZero() || !g.ExpiresAt.Equal(g.CreatedAt.AddDate(0, 0, g.ValidDays)) ||
		g.AsOf.IsZero() || g.AsOf.After(g.CreatedAt) || g.ThroughSeq < g.ClearedThrough || g.ThroughSeq == g.ClearedThrough && !g.IncludeTasks ||
		g.RestartID != "" && !validRestartID(g.RestartID) ||
		!validText(g.Title) || len(g.Title) > 256 || !validAgentName(g.SharerName) {
		return ErrInvalid
	}
	if g.MessageSeqs != nil {
		if g.Mode != "snapshot" || len(g.MessageSeqs) == 0 && !g.IncludeTasks {
			return ErrInvalid
		}
		last := g.ClearedThrough
		for _, seq := range g.MessageSeqs {
			if seq <= last || seq > g.ThroughSeq {
				return ErrInvalid
			}
			last = seq
		}
	}
	if err := g.validateFiles(); err != nil {
		return err
	}
	if g.Tasks != nil {
		if err := g.Tasks.validate(g.Mode); err != nil {
			return err
		}
	}
	for i, m := range g.MemberNames {
		if !validText(m.AgentID) || m.MembershipID != "" && !safeMembershipID(m.MembershipID) ||
			!validAgentName(m.Name) || i > 0 && compareShareMembers(g.MemberNames[i-1], m) >= 0 {
			return ErrInvalid
		}
	}
	data, err := json.Marshal(struct {
		conversationSharePreview
		MessageSeqs []uint64 `json:"message_seqs,omitzero"`
	}{g.conversationSharePreview, g.MessageSeqs})
	if err != nil {
		return ErrInvalid
	}
	if len(data) > maxSharePreviewBytes {
		return ErrCapacity
	}
	return nil
}

func (f conversationShareFile) validate() error {
	if f.Version != conversationShareVersion {
		return ErrVersion
	}
	if len(f.Records) == 0 || len(f.Records) > maxRooms {
		return ErrInvalid
	}
	rooms, instances, shares, tokens := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, r := range f.Records {
		if !safeMembershipID(r.RoomID) || !validText(r.RoomInstance) || rooms[r.RoomID] || instances[r.RoomInstance] ||
			r.Revision == 0 || !safeMembershipID(r.RequestID) || r.RequestDigest == "" || !validContentDigest(r.RequestDigest) {
			return ErrInvalid
		}
		rooms[r.RoomID], instances[r.RoomInstance] = true, true
		if r.Expired {
			if r.Grant != nil || r.TokenDigest != "" || (r.Action != "create" && r.Action != "replace") {
				return ErrInvalid
			}
			continue
		}
		if r.Action == "stop" {
			if r.Grant != nil || r.TokenDigest != "" || r.Revision < 2 {
				return ErrInvalid
			}
			continue
		}
		if r.Action != "create" && r.Action != "replace" || r.Action == "replace" && r.Revision < 2 ||
			r.Grant == nil || r.Grant.validate() != nil || shares[r.Grant.ShareID] ||
			r.TokenDigest == "" || !validContentDigest(r.TokenDigest) || tokens[r.TokenDigest] {
			return ErrInvalid
		}
		shares[r.Grant.ShareID], tokens[r.TokenDigest] = true, true
	}
	checksum := f.Checksum
	f.Checksum = ""
	if digest, err := shareDigest(f); err != nil || digest != checksum {
		return ErrInvalid
	}
	return nil
}

func (s *conversationShareStore) publish(f conversationShareFile) {
	s.publications = make(map[RoomIdentity]sharePublication)
	s.file, s.pending = f, ""
	s.byToken = make(map[string]int, len(f.Records))
	for i, record := range f.Records {
		if record.Grant != nil {
			s.byToken[record.TokenDigest] = i
		}
	}
}

// An ambiguous rename can leave exactly the old or the proposed snapshot.
// Confirm durability before serving either, including after a process restart.
func (s *conversationShareStore) reload() error {
	file := conversationShareFile{Version: conversationShareVersion, conversationShareRoot: s.root}
	info, err := os.Lstat(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if s.file.Checksum != "" {
			return ErrInvalid
		}
	case err != nil:
		return err
	default:
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			return fmt.Errorf("%w: conversation-shares.json must be a private 0600 file", ErrInvalid)
		}
		var saved conversationShareFile
		if err := readSnapshot(s.path, &saved, maxShareFileBytes); err != nil {
			return err
		}
		if saved.conversationShareRoot != s.root {
			return ErrIdentity
		}
		if err := saved.validate(); err != nil {
			return err
		}
		if s.pending != "" && saved.Checksum != s.pending && saved.Checksum != s.file.Checksum {
			return ErrInvalid
		}
		f, err := os.OpenFile(s.path, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return err
		}
		file = saved
	}
	if info != nil || s.pending != "" {
		if err := s.ops.syncDir(filepath.Dir(s.path)); err != nil {
			return err
		}
	}
	s.publish(file)
	return nil
}

func (s *conversationShareStore) ownerRecord(scope conversationShareScope, id RoomIdentity) (conversationShareRecord, error) {
	if scope.conversationShareRoot != s.root || scope.AuthVersion == 0 || !safeMembershipID(id.RoomID) || !validText(id.RoomInstance) {
		return conversationShareRecord{}, ErrIdentity
	}
	if s.loadErr != nil {
		return conversationShareRecord{}, s.loadErr
	}
	if s.pending != "" {
		if err := s.reload(); err != nil {
			return conversationShareRecord{}, errors.Join(ErrCommitUnknown, err)
		}
	}
	for _, r := range s.file.Records {
		if r.RoomIdentity == id {
			return r, nil
		}
	}
	return conversationShareRecord{conversationShareReceipt: conversationShareReceipt{RoomIdentity: id}}, nil
}

func (s *conversationShareStore) state(scope conversationShareScope, id RoomIdentity) (conversationShareState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.ownerRecord(scope, id)
	return r.state(scope, s.now()), err
}

// apply receives an already verified preview. Keep live facts out of the
// request digest so a retry after more messages resolves the same operation.
func (s *conversationShareStore) apply(scope conversationShareScope, change conversationShareChange, src conversationShareSource) (conversationShareState, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var empty conversationShareState
	current, err := s.ownerRecord(scope, change.RoomIdentity)
	if err != nil {
		return empty, "", err
	}
	if !safeMembershipID(change.RequestID) {
		return empty, "", ErrRequest
	}
	if change.Preview != nil {
		p := *change.Preview
		p.AsOf = p.AsOf.UTC()
		p.MemberNames = slices.Clone(p.MemberNames)
		slices.SortFunc(p.MemberNames, compareShareMembers)
		if p.SharerName == "" {
			p.SharerName = "分享者"
		}
		change.Preview = &p
	}
	digest, err := shareDigest(change)
	if err != nil {
		return empty, "", ErrRequest
	}
	now := s.now().UTC()
	if current.RequestID == change.RequestID {
		if current.RequestDigest != digest {
			return empty, "", ErrConflict
		}
		return current.state(scope, now), "", nil
	}
	if change.ExpectedRevision != current.Revision || current.Revision == math.MaxUint64 {
		return empty, "", ErrConflict
	}
	switch change.Action {
	case "create":
		if current.Grant != nil || change.ShareID != "" {
			return empty, "", ErrConflict
		}
	case "replace", "stop":
		if change.Action == "stop" && (change.MessageSeqs != nil || len(change.FileIDs) > 0 || change.FilesDigest != "" || change.Tasks != nil || change.Preview != nil || change.conversationShareOptions != (conversationShareOptions{})) {
			return empty, "", ErrRequest
		}
		if current.Grant == nil || change.ShareID != current.Grant.ShareID {
			return empty, "", ErrConflict
		}
	default:
		return empty, "", ErrRequest
	}

	// Sample the complete published catalog inside write serialization. A
	// stale catalog captured by another writer could discard a newer grant.
	catalog := s.catalog()
	if catalog == nil {
		return empty, "", ErrBusy
	}
	rooms := make(map[RoomIdentity]string, len(catalog.rooms))
	for _, r := range catalog.rooms {
		if r.RoomIdentity == change.RoomIdentity && !change.conversationShareOptions.allowedIn(r) {
			return empty, "", ErrRequest
		}
		rooms[r.RoomIdentity] = r.Status
	}
	status, exists := rooms[change.RoomIdentity]
	if !exists || change.Action != "stop" && status != "ready" {
		return empty, "", ErrIdentity
	}

	record := conversationShareRecord{
		conversationShareReceipt: conversationShareReceipt{change.RoomIdentity, current.Revision + 1, change.RequestID, change.Action},
		RequestDigest:            digest,
	}
	var secret string
	if change.Action != "stop" {
		record.Grant, err = change.grant(scope, src, now)
		if err != nil {
			return empty, "", err
		}
		secret, err = s.linkToken(record.Grant.ShareID, true)
		if err != nil {
			return empty, "", err
		}
		record.TokenDigest = shareTokenDigest(secret)
	}
	if err := s.commit(record, rooms); err != nil {
		return empty, "", err
	}
	return record.state(scope, now), secret, nil
}

func (change conversationShareChange) grant(scope conversationShareScope, src conversationShareSource, now time.Time) (*conversationShareGrant, error) {
	if change.Preview == nil {
		return nil, ErrRequest
	}
	if change.RoomIdentity != src.RoomIdentity || !change.Preview.matches(src) {
		return nil, ErrConflict
	}
	id := change.preparedID
	if len(change.FileIDs) != len(change.files) || (len(change.files) == 0) != (id == "") {
		return nil, ErrRequest
	}
	if id == "" {
		var err error
		id, err = newOpaqueID()
		if err != nil {
			return nil, err
		}
	}
	g := &conversationShareGrant{
		MessageSeqs: slices.Clone(change.MessageSeqs), Files: change.files, FilesDigest: change.FilesDigest, ShareID: id, AuthVersion: scope.AuthVersion, ContentVersion: shareContentVersion,
		CreatedAt: now, ExpiresAt: now.AddDate(0, 0, change.ValidDays),
		conversationShareOptions: change.conversationShareOptions,
		conversationSharePreview: *change.Preview, Tasks: change.Tasks,
	}
	if err := g.validate(); err != nil {
		if errors.Is(err, ErrCapacity) {
			return nil, err
		}
		return nil, ErrRequest
	}
	return g, nil
}

func (s *conversationShareStore) commit(record conversationShareRecord, rooms map[RoomIdentity]string) error {
	next := conversationShareFile{Version: conversationShareVersion, conversationShareRoot: s.root}
	for _, old := range s.file.Records {
		if _, keep := rooms[old.RoomIdentity]; keep && old.RoomIdentity != record.RoomIdentity {
			if old.Grant != nil && (old.Grant.IncludeTasks || len(old.Grant.Files) > 0) && !s.now().Before(old.Grant.ExpiresAt) {
				// Preserve the revision and last request, without keeping expired tasks or file metadata.
				old.Expired, old.Grant, old.TokenDigest = true, nil, ""
			}
			next.Records = append(next.Records, old)
		}
	}
	next.Records = append(next.Records, record)
	if len(next.Records) > maxRooms {
		return ErrCapacity
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return err
	}
	// Keep the original aggregate budget even for large task grants.
	next.Checksum = fmt.Sprintf("%x", sha256.Sum256(encoded))
	if len(encoded)+len(`,"checksum":""`)+len(next.Checksum)+1 > maxShareFileBytes {
		return ErrCapacity
	}
	writer := snapshotWriter{ops: s.ops}
	if err := writer.save(s.path, next, maxShareFileBytes); err != nil {
		if errors.Is(err, ErrCommitUnknown) {
			s.pending = next.Checksum
		}
		return err
	}
	s.publish(next)
	return nil
}

// Deleted instances can remain on disk until the next management write.
// Check the published catalog even when a caller still holds old history.
func (s *conversationShareStore) readable(scope conversationShareScope, r conversationShareRecord) bool {
	if s.pending != "" || scope.conversationShareRoot != s.root || r.Grant == nil ||
		r.Grant.AuthVersion != scope.AuthVersion || !s.now().Before(r.Grant.ExpiresAt) {
		return false
	}
	if catalog := s.catalog(); catalog != nil {
		for i := range catalog.rooms {
			if catalog.rooms[i].RoomIdentity == r.RoomIdentity {
				return catalog.rooms[i].Status == "ready" && r.Grant.allowedIn(catalog.rooms[i])
			}
		}
	}
	return false
}

// lookup resolves a credential to the only allowed source. No visitor path
// repairs storage or exposes file errors, receipts, or credential digests.
func (s *conversationShareStore) lookup(scope conversationShareScope, secret string) (conversationShareAccess, error) {
	if len(secret) != 43 || !validAccessToken(secret) {
		return conversationShareAccess{}, errShareUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.byToken[shareTokenDigest(secret)]
	if !ok || !s.readable(scope, s.file.Records[i]) {
		return conversationShareAccess{}, errShareUnavailable
	}
	r := s.file.Records[i]
	return conversationShareAccess{r.RoomIdentity, r.Revision, r.Grant.clone()}, nil
}

// Recheck with fresh source facts before releasing a prepared response.
// History reads and network writes take place outside this lock.
func (s *conversationShareStore) recheck(scope conversationShareScope, access conversationShareAccess, src conversationShareSource) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if src.RoomIdentity != access.RoomIdentity {
		return errShareUnavailable
	}
	for _, r := range s.file.Records {
		if r.RoomIdentity == access.RoomIdentity && r.Revision == access.Revision && s.readable(scope, r) &&
			r.Grant.ShareID == access.ShareID && r.Grant.matches(src) {
			return nil
		}
	}
	return errShareUnavailable
}
