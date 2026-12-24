package room

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

// Only the admitted input range can supply a missing source. A newer
// queued message must never redirect a running command.
type directTurn struct{ after, through uint64 }

func (c *planCopies) currentTurn() directTurn {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.admitted(c.through) {
		return directTurn{}
	}
	return c.directTurn
}

func (t directTurn) singleRequest(room RoomSnapshot) uint64 {
	if !room.IsDirect || t.after >= t.through || t.after < room.ClearedThrough || t.through > room.LatestSeq {
		return 0
	}
	var seq uint64
	for _, msg := range room.Messages[t.after-room.ClearedThrough : t.through-room.ClearedThrough] {
		if validHumanEvidence(msg) {
			if seq != 0 {
				return 0
			}
			seq = msg.Seq
		}
	}
	return seq
}

// Check both the Agent entry (before resolving a repository) and the
// shared startup path used by the human sidebar and linked tasks.
func (m RoomMessage) checkLaunchSource() error {
	if m.PlanTasks {
		return invalidField("source_seq", "本条消息仅请求规划任务，未启动协作。请选择另行明确要求启动的消息。")
	}
	return nil
}

func (s RoomSnapshot) planReplyTarget(seq uint64, caller Caller) bool {
	ref := s.TaskPlans[seq]
	return s.IsDirect && caller.Kind == "agent" && ref.ID != "" && ref.AgentID == caller.ID && ref.MembershipID == caller.MembershipID
}

// Expose only the applicable commands to the original member receiving
// live input. A binding does not imply intent to read, edit or launch.
func (s RoomSnapshot) planInputHint(msg RoomMessage, id MemberIdentity, writable bool) string {
	if id.RoomIdentity != s.RoomIdentity || !validHumanEvidence(msg) {
		return ""
	}
	ref := s.TaskPlans[msg.Seq]
	bound := len(s.Members) == 1 && s.Members[0].Runner.Kind == "dsh" &&
		s.planReplyTarget(msg.Seq, agentCallerIdentity(id))
	canEdit := bound && writable && ref.Digest != ""
	if msg.PlanTasks {
		revision := "本条消息无法直接改稿，若要求修改请说明情况，勿另建。"
		if canEdit {
			revision = "明确要求修改已有计划时用 collaboration tasks open --edit，按返回指引保存。"
		}
		return "本条「规划任务」请将结果保存为内置草稿。" + revision +
			"拆分任务或另建计划用 collaboration tasks create，见其 --help。已有拆分且未要求调整时，先读原文，将任务、依赖和验收标准逐项录入草稿。目标不明用 send 询问，失败用 send 说明。不改项目文件，不启动协作。"
	}
	if !bound {
		return ""
	}
	if ref.Explicit && canEdit {
		return "已绑定内置计划。查看用 collaboration tasks open，明确要求改稿或原样保存时加 --edit。追问用 send 回复。"
	}
	return "如涉及已有计划，可用 collaboration tasks open 查看。追问请用 send 回复，旧卡片不会答复新消息。"
}

// This is private Room commit metadata, never part of a message or Inbox page.
// Message sequence (not completion time) orders explicit choices and creations.
type taskPlanRequest struct {
	Space        string   `json:"space"`
	AgentID      string   `json:"agent_id"`
	MembershipID string   `json:"membership_id"`
	ID           string   `json:"task_set,omitempty"`
	Version      uint64   `json:"version,omitempty"`
	Digest       string   `json:"digest,omitempty"`
	Revision     uint64   `json:"revision,omitempty"`
	Explicit     bool     `json:"explicit,omitempty"`
	Choices      []string `json:"choices,omitempty"`
}

var planReference = regexp.MustCompile(`计划#([0-9a-fA-F]+)|《([^《》]+)》`)

// Never select by title or by recency across users, Rooms or member generations.
func (m *roomManager) visiblePlans(room RoomSnapshot, msg RoomMessage, owner localtasks.Owner) []localtasks.DraftSummary {
	member := room.Members[0]
	caller := agentCallerIdentity(MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID})
	drafts := m.taskSets.Drafts(owner)
	return slices.DeleteFunc(drafts, func(d localtasks.DraftSummary) bool {
		if d.SourceSeq <= room.ClearedThrough || d.SourceSeq >= msg.Seq || d.MembershipID != member.MembershipID || d.AgentID != member.AgentID {
			return true
		}
		source := room.Messages[d.SourceSeq-room.ClearedThrough-1]
		return !validHumanEvidence(source) || source.Author != msg.Author || !roomVisible(source, caller, true)
	})
}

// Called during preparation of a new DM commit, after deduplication. A delayed
// draft cannot change the selection of an already queued human message.
func (m *roomManager) bindTaskPlan(s *RoomSnapshot, repository bool) {
	msg := s.Messages[len(s.Messages)-1]
	member := s.Members[0]
	owner := localtasks.Owner{RoomIdentity: s.RoomIdentity, Space: m.collaborationSpaceID(), Human: msg.Author.ID}
	if owner.Space == "" || !validHumanEvidence(msg) {
		return
	}
	drafts := m.visiblePlans(*s, msg, owner)
	if len(drafts) == 0 {
		return
	}
	binding := taskPlanRequest{Space: owner.Space, AgentID: member.AgentID, MembershipID: member.MembershipID}
	matches, explicit := planTargets(*s, msg, binding, drafts, repository)
	binding.Explicit = explicit
	switch len(matches) {
	case 0:
		if !explicit {
			return
		}
	case 1:
		d := matches[0]
		binding.ID, binding.Version, binding.Revision, binding.Digest = d.ID, d.Version, d.Revision, d.Digest
	default:
		for _, d := range matches {
			binding.Choices = append(binding.Choices, d.ID)
		}
		slices.Sort(binding.Choices)
		binding.Choices = binding.Choices[:min(3, len(binding.Choices))]
	}
	if s.TaskPlans == nil {
		s.TaskPlans = make(map[uint64]taskPlanRequest)
	} else {
		s.TaskPlans = maps.Clone(s.TaskPlans)
	}
	s.TaskPlans[msg.Seq] = binding
}

