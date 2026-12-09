package room

import (
	"reflect"

	"github.com/go-aie/actorx"
)

// Only the managed transaction owner constructs this internal actor message.
// Updating the live roster through the actor preserves concurrent Room commits,
// exact Seq, read proofs and the fixed recipients of already published input.
type applyCollaborationRoster struct {
	RoomIdentity
	Transaction collaborationMemberTransaction
	Assignments []collaborationMemberRecord
}

func collaborationRoster(state RoomSnapshot, p collaborationMemberTransaction, assignments []collaborationMemberRecord) (RoomSnapshot, error) {
	if checkManagedSnapshotIdentity(p.Before, state) != nil && checkManagedSnapshotIdentity(p.After, state) != nil {
		return state, ErrIdentity
	}
	members := []MemberState{}
	for _, member := range p.After.Members {
		saved := member.MemberState
		saved.ReadThrough = state.ClearedThrough
		for _, old := range state.Members {
			if old.MembershipID == member.MembershipID {
				saved = old
			}
		}
		members = append(members, saved)
	}
	if p.Action == "retire" {
		for _, a := range assignments {
			if a.ID == p.AssignmentID {
				if a.RetiredMember == nil {
					return state, ErrInvalid
				}
				if proof, ok := state.ReadProofs[a.Worker.MembershipID]; ok && (a.ReadProof == nil || !reflect.DeepEqual(proof, *a.ReadProof)) {
					return state, ErrConflict
				}
				delete(state.ReadProofs, a.Worker.MembershipID)
			}
		}
	}
	if !reflect.DeepEqual(state.Members, members) {
		if state.Revision == ^uint64(0) {
			return state, ErrCapacity
		}
		state.Revision++
	}
	state.Members = members
	return state, state.validate()
}
func (r *Room) ApplyCollaborationRoster(ctx actorx.Context, msg applyCollaborationRoster, reply actorx.Reply[RoomSnapshot]) error {
	if err := r.writable(msg.RoomIdentity); err != nil {
		return err
	}
	if r.state.Version != collaborationRoomVersion || msg.Transaction.Phase != "committing" {
		return ErrConflict
	}
	next, err := collaborationRoster(r.candidate(), msg.Transaction, msg.Assignments)
	if err != nil {
		return err
	}
	next.Revision = r.state.Revision // commitRoom owns the live revision increment.
	return commitRoom(r, ctx, next, reply, next, func() {
		for membership := range r.targets {
			found := false
			for _, m := range next.Members {
				found = found || m.MembershipID == membership
			}
			if !found {
				delete(r.targets, membership)
				delete(r.pending, membership)
				delete(r.pages, membership)
				delete(r.confirmed, membership)
			}
		}
		if r.observeCatalog != nil {
			r.observeCatalog()
		}
	})
}
