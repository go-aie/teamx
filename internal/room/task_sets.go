package room

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

const taskSetsPath = "/v1/collaboration/tasksets"

// ZIP and raw files are base64 JSON. Only authenticated human requests
// receive this larger allowance in the access envelope inspector.
const taskSetRequestLimit = 52 << 20
const taskSetResponseLimit = 256 << 20 // worst-case JSON escaping of Markdown

type taskSetRequest struct {
	ServiceInfo
	Caller Caller `json:"caller"`
	Action string `json:"action"`
	localtasks.Change
	SourceSeq uint64           `json:"source_seq,omitempty"`
	Version   uint64           `json:"version,omitempty"`
	Plan      *localtasks.Plan `json:"task_plan,omitempty"`
	ZIP       []byte           `json:"zip,omitempty"`
	Files     []taskSetFile    `json:"files,omitempty"`
	Path      string           `json:"path,omitempty"`
}

type taskSetFile struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

func (m *roomManager) taskSetOwner(ctx context.Context, q taskSetRequest) (localtasks.Owner, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var o localtasks.Owner
	e, err := m.workspaceRoom(q.RoomIdentity)
	svc, _ := m.runtimeServiceLocked(q.RoomIdentity)
	if err != nil || e.Selection.Collaboration || e.Status != "ready" || m.closing || svc == nil || svc.info != q.ServiceInfo || svc.closing.Load() || svc.restarting.Load() {
		return o, ErrIdentity
	}
	if m.roomBusyLocked(q.RoomIdentity) {
		return o, ErrBusy
	}
	o.Space = m.collaborationSpaceID()
	o.RoomIdentity = q.RoomIdentity
	if q.Caller.Kind == "human" {
		if q.Caller.MembershipID != "" || !validText(q.Caller.ID) || q.SourceSeq != 0 {
			return o, ErrIdentity
		}
		o.Human = q.Caller.ID
		return o, nil
	}
	// A source member may only draft an inline plan under a visible human
	// request. It cannot list, read or change the user's other drafts.
	if q.Action != "create" || q.Plan == nil || q.SourceSeq == 0 {
		return o, ErrIdentity
	}
	if err = m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: q.ServiceInfo, Caller: q.Caller}); err != nil {
		return o, err
	}
	m.mu.Unlock()
	snapshot, err := svc.store.LoadRoom()
	m.mu.Lock()
	if err == nil {
		err = m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: q.ServiceInfo, Caller: q.Caller})
	}
	if err != nil {
		return o, err
	}
	msg, err := roomHumanMessage(snapshot, q.SourceSeq)
	if err != nil || !roomVisible(msg, q.Caller, true) {
		return o, ErrIdentity
	}
	o.Human = msg.Author.ID
	return o, nil
}

func (m *roomManager) handleTaskSets(w http.ResponseWriter, r *http.Request) (any, error) {
	var q taskSetRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, taskSetRequestLimit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil || dec.Decode(new(any)) != io.EOF {
		return nil, ErrRequest
	}
	o, err := m.taskSetOwner(r.Context(), q)
	if err != nil {
		return nil, err
	}
	if o.Human != requestOperator(r) || o.Space == "" || o.Space != requestSpaceID(r) {
		return nil, ErrIdentity
	}
	m.store.taskSetLife.RLock()
	defer m.store.taskSetLife.RUnlock()
	if err = m.store.check(false); err != nil {
		return nil, err
	}
	if q.Caller.Kind == "agent" {
		if !safeMembershipID(q.Operation) {
			return nil, invalidField("operation_id", "需要稳定的草稿操作 ID。")
		}
		// Keep a member's draft retries separate from human operations and
		// subsequent requests, including a new membership of the same Agent.
		key, _ := json.Marshal([]any{q.Caller, q.SourceSeq, q.Operation})
		q.Operation = fmt.Sprintf("agent.%x", sha256.Sum256(key))
	}
	result, err := runTaskSet(r.Context(), m.taskSets, o, q)
	switch {
	case errors.Is(err, localtasks.ErrDenied):
		return nil, ErrIdentity
	case errors.Is(err, localtasks.ErrConflict):
		return nil, conflictReason("task_set", err.Error(), "请重新查看当前任务集。")
	}
	return result, err
}

