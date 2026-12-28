package room

import (
	"net/http"
	"regexp"
	"strings"
)

const sourceTaskPreviewPath = "/v1/collaboration/source-task-preview"
const sourceTaskLinkPath = "/v1/collaboration/link"

type sourceTaskLinkRequest struct {
	ServiceInfo
	Caller    Caller `json:"caller"`
	SourceSeq uint64 `json:"source_seq"`
}

// Extract only the original token. Provider-specific validation stays with
// the same resolver used by the human preview and launch paths.
var sourceTaskURL = regexp.MustCompile("https?://[^[:space:]<>\x60\\[\\]（）()，。！？、；「」【】]+")

func (m *roomManager) sourceTaskLink(r *http.Request, req sourceTaskLinkRequest) (any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snapshot, err := m.collaborationSourceSnapshotLocked(r.Context(), req.ServiceInfo, req.Caller)
	if err != nil {
		return nil, err
	}
	msg, err := roomHumanMessage(snapshot, req.SourceSeq)
	if err != nil || !snapshot.visibleTo(msg, req.Caller, true) || msg.Author.ID != requestOperator(r) {
		return nil, ErrIdentity
	}
	urls := sourceTaskURL.FindAllString(msg.Text, 2)
	if len(urls) != 1 {
		return nil, invalidField("source_seq", "请在同一条请求中提供一个任务链接。")
	}
	var q taskLinkRequest
	q.RoomIdentity, q.ServiceEpoch, q.Caller = req.RoomIdentity, req.ServiceEpoch, Caller{Author: msg.Author}
	q.TaskURL = strings.TrimRight(urls[0], ".,;!")
	q.Root, err = m.collaborationLaunchTaskURL(q.TaskURL, q.Root)
	if err != nil {
		return nil, err
	}
	file, err := m.readPlatforms()
	if err != nil {
		return nil, err
	}
	for _, p := range file.Platforms {
		if p.Provider != q.Root.Provider || p.URL != q.Root.Instance {
			continue
		}
		if q.PlatformID != "" {
			return nil, invalidField("platform_id", "有多个匹配账号，请在「任务 → ＋ → 关联已有任务」中选择账号查看范围。")
		}
		q.PlatformID = p.ID
	}
	if q.PlatformID == "" {
		return nil, invalidField("platform_id", "请先连接任务链接对应的来源账号。")
	}
	a, _, err := m.resolvePlatformAccountLocked(q.RoomIdentity, q.PlatformID, q.Root.Provider)
	if err != nil {
		return nil, taskLinkError(err)
	}
	q.Binding, q.PlatformVersion = taskLinkBinding(a), a.PlatformVersion
	if r.URL.Path == sourceTaskPreviewPath {
		return m.taskLinkLocked(r, taskLinkPreviewPath, q, &req)
	}
	// One request per human message, even if another member picks up a retry.
	q.OperationID = "link-" + taskLinkDigest([]any{req.RoomIdentity, msg.Author, req.SourceSeq})
	if _, err = m.taskLinkLocked(r, taskLinkSavePath, q, &req); err != nil {
		return nil, err
	}
	return map[string]string{"status": "linked", "message": "已关联到本会话，仅你可见。请打开本会话的「任务」查看。"}, nil
}