// The registry is serialized by the manager, which may itself be waiting
// for the Room actor. Never read it from the message commit callback.
func (s *service) postMessage(ctx context.Context, msg PostMessage) (PostReceipt, error) {
	if msg.inferMentions && strings.Contains(msg.Text, "@") {
		mentions, err := s.inferMessageMentions(ctx, msg.Text)
		if err != nil {
			return PostReceipt{}, err
		}
		msg.Mentions = mentions
	}
	if s.isDirect && msg.Caller.Kind == "human" && s.isTaskRepository != nil {
		msg.taskRepository = s.isTaskRepository(msg.Text)
	}
	if s.isDirect && msg.Caller.Kind == "agent" && msg.ReplyTo == 0 && !msg.DurablePublication && !msg.FollowupNotice {
		msg.replyTurn = s.planCopies.currentTurn()
	}
	return callRoomWrite[PostReceipt](ctx, s.room, msg)
}

func (m *roomManager) isTaskRepository(text string) bool {
	link, single := planRepositoryLink(text)
	if !single {
		return false
	}
	_, err := m.taskRepository(m.collaborationSpaceID(), link)
	return err == nil
}

func planRepositoryLink(text string) (string, bool) {
	links := sourceTaskURL.FindAllString(text, 2)
	if len(links) == 0 {
		return "", false
	}
	return strings.TrimRight(links[0], ".,;!"), len(links) == 1
}

// An unresolved explicit reference also supersedes the old selection. A
// follow-up must not silently switch back after ambiguity or a platform error.
func planTargets(s RoomSnapshot, msg RoomMessage, scope taskPlanRequest, drafts []localtasks.DraftSummary, repository bool) ([]localtasks.DraftSummary, bool) {
	if !repository && sourceTaskURL.MatchString(msg.Text) {
		return nil, true
	}
	refs := planReference.FindAllStringSubmatch(msg.Text, 2)
	if len(refs) > 1 {
		return nil, true
	}
	var matches []localtasks.DraftSummary
	var named bool
	for _, d := range drafts {
		byName := len(refs) == 1 && (refs[0][2] == d.Title || len(refs[0][1]) >= 8 && strings.HasPrefix(d.ID, strings.ToLower(refs[0][1])))
		named = named || byName
		if byName || msg.ReplyTo == d.SourceSeq {
			matches = append(matches, d)
		}
	}
	if len(refs) > 0 && !named {
		return nil, true
	}
	if len(matches) > 0 {
		return matches, true
	}

	// Successful creations are ordered by their initiating message, never by
	// timestamps or directory order. Ties require clarification.
	var latest uint64
	for _, d := range drafts {
		latest = max(latest, d.SourceSeq)
	}
	var choice string
	for seq, prior := range s.TaskPlans {
		if seq <= latest || !prior.Explicit || prior.Space != scope.Space || prior.MembershipID != scope.MembershipID || prior.AgentID != scope.AgentID {
			continue
		}
		if s.Messages[seq-s.ClearedThrough-1].Author == msg.Author {
			latest, choice = seq, prior.ID
		}
	}
	for _, d := range drafts {
		if d.SourceSeq == latest || d.ID == choice {
			matches = append(matches, d)
		}
	}
	return matches, false
}

// Only source Agents use the send-time selection. The human sidebar selects
// its own task set and version. Resolve from immutable evidence before replay,
// so a later edit cannot redirect a lost launch response.
func (m *roomManager) bindTaskLaunch(room RoomSnapshot, msg RoomMessage, caller Caller, in *collaborationSelection) error {
	if link, single := planRepositoryLink(msg.Text); link != "" && (!single || link != in.RepositoryURL) {
		return invalidField("repository_url", "请核对启动消息中的唯一仓库地址。平台任务请保留原 task_url。")
	}
	ref := room.TaskPlans[msg.Seq]
	space := m.collaborationSpaceID()
	if in.TaskSet != "" && in.TaskSet != ref.ID {
		// An explicit combined create/start request predates its own v1.
		owner := localtasks.Owner{RoomIdentity: room.RoomIdentity, Space: space, Human: msg.Author.ID}
		for _, d := range m.taskSets.Drafts(owner) {
			if d.ID == in.TaskSet && d.SourceSeq == msg.Seq && d.AgentID == caller.ID && d.MembershipID == caller.MembershipID {
				if in.TaskVersion > 1 {
					return ErrConflict
				}
				in.TaskVersion = 1
				return nil
			}
		}
		return invalidField("task_set", "计划与本次消息不符。请核对本次启动请求。原私信中启动已有计划时省略 task_set，勿沿用旧建稿回执。")
	}
	if ref.ID == "" || ref.Version == 0 || ref.Digest == "" {
		return invalidField("source_seq", "启动消息未确定唯一内置计划。请用户回复建稿消息或指定《完整标题》和代码仓库，平台任务请保留原链接。")
	}
	if ref.Space != space || ref.AgentID != caller.ID || ref.MembershipID != caller.MembershipID {
		return ErrIdentity
	}
	if in.TaskVersion != 0 && in.TaskVersion != ref.Version {
		return conflictReason("task_version", "指定版本与启动消息绑定的版本不符。", "请重新核对目标和已发布版本。")
	}
	in.TaskSet, in.TaskVersion = ref.ID, ref.Version
	return nil
}
