package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/claude"
	"github.com/go-aie/teamx/builtin/agents/codex"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/go-aie/teamx/internal/persistence"
)

func roomMemberFactory(v *codex.CheckedRuntime, t deviceTurn, request string) agent.Factory {
	if t.tools == link.UnifiedDMTools {
		return v.UnifiedDMFactory(request, t.memberTool, t.updates)
	}
	return v.RoomMemberFactory(request, t.definitions(), t.memberTool, t.updates)
}

// Only the checked Codex member factory can validate its native evidence
// and install the live grant check before enabling the next work turn.
func (t deviceTurn) recoverCodexPage(f opener, j link.Job, dir string) (agent.Factory, bool, error) {
	checker, ok := f.(interface {
		RecoverPage(codex.PageRecovery, func(context.Context) error) (agent.Factory, bool, error)
	})
	if !ok {
		return nil, false, link.ErrProtocol
	}
	r, previous := j.Recovery, j.Binding
	previous.Generation = r.Generation
	return checker.RecoverPage(codex.PageRecovery{
		Binding: previous, Released: r.Released, Supplemental: r.Supplemental,
		StateDir:  filepath.Join(dir, "sessions", r.Generation),
		Workspace: filepath.Join(dir, "workspace-"+link.Fingerprint(r.Generation)),
		Call:      r.Call, BodyDigest: r.OriginalBody, RoleDigest: r.OriginalRole,
	}, func(ctx context.Context) error {
		_, err := t.call(ctx, link.Event{Kind: "authorize", Call: j.Call})
		return err
	})
}

func (t deviceTurn) definitions() []membertools.Definition {
	if t.tools == link.MemberMaterials {
		return membertools.RoomMaterialsV1()
	}
	if t.tools == link.NotificationSendTools {
		return membertools.RoomNotificationSendV1()
	}
	if t.tools == link.MemberSendTools {
		return membertools.RoomSendV1()
	}
	if t.tools == link.MemberReadTools {
		return membertools.RoomReadV1()
	}
	return membertools.RoomTextV1()
}

func (t deviceTurn) memberTool(ctx context.Context, call, name, args string) (string, error) {
	event := link.Event{Kind: "cli", Call: call, Args: []string{name}, Input: args}
	if !event.ValidForTools(t.tools) {
		return "", link.ErrProtocol
	}
	reply, err := t.send(ctx, event)
	if err != nil || reply.Failure == link.PublicationUnknown {
		return "", membertools.ErrChannel
	}
	if reply.Failure != "" {
		return "", errors.New(reply.Failure)
	}
	return reply.Output, nil
}

// Bind the out-of-band observation to the exact local receipt and directory.
func reapedRequest(member, generation, request string) string {
	return link.Digest([]string{member, generation, request})
}

func recoverMember(root, member string, turn link.Turn, reaped string) (agent.TurnResult, error) {
	dir := filepath.Join(root, link.Fingerprint(member))
	path := filepath.Join(dir, "receipt.json")
	var rec receipt
	if turn.Member != "" && (turn.Member != member || turn.Generation == "") || turn.Assignment != "" || turn.Request == "" || persistence.ReadJSON(path, &rec, 4<<20) != nil || rec.Runtime != turn.Runtime || rec.Operation != turn.ID || rec.Request != turn.Request {
		return agent.TurnResult{}, link.ErrUnsettled
	}
	if turn.Member != "" && (rec.Member != member || turn.Generation != rec.Generation) {
		return agent.TurnResult{}, link.ErrUnsettled
	}
	if rec.Done {
		return rec.outcome()
	}
	if !turn.Reconcile || rec.Isolated || rec.Failed || rec.Failure != "" || link.Digest(rec.Result) != link.Digest(agent.TurnResult{}) {
		return agent.TurnResult{}, link.ErrUnsettled
	}
	if !filepath.IsLocal(rec.Generation) || rec.Generation == "." || filepath.Base(rec.Generation) != rec.Generation {
		return agent.TurnResult{}, link.ErrUnsettled
	}
	session := filepath.Join("sessions", rec.Generation)
	if reaped != "" {
		// Only the isolated test controller supplies this after all descendants exit.
		// Quarantine the interrupted native state. Keep Room's publication.
		if reaped != reapedRequest(member, rec.Generation, rec.Request) {
			return agent.TurnResult{}, link.ErrUnsettled
		}
		if _, sameBoot := rec.Boot.CompareCurrent(); runtime.GOOS == "darwin" && !sameBoot {
			return agent.TurnResult{}, link.ErrUnsettled
		}
	} else {
		// A joined native result takes precedence even if the host rebooted.
		exit := codex.MemberExit
		if rec.Backend == link.Claude {
			exit = claude.MemberExit
		} else if rec.Backend != "" {
			return agent.TurnResult{}, link.ErrUnsettled
		}
		binding, err := exit(filepath.Join(dir, session), turn.Request)
		if err == nil {
			if turn.Member != "" && (link.MemberOwner(binding) != member || binding.Generation != turn.Generation) || turn.Member == "" && link.MemberKey(binding) != member {
				return agent.TurnResult{}, link.ErrUnsettled
			}
			rec.Result = agent.TurnResult{StopReason: "end_turn"}
		} else if sameHost, sameBoot := rec.Boot.CompareCurrent(); !sameHost || sameBoot {
			return agent.TurnResult{}, link.ErrUnsettled
		}
	}
	if rec.Result.StopReason != "end_turn" {
		owner, err := os.OpenRoot(dir)
		if err != nil {
			return agent.TurnResult{}, link.ErrUnsettled
		}
		defer owner.Close()
		if err := owner.Remove(filepath.Join(session, "native", "auth.json")); err != nil && !os.IsNotExist(err) {
			return agent.TurnResult{}, link.ErrUnsettled
		}
		rec.Failed, rec.Failure = true, "worker_turn_failed"
	}
	rec.Done, rec.Boot = true, nil
	if err := persistence.NewWriter(persistence.DefaultOperations()).Save(path, rec, 4<<20); err != nil {
		return agent.TurnResult{}, link.ErrUnsettled
	}
	return rec.outcome()
}

// The operation and original Call are fixed by the claimed job. A hint
// offers a distinct restricted receive, never a body or a work grant.
func (t deviceTurn) roomUpdates(j link.Job) agent.CheckRoomUpdate {
	return func(ctx context.Context) (*agent.RoomUpdate, error) {
		check, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		reply, err := t.call(check, link.Event{Kind: "input_update", Call: j.Call})
		if errors.Is(err, link.ErrAuthorization) {
			return nil, membertools.ErrChannel
		}
		u := reply.Update
		if err != nil || u == nil {
			return nil, err
		}
		if len(u.Call) != 26 || u.Call == j.Call || u.Stream == "" || len(u.Stream) > 128 || u.Through == 0 {
			return nil, link.ErrProtocol
		}
		dir, err := json.Marshal(inputstream.Directory{Pending: 1, Streams: []inputstream.StreamSummary{{Ref: u.Stream, Kind: "room", Label: "当前 Room", Pending: 1}}})
		if err != nil {
			return nil, err
		}
		page := t.memberPage(j, u.Call, new(string(dir)), "")
		return &agent.RoomUpdate{Page: page, Stream: u.Stream, Through: u.Through}, nil
	}
}
