package room

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Runtime is frozen with the Room; credential values are never read into it.
type teamRuntime struct {
	ManagedModels bool `json:"managed_models,omitempty" toml:"-"`
	DSH           struct {
		BinaryPath string       `json:"binary_path" toml:"binary_path"`
		BinaryArgs []string     `json:"binary_args,omitempty" toml:"binary_args"`
		Artifact   dsh.Artifact `json:"artifact,omitzero" toml:"artifact"`
	} `json:"dsh" toml:"dsh"`
	Model dsh.ModelConfig `json:"model,omitzero" toml:"model"`
}

type teamMember struct {
	AgentName        string            `json:"agent_name,omitempty"`
	ModelSelection   *modelSelection   `json:"model_selection,omitempty"`
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Instructions     string            `json:"instructions,omitempty"`
	InstructionsFile string            `json:"instructions_file,omitempty"`
	ToolEnv          map[string]string `json:"tool_env,omitempty"`
}

type teamDefinition struct {
	Scheduling     schedulingMode   `json:"scheduling,omitempty"`
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	Description    string           `json:"description"`
	OpeningMessage string           `json:"opening_message"`
	Runtime        *teamRuntime     `json:"runtime,omitempty"`
	Members        []teamMember     `json:"members"`
	Workspace      *workspaceConfig `json:"workspace,omitempty"`
	resources      []roomResource
}

type teamSummary struct {
	ID             string              `json:"id"`
	Name           string              `json:"name"`
	Description    string              `json:"description"`
	OpeningMessage string              `json:"opening_message"`
	Members        []teamMemberSummary `json:"members"`
}

type teamMemberSummary struct {
	Source    *RoomIdentity `json:"source,omitempty"`
	AgentName string        `json:"agent_name,omitempty"`
	ID        string        `json:"id"`
	Name      string        `json:"name"`
}

func (r teamRuntime) profile() dshProfile {
	return dshProfile{managedModel: r.ManagedModels, BinaryPath: r.DSH.BinaryPath, BinaryArgs: slices.Clone(r.DSH.BinaryArgs), Artifact: r.DSH.Artifact, Model: r.Model.Clone()}
}

func validateTeamRuntime(r teamRuntime) error {
	p := r.profile()
	if r.ManagedModels {
		p.Model = launcherCheckModel()
	}
	return dsh.CheckConfig(dsh.Options{BinaryPath: p.BinaryPath, BinaryArgs: p.BinaryArgs, Artifact: p.Artifact, Model: p.Model})
}

// A missing directory is an empty catalog. Runtime overrides replace the whole default.
func loadTeams(dir string, defaults *teamRuntime, catalogs ...*platforms.Catalog) (map[string]teamDefinition, error) {
	teams := map[string]teamDefinition{}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return teams, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		root := filepath.Join(dir, entry.Name())
		source := os.DirFS(root)
		var team teamDefinition
		if err := readTeamFile(source, "team.json", &team); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("%s/team.json: %w", root, err)
		}
		if defaults != nil && defaults.ManagedModels && team.Runtime != nil && !team.Runtime.ManagedModels {
			return nil, fmt.Errorf("%w: template runtime overrides require migration", ErrRequest)
		}
		for _, member := range team.Members {
			if member.ModelSelection != nil && (defaults == nil || !defaults.ManagedModels) {
				return nil, fmt.Errorf("%w: template model selection requires model catalog execution", ErrRequest)
			}
		}
		if team.Runtime == nil && defaults != nil {
			resolved := *defaults
			resolved.DSH.BinaryArgs = slices.Clone(defaults.DSH.BinaryArgs)
			resolved.Model = defaults.Model.Clone()
			team.Runtime = &resolved
		}
		resources, err := collectResources(source, ".", map[string]bool{"team.json": true})
		if err != nil {
			return nil, fmt.Errorf("team %s resources: %w", team.ID, err)
		}
		if err := validateTeam(&team, source, catalogs...); err != nil {
			return nil, fmt.Errorf("%s/team.json: %w", root, err)
		}
		if _, exists := teams[team.ID]; exists {
			return nil, fmt.Errorf("%w: duplicate team id %q in %s", ErrRequest, team.ID, root)
		}
		if len(teams) >= maxMembers {
			return nil, ErrCapacity
		}
		team.resources = resources
		teams[team.ID] = team
	}
	return teams, nil
}

