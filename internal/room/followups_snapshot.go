package room

import (
	"errors"
	"fmt"
	"os"
)

// followupRead reuses validated records during one business observation. The
// caller holds Store.mu for its entire lifetime and must not mutate these
// records. Nothing survives the observation: writes and later reads always
// validate the authoritative files again.
type followupRead struct {
	store         *Store
	id            MemberIdentity
	units         map[[2]string]followupUnit
	sources       map[string]followupEvent
	actions       []referenceAction
	actionsLoaded bool
	actionsByUnit map[[2]string][]referenceAction
}

func newFollowupRead(store *Store, id MemberIdentity) *followupRead {
	return &followupRead{store: store, id: id, units: map[[2]string]followupUnit{}, sources: map[string]followupEvent{}}
}

func (r *followupRead) loadActions() ([]referenceAction, error) {
	if !r.actionsLoaded {
		actions, err := r.store.loadActionsLocked(r.id)
		if err != nil {
			return nil, err
		}
		r.actionsByUnit = map[[2]string][]referenceAction{}
		for _, action := range actions {
			key := [2]string{action.Request.ObjectRef, action.Request.UnitRef}
			r.actionsByUnit[key] = append(r.actionsByUnit[key], action)
		}
		r.actions, r.actionsLoaded = actions, true
	}
	return r.actions, nil
}

func (r *followupRead) projectActions(unit *followupUnit) error {
	if _, err := r.loadActions(); err != nil {
		return err
	}
	unit.Actions = append(unit.Actions, r.actionsByUnit[[2]string{unit.ObjectRef, unit.Ref}]...)
	return nil
}

func (r *followupRead) unknownActions() (int, error) {
	actions, err := r.loadActions()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, action := range actions {
		if action.Status == "unknown" {
			count++
		}
	}
	units, err := r.allUnits("")
	if err != nil {
		return 0, err
	}
	for _, unit := range units {
		for _, action := range unit.Actions {
			if !action.Ledger && action.Status == "unknown" {
				count++
			}
		}
	}
	return count, nil
}

func (s *Store) recoveryReadLocked(id MemberIdentity) (*followupRead, bool, error) {
	if _, _, err := s.memberPath(id, "agent.json", false); err != nil {
		return nil, false, err
	}
	exists, err := s.followupSchemaExistsLocked(id)
	if err != nil {
		return nil, false, err
	}
	if !exists {
		if err := checkEmptyFollowupRoot(s.followupRoot(id)); err != nil {
			return nil, false, err
		}
		if _, err := os.Lstat(s.actionRoot(id)); !errors.Is(err, os.ErrNotExist) {
			return nil, false, fmt.Errorf("%w: actions without followup schema", ErrVersion)
		}
		return nil, false, nil
	}

	return newFollowupRead(s, id), true, nil
}