func runTaskSet(ctx context.Context, store *localtasks.Store, o localtasks.Owner, q taskSetRequest) (any, error) {
	inputs := 0
	for _, present := range []bool{q.Plan != nil, q.ZIP != nil, q.Files != nil} {
		if present {
			inputs++
		}
	}
	writeDefinition := q.Action == "create" || q.Action == "update"
	if writeDefinition && inputs != 1 || !writeDefinition && inputs != 0 {
		return nil, invalidField("task_plan", "新建或更新时请只提供一份任务定义。")
	}
	if (q.Action == "complete" || q.Action == "cancel") != (q.Task != "") || q.Reason != "" && q.Action != "cancel" || (q.Action == "file" || q.Action == "image") != (q.Path != "") {
		return nil, ErrRequest
	}
	needsVersion := q.Action == "image" || q.Action == "file" || q.Action == "files" || q.Action == "export" || q.Action == "copy"
	if needsVersion != (q.Version > 0) {
		return nil, invalidField("version", "查看原文、导出或复制时请指定定义版本。")
	}
	create := q.Action == "create" || q.Action == "copy"
	if create && q.Caller.Kind == "human" && !safeMembershipID(q.Operation) || !create && q.Operation != "" {
		return nil, invalidField("operation_id", "新建或复制时需要稳定的操作 ID。")
	}
	if (q.Action == "list" || q.Action == "create") != (q.ID == "") {
		return nil, ErrRequest
	}
	if (q.Action == "update" || q.Action == "complete" || q.Action == "cancel" || q.Action == "archive") != (q.Expected > 0) {
		return nil, invalidField("expected_revision", "修改时请提供当前 revision。")
	}
	var p *localtasks.Package
	var err error
	switch q.Action {
	case "list":
		return store.List(o)
	case "get":
		return store.Get(o, q.ID)
	case "image", "file", "files", "export", "copy":
		p, err = store.Read(o, q.ID, q.Version)
		if err != nil {
			return nil, err
		}
		switch q.Action {
		case "image", "file":
			data, ok := p.Files[q.Path]
			if !ok {
				return nil, invalidField("path", "该版本中没有此文件。")
			}
			if q.Action == "image" {
				mime, _, err := workspaceImage(ctx, data)
				if err != nil {
					return nil, invalidField("path", "当前图片无法预览，请下载任务包查看。")
				}
				return map[string]any{"mime": mime, "data": data}, nil
			}
			return taskSetFile{q.Path, data}, nil
		case "files":
			var files []taskSetFile
			for _, name := range slices.Sorted(maps.Keys(p.Files)) {
				files = append(files, taskSetFile{name, p.Files[name]})
			}
			return files, nil
		case "export":
			data, err := p.ZIP()
			return taskSetFile{q.ID + ".zip", data}, err
		case "copy":
			q.Action = "create"
			q.ID = ""
		}
	case "create", "update":
		switch {
		case q.Plan != nil:
			p, err = q.Plan.Package()
		case q.ZIP != nil:
			p, err = localtasks.ParseZIP(q.ZIP)
		case q.Files != nil:
			var files []localtasks.File
			for _, f := range q.Files {
				files = append(files, localtasks.File{Name: f.Name, Data: f.Data})
			}
			p, err = localtasks.Parse(files)
		}
		if err != nil {
			return nil, invalidField("task_plan", err.Error())
		}
	case "complete", "cancel", "archive":
	default:
		return nil, ErrRequest
	}
	view, err := store.Apply(o, q.Action, q.Change, p)
	if err != nil {
		return nil, err
	}
	if q.Caller.Kind == "agent" {
		return view.Summary, nil
	}
	return view, nil
}