func validateTeam(team *teamDefinition, source fs.FS, catalogs ...*platforms.Catalog) error {
	if _, err := team.Scheduling.effective(); err != nil {
		return err
	}
	if !teamIdentifier(team.ID) || !validText(team.Name) || len(team.Name) > 256 || !validText(team.Description) ||
		!validText(team.OpeningMessage) || len(team.OpeningMessage) > maxTextBytes || len(team.Members) == 0 || len(team.Members) > maxMembers {
		return fmt.Errorf("%w: id, name, description, opening_message and 1..%d members required", ErrRequest, maxMembers)
	}
	if team.Runtime == nil {
		return fmt.Errorf("%w: runtime required in config.toml or team.json", ErrRequest)
	}
	if err := validateTeamRuntime(*team.Runtime); err != nil {
		return fmt.Errorf("runtime: %w", err)
	}
	if team.Workspace != nil {
		if len(team.Workspace.MemberDirectories) != 0 {
			return fmt.Errorf("%w: team templates cannot specify member_directories", ErrRequest)
		}
		w, err := normalizeWorkspace(*team.Workspace, true, catalogs...)
		if err != nil {
			return err
		}
		team.Workspace = &w
	}
	seen := map[string]bool{}
	for i := range team.Members {
		member := &team.Members[i]
		if !teamIdentifier(member.ID) || !validText(member.Name) || seen[member.ID] || member.AgentName != "" && !validAgentName(member.AgentName) {
			return fmt.Errorf("%w: invalid or duplicate member id %q", ErrRequest, member.ID)
		}
		seen[member.ID] = true
		if member.ModelSelection != nil {
			if err := member.ModelSelection.validate(); err != nil {
				return err
			}
		}
		if (member.Instructions == "") == (member.InstructionsFile == "") {
			return fmt.Errorf("%w: member %s requires exactly one of instructions and instructions_file", ErrRequest, member.ID)
		}
		if member.InstructionsFile != "" {
			if !safeResourcePath(member.InstructionsFile) {
				return fmt.Errorf("%w: member %s instructions_file %q", ErrRequest, member.ID, member.InstructionsFile)
			}
			// collectResources rejects all symlinks, including parent components.
			data, err := fs.ReadFile(source, member.InstructionsFile)
			if err != nil {
				return fmt.Errorf("member %s instructions_file: %w", member.ID, err)
			}
			member.Instructions = string(data)
		}
		if !validText(member.Instructions) || len(member.Instructions) > 1<<20 {
			return fmt.Errorf("%w: member %s instructions", ErrRequest, member.ID)
		}
		keyEnv := team.Runtime.Model.APIKeyEnv
		if team.Runtime.ManagedModels {
			keyEnv = "OPENAI_API_KEY"
		}
		if err := dsh.CheckToolEnv(member.ToolEnv, keyEnv); err != nil {
			return fmt.Errorf("member %s: %w", member.ID, err)
		}
		for k, v := range member.ToolEnv {
			if isRoomToolEnv(k) || k == "TEAMX_CLI" {
				return fmt.Errorf("%w: member %s overrides identity %s", ErrIdentity, member.ID, k)
			}
			// Explicit relative resource bindings are resolved inside each Room copy.
			if strings.HasPrefix(v, "./") && !safeResourcePath(strings.TrimPrefix(v, "./")) {
				return fmt.Errorf("%w: member %s tool_env %s resource path", ErrRequest, member.ID, k)
			}
			if strings.HasPrefix(v, "./") {
				if _, err := fs.Stat(source, strings.TrimPrefix(v, "./")); err != nil {
					return fmt.Errorf("member %s tool_env %s: %w", member.ID, k, err)
				}
			}
		}
	}
	return nil
}

