// Package hostboot identifies a local host boot without storing hardware IDs.
package hostboot

import (
	"regexp"
	"strings"
)

type Identity struct {
	Host string `json:"host"`
	ID   string `json:"id"`
}

var uuidPattern = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)

func validBootID(id string) bool {
	return uuidPattern.MatchString(id) && id != "00000000-0000-0000-0000-000000000000" && !strings.EqualFold(id, "ffffffff-ffff-ffff-ffff-ffffffffffff")
}

// Current returns an independent copy for a local execution checkpoint.
func Current() *Identity {
	if v := current(); v != nil {
		copy := *v
		return &copy
	}
	return nil
}

// CompareCurrent rejects unknown hosts and malformed boot IDs. Only a known
// host with a different boot can prove that a local process cannot survive.
func (b *Identity) CompareCurrent() (sameHost, sameBoot bool) {
	if b == nil || !validBootID(b.ID) {
		return false, false
	}
	now := current()
	if now == nil || b.Host != now.Host {
		return false, false
	}
	return true, strings.EqualFold(b.ID, now.ID)
}
