package room

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
)

// Called under the share store lock. The per-Space key lives separately from
// the grants. An immutable random grant ID gives each replacement a new URL.
func (s *conversationShareStore) linkToken(id string, create bool) (string, error) {
	path := filepath.Join(filepath.Dir(s.path), conversationShareKeyFilename)
	var key string
	info, err := os.Lstat(path)
	switch {
	case create && errors.Is(err, os.ErrNotExist):
		key, err = randomAccessToken()
		if err != nil {
			return "", err
		}
		ops := defaultSnapshotOps()
		ops.makeDir = syncDirectory
		writer := snapshotWriter{ops: ops}
		if err := writer.save(path, key, 128); err != nil {
			return "", err
		}
	case err != nil:
		return "", err
	case !info.Mode().IsRegular() || info.Mode().Perm() != 0600:
		return "", ErrInvalid
	default:
		if err := readSnapshot(path, &key, 128); err != nil {
			return "", err
		}
		if !validAccessToken(key) {
			return "", ErrInvalid
		}
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("teamx/share/v1/" + s.root.SpaceID + "/" + id))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// Only an explicit owner read can return the existing link. Old random
// tokens and missing keys leave access and revocation intact.
func (s *conversationShareStore) ownerToken(scope conversationShareScope, state conversationShareState) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.ownerRecord(scope, state.RoomIdentity)
	if err != nil || r.Revision != state.Revision || !s.readable(scope, r) {
		return ""
	}
	token, err := s.linkToken(r.Grant.ShareID, false)
	if err != nil || shareTokenDigest(token) != r.TokenDigest {
		return ""
	}
	return token
}