func safeResourcePath(p string) bool {
	return fs.ValidPath(p) && p != "." && !strings.Contains(p, "\\")
}

func collectResources(source fs.FS, root string, excluded map[string]bool) ([]roomResource, error) {
	resources := []roomResource{}
	total := 0
	err := fs.WalkDir(source, root, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlink resource %s", ErrRequest, p)
		}
		if entry.IsDir() {
			if strings.HasPrefix(entry.Name(), ".") && p != root || strings.HasPrefix(entry.Name(), "_") {
				return fs.SkipDir
			}
			return nil
		}
		rel := strings.TrimPrefix(p, root+"/")
		if root == "." {
			rel = p
		}
		if excluded[rel] {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > 4<<20 || int64(total)+info.Size() > 4<<20 || len(resources) >= 1024 {
			return ErrCapacity
		}
		data, err := fs.ReadFile(source, p)
		if err != nil {
			return err
		}
		total += len(data)
		if total > 4<<20 {
			return ErrCapacity
		}
		resources = append(resources, roomResource{Path: rel, Data: data, Executable: strings.HasSuffix(rel, ".sh") || info.Mode()&0111 != 0})
		return nil
	})
	return resources, err
}

const groupMemberRole = "Respect the requested speaking order and who was addressed. If you need another member's reply first, end this turn silently so they can run. Their message will wake you. Do not wait or poll. Speak only when asked or when you can add a useful result, correction or question."

func (m *roomManager) prepare(selection roomSelection) (roomIndexEntry, error) {
	var defaultName, openingMessage string
	var sourceRuntime *teamRuntime
	var members []teamMember
	var resources []roomResource
	mode := schedulingSerial
	w := workspaceConfig{Root: "workspaces"}
	if group := selection.Group; group != nil {
		if len(group.Sources) != 0 {
			return roomIndexEntry{}, ErrRequest
		}
		for _, target := range group.Members {
			members = append(members, teamMember{ID: target.AgentID, Name: target.AgentID, Instructions: groupMemberRole})
		}
		return m.prepareGroup(selection, members)
	} else if selection.IsDirect {
		role, ok := builtinAgentRole(selection.AgentRoleID)
		if !ok {
			return roomIndexEntry{}, fmt.Errorf("%w: agent role unavailable", ErrRequest)
		}
		if m.defaultRuntime == nil && selection.MemberDevice == "" {
			return roomIndexEntry{}, fmt.Errorf("%w: direct conversations require runtime in config.toml", ErrRequest)
		}
		defaultName, openingMessage, sourceRuntime = role.Name, role.OpeningMessage, m.defaultRuntime
		members = []teamMember{{ID: role.ID, Name: role.Name, Instructions: role.Instructions}}
	} else {
		team, ok := m.teams[selection.TeamID]
		if !ok {
			return roomIndexEntry{}, fmt.Errorf("%w: team %q unavailable; configure --teams-dir", ErrRequest, selection.TeamID)
		}
		defaultName, openingMessage, sourceRuntime = team.Name, team.OpeningMessage, team.Runtime
		members, resources = team.Members, team.resources
		var err error
		mode, err = team.Scheduling.effective()
		if err != nil {
			return roomIndexEntry{}, err
		}
		if team.Workspace != nil {
			w.Root = team.Workspace.Root // Repository/binding are suggestions only.
		}
	}
	e, err := m.prepareRoomConfiguration(selection, defaultName, openingMessage, sourceRuntime, members, resources, mode, w)
	if err != nil {
		return e, err
	}
	return e, validateInitialization(e, *e.Initialization, m.platformCatalog)
}

