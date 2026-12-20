package room

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// These are deployment admission limits, shared by every Space and Room.
// They count owned Sessions (including idle and incompletely closed processes),
// rather than only active prompts. Only the owning member may close an idle Session.
type executionResourceLimits struct {
	Spaces              int `toml:"spaces"`
	ActiveSpaces        int `toml:"active_spaces"`
	SpacesPerUser       int `toml:"spaces_per_user"`
	ActiveSpacesPerUser int `toml:"active_spaces_per_user"`
	Sessions            int `toml:"sessions"`
	SessionsPerUser     int `toml:"sessions_per_user"`
	SessionsPerSpace    int `toml:"sessions_per_space"`
}

func (l executionResourceLimits) validate() error {
	for _, v := range []int{l.Spaces, l.ActiveSpaces, l.SpacesPerUser, l.ActiveSpacesPerUser, l.Sessions, l.SessionsPerUser, l.SessionsPerSpace} {
		if v < 0 || v > 65536 {
			return fmt.Errorf("deployment.resources limits must be between 0 and 65536")
		}
	}
	return nil
}

type executionResources struct {
	mu       sync.Mutex
	limits   executionResourceLimits
	sessions int
	users    map[string]int
	spaces   map[string]int
	released map[sessionScope]chan struct{}
	idle     map[*idleSession]struct{}
}

func newExecutionResources(l executionResourceLimits) *executionResources {
	return &executionResources{limits: l, users: map[string]int{}, spaces: map[string]int{}}
}

func withinResourceLimit(limit, count int) bool { return limit == 0 || count <= limit }

type sessionScope struct{ kind, id string }

type sessionCapacityError struct {
	scope       string
	used, limit int
	released    <-chan struct{}
	resources   *executionResources
	user, space string
	cancelled   atomic.Bool
	next        time.Time // waiting actor only
}

func (e *sessionCapacityError) Unwrap() error { return ErrBusy }
func (e *sessionCapacityError) Error() string {
	label := map[string]string{"server": "服务", "user": "用户", "space": "Space"}[e.scope]
	return fmt.Sprintf("当前%s的 Session 额度已满（%d/%d），释放后将自动继续。", label, e.used, e.limit)
}

func (r *executionResources) acquireSession(user, space string) (func(), error) {
	if r == nil {
		return func() {}, nil
	}
	if user == "" || space == "" {
		return nil, ErrIdentity
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	scopes := [...]sessionScope{{"space", space}, {"user", user}, {"server", ""}}
	for _, scope := range scopes {
		used, limit := r.sessions, r.limits.Sessions
		switch scope.kind {
		case "space":
			used, limit = r.spaces[space], r.limits.SessionsPerSpace
		case "user":
			used, limit = r.users[user], r.limits.SessionsPerUser
		}
		if !withinResourceLimit(limit, used+1) {
			if r.released == nil {
				r.released = make(map[sessionScope]chan struct{})
			}
			if r.released[scope] == nil {
				r.released[scope] = make(chan struct{})
			}
			return nil, &sessionCapacityError{scope: scope.kind, used: used, limit: limit, released: r.released[scope], resources: r, user: user, space: space}
		}
	}
	r.sessions++
	r.users[user]++
	r.spaces[space]++
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.sessions--
			for _, scope := range scopes {
				if ch := r.released[scope]; ch != nil {
					close(ch)
					delete(r.released, scope)
				}
			}
			r.users[user]--
			r.spaces[space]--
			if r.users[user] == 0 {
				delete(r.users, user)
			}
			if r.spaces[space] == 0 {
				delete(r.spaces, space)
			}
		})
	}, nil
}

// The caller holds the directory lock. Archiving reservations remain active
// until the original lifecycle owner has durably committed suspended.
func (r *executionResources) checkSpaces(records []SpaceRecord) error {
	if r == nil {
		return nil
	}
	active := 0
	users, activeUsers := map[string]int{}, map[string]int{}
	for _, record := range records {
		users[record.OwnerUserID]++
		if record.Status != "suspended" {
			active++
			activeUsers[record.OwnerUserID]++
		}
	}
	for user, count := range users {
		if !withinResourceLimit(r.limits.SpacesPerUser, count) || !withinResourceLimit(r.limits.ActiveSpacesPerUser, activeUsers[user]) {
			return fmt.Errorf("%w: user Space capacity exhausted", ErrBusy)
		}
	}
	if !withinResourceLimit(r.limits.Spaces, len(records)) || !withinResourceLimit(r.limits.ActiveSpaces, active) {
		return fmt.Errorf("%w: deployment Space capacity exhausted", ErrBusy)
	}
	return nil
}
