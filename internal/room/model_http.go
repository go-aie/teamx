package room

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"sort"

	"github.com/go-aie/teamx/internal/modelrouting"
)

// Only the public preset and its matching conditions belong in the form.
type modelRoutingView struct {
	DisplayName    string                 `json:"display_name,omitempty"`
	Description    string                 `json:"description,omitempty"`
	InitialProfile string                 `json:"initial_profile,omitempty"`
	Protocol       string                 `json:"protocol"`
	ModelID        string                 `json:"model_id"`
	BaseURL        string                 `json:"base_url"`
	Profiles       []modelrouting.Profile `json:"profiles"`
}

func modelRoutingOptions(p modelrouting.Plugin) *modelRoutingView {
	if p.ID == "" {
		return nil
	}
	return &modelRoutingView{
		DisplayName: p.DisplayName, Description: p.Description, InitialProfile: p.InitialProfile,
		Protocol: p.Protocol, ModelID: p.ModelID, BaseURL: p.BaseURL, Profiles: p.Profiles,
	}
}

type modelMemberView struct {
	MemberIdentity
	Selection      modelSelection   `json:"selection"`
	Version        uint64           `json:"version"`
	TargetEntryID  string           `json:"target_entry_id"`
	TargetRevision uint64           `json:"target_revision"`
	Actual         *modelActualView `json:"actual,omitempty"`
	OperationID    string           `json:"operation_id,omitempty"`
}
type modelActualView struct {
	EntryID         string `json:"entry_id"`
	Revision        uint64 `json:"revision"`
	ModelID         string `json:"model_id"`
	Generation      string `json:"generation"`
	Pending         bool   `json:"pending"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	AutoProfile     string `json:"auto_profile,omitempty"`
}

func (c *modelController) memberViewLocked(ref memberModelReference) modelMemberView {
	entry, _ := c.manager.config.models.catalog().resolve(ref.Selection)
	v := modelMemberView{MemberIdentity: ref.MemberIdentity, Selection: ref.Selection, Version: ref.Version, TargetEntryID: entry.ID, TargetRevision: entry.Revision, OperationID: c.manager.config.models.gate(ref.MemberIdentity)}
	path := filepath.Join(c.manager.roomDir(ref.RoomID), "agents", ref.MembershipID, "session.json")
	if reference, _, err := readSessionReference(path, ref.MemberIdentity); err == nil && reference.Directory != "" {
		snapshot := filepath.Join(filepath.Dir(path), reference.Directory+".model.json")
		if frozen, err := readModelSessionSnapshot(snapshot, ref.MemberIdentity, reference.Directory); err == nil {
			model := frozen.Profile.Model
			v.Actual = &modelActualView{
				EntryID: frozen.EntryID, Revision: frozen.EntryRevision, Generation: reference.Directory, Pending: reference.Pending,
				ModelID: model.ModelID, ReasoningEffort: model.ReasoningEffort, AutoProfile: model.AutoProfile,
			}
		}
	}
	return v
}
func (c *modelController) viewLocked(op *modelChangeOperation) any {
	type progress struct {
		MemberIdentity
		Status   string `json:"status"`
		Error    string `json:"error,omitempty"`
		EntryID  string `json:"entry_id"`
		Revision uint64 `json:"revision"`
	}
	members := []progress{}
	completed, waiting, failed := 0, 0, 0
	for _, member := range op.Members {
		status := "waiting"
		if member.Error != "" {
			status = "failed"
		}
		if !member.Rotate && op.Committed && c.memberCompleted(member) {
			status = "completed"
		} else {
			if c.memberCompleted(member) {
				status = "completed"
			}
		}
		switch status {
		case "completed":
			completed++
		case "failed":
			failed++
		default:
			waiting++
		}
		members = append(members, progress{member.MemberIdentity, status, member.Error, member.Target.EntryID, member.Target.EntryRevision})
	}
	// Older servers journaled stale saves before checking the catalog version.
	// Keep them queryable without treating them as pending work after a reload.
	superseded := op.Status == "failed" && !op.Committed && op.Target == nil && op.Input.Kind == "save" &&
		op.Input.ExpectedVersion < c.manager.config.models.catalogVersion()
	return struct {
		ID         string     `json:"id"`
		Status     string     `json:"status"`
		Message    string     `json:"message,omitempty"`
		Committed  bool       `json:"committed"`
		Superseded bool       `json:"superseded,omitempty"`
		Completed  int        `json:"completed"`
		Waiting    int        `json:"waiting"`
		Failed     int        `json:"failed"`
		Members    []progress `json:"members"`
	}{op.ID, op.Status, op.Message, op.Committed, superseded, completed, waiting, failed, members}
}
func (m *roomManager) serveModels(w http.ResponseWriter, r *http.Request) {
	if m.modelControl == nil {
		if c := m.config.modelStartup; c != nil && c.externalOnly() {
			if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
				// Authenticated service maintenance also reads this projection.
				_ = writeJSON(w, map[string]any{"service_epoch": m.epoch, "catalog": c.Models, "members": []modelMemberView{}, "operations": []any{}, "entry_states": map[string]any{}})
				return
			}
			writeAPIError(w, invalidField("", "当前仅使用外部 Agent。请在服务端通过 --setup-model 启用内置 Agent。"))
			return
		}
		writeAPIError(w, &requestDiagnostic{cause: ErrRequest, Message: "此实例尚未迁移到托管模型列表；现阶段不开放模型写入。"})
		return
	}
	c := m.modelControl
	if r.Method == http.MethodPost && r.URL.Path == "/v1/models/member-reasoning" {
		c.serveMemberReasoning(w, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
		m.mu.Lock()
		defer m.mu.Unlock()
		refs, err := c.referencesLocked()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		members := []modelMemberView{}
		for _, ref := range refs {
			members = append(members, c.memberViewLocked(ref))
		}
		operations := []any{}
		operationIDs := make([]string, 0, len(c.operations))
		for id := range c.operations {
			operationIDs = append(operationIDs, id)
		}
		sort.Slice(operationIDs, func(i, j int) bool {
			a, b := c.operations[operationIDs[i]], c.operations[operationIDs[j]]
			if a.CreatedAt.Equal(b.CreatedAt) {
				return a.ID < b.ID
			}
			return a.CreatedAt.After(b.CreatedAt)
		})
		for _, id := range operationIDs {
			operations = append(operations, c.viewLocked(c.operations[id]))
		}
		type entryState struct {
			Validated            bool     `json:"validated"`
			CredentialConfigured bool     `json:"credential_configured"`
			Templates            []string `json:"templates"`
		}
		states := map[string]entryState{}
		for _, entry := range m.config.models.catalog().Entries {
			templates, err := c.templateReferencesLocked(entry.ID)
			if err != nil {
				writeAPIError(w, err)
				return
			}
			_, keyErr := c.service.credentials.get(entry.CredentialRef)
			var receipt modelValidation
			receiptErr := readSnapshot(filepath.Join(filepath.Dir(c.service.credentials.dir), "model-validations", entry.executionDigest()+".json"), &receipt, maxPrivateFileBytes)
			states[entry.ID] = entryState{receiptErr == nil && currentValidation(entry, receipt, c.service.launcher.Routing), keyErr == nil, templates}
		}
		var migration modelMigration
		_ = readSnapshot(filepath.Join(filepath.Dir(c.service.credentials.dir), "model-migration.json"), &migration, maxRoomsFileBytes)
		migration.Files = nil // Targets and private backup paths never enter the response.
		_ = json.NewEncoder(w).Encode(struct {
			ServiceEpoch string                `json:"service_epoch"`
			Defaults     *deploymentModel      `json:"model_defaults,omitempty"`
			Routing      *modelRoutingView     `json:"model_routing,omitempty"`
			Catalog      modelCatalog          `json:"catalog"`
			Members      []modelMemberView     `json:"members"`
			Operations   []any                 `json:"operations"`
			EntryStates  map[string]entryState `json:"entry_states"`
			Migration    any                   `json:"migration,omitempty"`
		}{m.epoch, m.config.access.deploymentModel(), modelRoutingOptions(c.service.launcher.Routing), m.config.models.catalog(), members, operations, states, struct {
			Status    string `json:"status"`
			Rooms     int    `json:"rooms"`
			Templates int    `json:"templates"`
		}{migration.Status, migration.Rooms, migration.Templates}})
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/v1/models/change" {
		var input modelChangeInput
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
			writeAPIError(w, ErrRequest)
			return
		}
		if input.ServiceEpoch != m.epoch {
			writeAPIError(w, ErrIdentity)
			return
		}
		op, err := c.submit(input, requestOperator(r))
		input.APIKey = ""
		if err != nil {
			writeAPIError(w, err)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(op)
		return
	}
	if r.URL.Path == "/v1/models/operation" {
		if r.Method == http.MethodGet {
			m.mu.Lock()
			defer m.mu.Unlock()
			op := c.operations[r.URL.Query().Get("id")]
			if op == nil {
				writeAPIError(w, ErrRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(c.viewLocked(op))
			return
		}
		if r.Method == http.MethodPost {
			var req struct {
				ID           string `json:"id"`
				Action       string `json:"action"`
				ServiceEpoch string `json:"service_epoch"`
				Caller       Caller `json:"caller"`
			}
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF || req.ServiceEpoch != m.epoch {
				writeAPIError(w, ErrRequest)
				return
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			op := c.operations[req.ID]
			if op == nil || op.Owner != requestOperator(r) {
				writeAPIError(w, ErrIdentity)
				return
			}
			if req.Action == "cancel" {
				if op.Status != "validating" {
					writeAPIError(w, ErrConflict)
					return
				}
				op.Status = "cancelled"
				op.Message = "已取消，未提交配置。"
				if err := c.persist(op); err != nil {
					writeAPIError(w, err)
					return
				}
			} else if req.Action == "retry" {
				if c.running[op.ID] {
					_ = json.NewEncoder(w).Encode(c.viewLocked(op))
					return
				}
				if op.Status == "completed" {
					_ = json.NewEncoder(w).Encode(c.viewLocked(op))
					return
				}
				if op.Target == nil {
					writeAPIError(w, ErrConflict)
					return
				}
				// Completed members are skipped by the durable rotation ID, including
				// after a restart between rotation completion and journal persistence.
				c.launchLocked(op, true)
			} else {
				writeAPIError(w, ErrRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(c.viewLocked(op))
			return
		}
	}
	writeAPIError(w, ErrRequest)
}