func (m *roomManager) prepareGroup(selection roomSelection, members []teamMember) (roomIndexEntry, error) {
	e, err := m.prepareRoomConfiguration(selection, "讨论", "开始讨论", m.defaultRuntime, members, nil, selection.Group.Scheduling, workspaceConfig{Root: "workspaces"})
	if err != nil {
		return e, err
	}
	return e, validateInitialization(e, *e.Initialization, m.platformCatalog)
}

// Both templates and built-in collaboration use the same identity allocation
// and frozen configuration. Callers validate the complete initialization before
// its first durable commit.
func (m *roomManager) prepareRoomConfiguration(selection roomSelection, defaultName, openingMessage string, sourceRuntime *teamRuntime, members []teamMember, resources []roomResource, mode schedulingMode, w workspaceConfig) (roomIndexEntry, error) {
	remoteOnly := selection.remoteOnly()
	if sourceRuntime == nil && !remoteOnly {
		return roomIndexEntry{}, fmt.Errorf("%w: runtime is missing in config.toml", ErrRequest)
	}
	// Reuse identity allocation and durable initialization, with no runtime lookup.
	id, err := newOpaqueID()
	if err != nil {
		return roomIndexEntry{}, err
	}
	instance, err := newOpaqueID()
	if err != nil {
		return roomIndexEntry{}, err
	}
	name := selection.Name
	if name == "" {
		name = defaultName
	}
	e := newRoomEntry(selection, id, instance, name)
	var runtime *teamRuntime
	if !remoteOnly {
		copy := *sourceRuntime
		copy.DSH.BinaryArgs = slices.Clone(sourceRuntime.DSH.BinaryArgs)
		copy.Model = sourceRuntime.Model.Clone()
		runtime = &copy
	}
	init := &roomInitialization{Config: managedRoomConfig{Scheduling: mode, PlatformToolsVersion: 1, Version: managedConfigVersion, RoomIdentity: e.RoomIdentity, Name: name, TeamID: selection.TeamID,
		IsDirect: selection.IsDirect, AgentRoleID: selection.AgentRoleID,
		Runtime: runtime, OpeningMessage: openingMessage, SessionMaxTurns: m.maxTurns, Workspace: &w, WorkspaceVersion: 1}, Resources: resources}
	if selection.Group != nil && len(selection.Group.Members) != len(members) {
		return e, ErrIdentity
	}
	for i, member := range members {
		membership, err := newOpaqueID()
		if err != nil {
			return e, err
		}
		if !selection.IsDirect && member.AgentName != "" {
			if e.AgentNames == nil {
				e.AgentNames = map[string]agentDisplayName{}
			}
			e.AgentNames[membership] = agentDisplayName{AgentID: member.ID, AgentName: member.AgentName}
		}
		init.Config.Members = append(init.Config.Members, managedMember{MemberState: MemberState{AgentID: member.ID, MembershipID: membership,
			Runner: selection.runner(init.Config, i, member.ID, "")}, Name: member.Name, Instructions: member.Instructions,
			ToolEnv: member.ToolEnv, Workspace: workspaceMemberPath(w, membership)})
		configured := &init.Config.Members[i]
		if device := configured.Runner.Device; device != "" {
			if member.ModelSelection != nil || len(member.ToolEnv) != 0 || len(resources) != 0 || !equalWorkspace(w, workspaceConfig{Root: "workspaces"}) {
				return e, invalidField("members", fmt.Sprintf("设备成员 %s 不能指定内置模型、工具环境或共享资源。", member.ID))
			}
			runner, choice, err := m.selectMemberDevice(device, configured.Runner.Runtime, selection)
			if err == nil && choice != selection.deviceChoice(i) {
				return e, conflictReason("member_device", "设备模型或推理强度已变化，未创建会话。", "请刷新后重新确认。")
			}
			if err != nil {
				if selection.Group == nil {
					return e, err
				}
				return e, fmt.Errorf("成员 %s: %w", member.ID, err)
			}
			configured.Runner.Host = runner.Host
			if selection.IsDirect {
				e.Selection.MemberMaterials = runner.MemberMaterials
				e.Selection.UnifiedDM = runner.UnifiedDM
				configured.Runner = runner
				configured.Instructions = remoteAssistantRole
			}
		} else if member.ModelSelection != nil || runtime.ManagedModels {
			selection := modelSelection{Mode: "default"}
			if member.ModelSelection != nil {
				selection = *member.ModelSelection
			}
			configured.ModelSelection = &selection
			configured.ModelSelectionVersion = 1
		}
	}
	e.Initialization = init
	return e, nil
}

func newRoomEntry(selection roomSelection, id, instance, name string) roomIndexEntry {
	if selection.Group != nil {
		group := *selection.Group
		group.Members = slices.Clone(group.Members)
		group.Sources = slices.Clone(group.Sources)
		selection.Group = &group
	}
	now := time.Now().UTC()
	return roomIndexEntry{roomSummary: roomSummary{RoomIdentity: RoomIdentity{RoomID: id, RoomInstance: instance}, TeamID: selection.TeamID,
		IsDirect: selection.IsDirect, AgentRoleID: selection.AgentRoleID, Name: name, CreateID: selection.CreateID, Status: "creating", CreatedAt: now, UpdatedAt: now}, Selection: selection}
}

func validSelection(s roomSelection) bool {
	if a := s.Avatar; a != (assistantAvatar{}) && (!s.IsDirect || s.CreateID == defaultAssistantCreateID || !teamIdentifier(a.Icon) || !teamIdentifier(a.Color)) {
		return false
	}
	if s.MemberMaterials && s.MemberTextOnly || s.UnifiedDM && !s.MemberMaterials {
		return false
	}
	if (s.MemberMaterials || s.MemberTextOnly) && (s.MemberDevice == "" || s.MemberReads || s.MemberChoice.Backend != "") {
		return false
	}
	if !s.MemberChoice.memberValid() || s.MemberDevice == "" && s.MemberChoice != (remoteChoice{}) {
		return false
	}
	if g := s.Group; g != nil {
		if s.MemberSends || s.MemberReads || s.MemberDevice != "" || s.Collaboration || s.IsDirect || s.AgentRoleID != "" || s.TeamID != "" || s.CreateID == defaultAssistantCreateID || len(g.Members) == 0 || len(g.Members) > maxMembers {
			return false
		}
		if g.Sources != nil && (len(g.Sources) != len(g.Members) || !validAssistantSources(g.Sources)) {
			return false
		}
		if _, err := g.Scheduling.effective(); err != nil {
			return false
		}
		seen := map[string]bool{}
		for _, target := range g.Members {
			if !target.Choice.memberValid() || target.Device == "" && target.Choice != (remoteChoice{}) || !teamIdentifier(target.AgentID) || seen[target.AgentID] || target.Device != "" && !validWorkerID(target.Device) {
				return false
			}
			seen[target.AgentID] = true
		}
		return true
	}
	if s.MemberSends && !s.MemberReads || s.MemberReads && s.MemberDevice == "" {
		return false
	}
	if s.MemberDevice != "" {
		return !s.Collaboration && s.IsDirect && s.AgentRoleID == assistantRoleID && s.TeamID == "" && s.CreateID != defaultAssistantCreateID && validWorkerID(s.MemberDevice)
	}
	if s.Collaboration {
		return !s.IsDirect && s.AgentRoleID == "" && (s.TeamID == "" || teamIdentifier(s.TeamID))
	}
	if s.IsDirect {
		return s.TeamID == "" && teamIdentifier(s.AgentRoleID)
	}
	return s.AgentRoleID == "" && teamIdentifier(s.TeamID)
}

// Use the frozen selection, never a missing launcher, to determine whether
// the Room needs a local runtime. Validation also matches every saved Runner.
func (s roomSelection) remoteOnly() bool {
	if s.Group == nil {
		return s.MemberDevice != ""
	}
	return len(s.Group.Members) > 0 && !slices.ContainsFunc(s.Group.Members, func(m roomMemberTarget) bool { return m.Device == "" })
}

// Creation and recovery derive the same profile key from the frozen source.
// A device is shared capacity. Only the member identifies its Room profile.
func (s roomSelection) runner(c managedRoomConfig, i int, agentID, host string) RunnerConfig {
	if s.Group != nil {
		return groupRunner(agentID, s.Group.Members[i].Device, host).withChoice(s.deviceChoice(i))
	}
	if s.MemberDevice != "" {
		r := memberRunner(s.MemberDevice, host).withChoice(s.MemberChoice)
		r.MemberMaterials = s.MemberMaterials
		r.UnifiedDM = s.UnifiedDM
		r.MemberReads = s.MemberReads
		r.MemberSends = s.MemberSends
		return r
	}
	return managedRunner(c, agentID)
}

func groupRunner(agentID, device, host string) RunnerConfig {
	if device == "" {
		return RunnerConfig{Kind: "dsh", Profile: "room/" + agentID}
	}
	return RunnerConfig{Kind: "codex", Profile: "remote/room/" + agentID, Device: device, Host: host}
}

func managedRunner(c managedRoomConfig, agent string) RunnerConfig {
	if codexPreset(c.Collaboration) && agent != c.Collaboration.Definition.Lead.AgentID {
		return RunnerConfig{Kind: "codex", Profile: "collaboration/" + agent}
	}
	if c.IsDirect {
		return RunnerConfig{Kind: "dsh", Profile: "agent/" + c.AgentRoleID}
	}
	if c.TeamID == "" {
		return RunnerConfig{Kind: "dsh", Profile: "collaboration/" + agent}
	}
	return RunnerConfig{Kind: "dsh", Profile: "team/" + c.TeamID + "/" + agent}
}
func openTeamRoomManagerWithCatalog(dir, teamsDir string, maxTurns uint64, defaults *teamRuntime, upgrade *inputUpgradeOptions, catalog *platforms.Catalog) (*roomManager, error) {
	var teams map[string]teamDefinition
	if teamsDir != "" {
		abs, err := filepath.Abs(teamsDir)
		if err != nil {
			return nil, err
		}
		teamsDir = abs
		teams, err = loadTeams(abs, defaults, catalog)
		if err != nil {
			return nil, err
		}
	}
	m, err := openRoomManagerWithCatalog(dir, maxTurns, upgrade, catalog)
	if err != nil {
		return nil, err
	}
	m.teams, m.teamsDir = teams, teamsDir
	if defaults != nil {
		runtime := *defaults
		runtime.DSH.BinaryArgs = slices.Clone(defaults.DSH.BinaryArgs)
		runtime.Model = defaults.Model.Clone()
		m.defaultRuntime = &runtime
	}
	m.publishRoomsCatalogLocked()
	return m, nil
}
func (m *roomManager) teamSummaries() []teamSummary {
	result := []teamSummary{}
	for _, t := range m.teams {
		summary := teamSummary{ID: t.ID, Name: t.Name, Description: t.Description, OpeningMessage: t.OpeningMessage}
		for _, member := range t.Members {
			summary.Members = append(summary.Members, teamMemberSummary{ID: member.ID, Name: member.Name})
		}
		result = append(result, summary)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func resolveTeamResource(dir, value string) string {
	if strings.HasPrefix(value, "./") {
		return filepath.Join(dir, "resources", filepath.FromSlash(strings.TrimPrefix(value, "./")))
	}
	return value
}

func teamIdentifier(value string) bool {
	return len(value) > 0 && len(value) <= 64 && strings.Trim(value, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") == ""
}

func readTeamFile(source fs.FS, name string, out any) error {
	f, err := source.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 1<<20 {
		return ErrCapacity
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return ErrInvalid
	}
	return nil
}

func launcherCheckModel() dsh.ModelConfig {
	return (ModelParameters{Protocol: "openai-completions", BaseURL: "https://example.invalid/v1", ModelID: "launcher-check"}).materialize()
}
