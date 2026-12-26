package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/go-aie/teamx/agent"
	dshfactory "github.com/go-aie/teamx/builtin/agents/dsh"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Old generations use DSH. Offline maintenance must inspect each generation
// independently, including retired members without a live Runner.
func savedFactory(dir string) agent.Factory {
	if _, err := os.Lstat(filepath.Join(dir, "remote.json")); !errors.Is(err, os.ErrNotExist) {
		return remoteFactory{}
	}
	if _, err := os.Lstat(filepath.Join(dir, "codex.json")); !errors.Is(err, os.ErrNotExist) {
		return localCodexFactory()
	}
	return defaultBackendFactory
}

var defaultBackendFactory = dshfactory.NewFactory()
var errBackendPaused = dshfactory.ErrMemberPaused
var errBackendDisabled = dshfactory.ErrBackendDisabled
var errNoSession = dshfactory.ErrNoSession

// Legacy status snapshots have no live factory. Only fixed notice codes
// may select user-facing text. They have no recovery authority.
func backendModelNotice(text string) *ExecutionNotice {
	code := dshfactory.ModelNoticeCode(text)
	switch code {
	case "model_quota_exhausted":
		return &ExecutionNotice{Code: code, Message: "模型账号额度不足，请检查账号账单或更换模型连接。"}
	case "model_authentication":
		return &ExecutionNotice{Code: code, Message: "模型连接验证失败，请在设置中检查模型凭据。"}
	case "model_rate_limited":
		return &ExecutionNotice{Code: code, Message: "模型服务请求受限，请稍后重试。"}
	case "model_not_found":
		return &ExecutionNotice{Code: code, Message: "当前模型不可用，请在设置中检查或更换模型。"}
	}
	return nil
}

// The host owns the private snapshot. Only the selected checker can interpret
// it as corroboration, and it gets no access to live activity or the Store.
func savedToolDiagnostic(dir string) (agent.ToolDiagnostic, bool) {
	var d backendDiagnostic
	if readSnapshot(filepath.Join(dir, "dsh-turn.json"), &d, maxPrivateFileBytes) != nil {
		return agent.ToolDiagnostic{}, false
	}
	return agent.ToolDiagnostic{Turn: d.TurnNumber, Error: d.Error, Tools: d.Result.Tools}, true
}

// A value view of the assembled profile. Read it after bindAssignment for
// the generation's tools. Neither the binding nor a device report grants access.
type memberRuntimeBinding struct {
	backend, model        string
	device, host, runtime string
	input, tools          string
}

const (
	inputCLI           = "cli"
	inputMCP           = "mcp"
	inputRoomPage      = "room-page"
	toolsBusiness      = "business-cli"
	toolsCollaboration = "collaboration"
)

func (b dshBackend) runtimeBinding() memberRuntimeBinding {
	r := memberRuntimeBinding{
		backend: b.runner.Kind, model: b.profile.Model.ModelID,
		device: b.runner.Device, host: b.runner.Host, input: inputCLI,
	}
	// Remote workers get their target from the prepared Assignment. The
	// Runner carries a device only for ordinary remote members.
	if f := b.profile.remote; f != nil {
		r.device, r.host, r.runtime = f.device, f.host, f.choice.Runtime
	}
	if b.runner.usesRoomPage() {
		r.input = inputRoomPage
	} else if b.inboxMCP != nil {
		r.input = inputMCP
	}
	switch {
	case b.managedAssignment != "":
		r.tools = toolsCollaboration
	case r.input != inputRoomPage:
		r.tools = toolsBusiness
	case b.memberRemote():
		r.tools = b.profile.remote.memberToolSet()
	}
	return r
}

// Both execution and closed-session adapters start from this same selection.
func newSessionBackend(store *Store) dshBackend {
	return dshBackend{store: store, factory: defaultBackendFactory}
}

func (b dshBackend) componentFactory() agent.Factory {
	if b.factory != nil {
		return b.factory
	}
	return defaultBackendFactory
}

func (b dshBackend) selectedFactory() agent.Factory {
	factory := b.componentFactory()
	if b.open != nil {
		return fixtureComponentFactory{Factory: factory, open: b.open}
	}
	return factory
}

// Existing adapter fixtures replace only component acquisition. State and
// lifecycle operations still pass through the same selected factory contract.
type fixtureComponentFactory struct {
	agent.Factory
	open func(context.Context, dsh.Options) (dshComponent, error)
}

func (f fixtureComponentFactory) Open(ctx context.Context, launch agent.Launch, _ bool) (agent.Component, error) {
	return f.open(ctx, componentOptions(launch))
}

type sessionHost struct {
	*dshSession
	prepared bool
}

func (h *sessionHost) PrepareTurn(ctx context.Context, input agent.Input, capabilities agent.TurnCapabilities) (*agent.PreparedTurn, error) {
	return h.prepareTurn(ctx, input, capabilities)
}
func (h *sessionHost) Release() {
	if h.revoke != nil {
		h.revoke()
	}
}

// A checkpoint operation runs under its caller's original Store/directory
// lock. It supplies no general file or Store access to the selected backend.
type sessionCheckpoints struct{ path string }

func (c sessionCheckpoints) LoadReference() (agent.Reference, error) {
	var ref agent.Reference
	err := readSnapshot(c.path, &ref, maxPrivateFileBytes)
	return ref, err
}
func (c sessionCheckpoints) StateExists(directory string) (bool, error) {
	_, err := os.Lstat(filepath.Join(filepath.Dir(c.path), directory))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func launchOptions(o dsh.Options) agent.Launch {
	var credential *agent.Credential
	if o.Credential != nil {
		credential = &agent.Credential{Ref: o.Credential.Ref, Value: o.Credential.Value}
	}
	return agent.Launch{Execution: o.Execution, ExecutionBinding: o.ExecutionBinding, BinaryPath: o.BinaryPath, BinaryArgs: o.BinaryArgs, Artifact: o.Artifact,
		Workspace: o.Workspace, StateDir: o.StateDir, Instructions: o.Instructions, ResumeFrozenInstructions: o.ResumeFrozenInstructions,
		Model: agent.ModelConfig(o.Model), Credential: credential, Environment: o.Environment, ToolEnv: o.ToolEnv,
		ExecutionToken: o.ExecutionToken, MCPServers: o.MCPServers, InputBridge: o.InputBridge, DisableSubagents: o.DisableSubagents, CapabilityDigest: o.CapabilityDigest,
		ObserveActivity: o.ObserveActivity, TextBytes: o.Limits.TextBytes, TurnTimeout: o.Limits.TurnTimeout}
}

func componentOptions(l agent.Launch) dsh.Options {
	var credential *dsh.Credential
	if l.Credential != nil {
		credential = &dsh.Credential{Ref: l.Credential.Ref, Value: l.Credential.Value}
	}
	return dsh.Options{Execution: l.Execution, ExecutionBinding: l.ExecutionBinding, BinaryPath: l.BinaryPath, BinaryArgs: l.BinaryArgs, Artifact: l.Artifact,
		Workspace: l.Workspace, StateDir: l.StateDir, Instructions: l.Instructions, ResumeFrozenInstructions: l.ResumeFrozenInstructions,
		Model: dsh.ModelConfig(l.Model), Credential: credential, Environment: l.Environment, ToolEnv: l.ToolEnv,
		ExecutionToken: l.ExecutionToken, MCPServers: l.MCPServers, InputBridge: l.InputBridge, DisableSubagents: l.DisableSubagents, CapabilityDigest: l.CapabilityDigest,
		ObserveActivity: l.ObserveActivity, Limits: dsh.Limits{TextBytes: l.TextBytes, TurnTimeout: l.TurnTimeout}}
}

func (f fixtureComponentFactory) OpenSession(ctx context.Context, host agent.Host, resume bool) (*agent.Session, error) {
	return agent.OpenSession(ctx, f, host, resume)
}

func turnCapabilities(component agent.Component) agent.TurnCapabilities {
	c := agent.TurnCapabilities{Images: component.SupportsImages()}
	if private, ok := component.(interface{ AddRedactionSecret(string) }); ok {
		c.AddRedactionSecret = private.AddRedactionSecret
	}
	return c
}

func inspectSelectedRuntime(ctx context.Context, opts dsh.Options) (dsh.RuntimeIdentity, error) {
	id, err := defaultBackendFactory.InspectRuntime(ctx, launchOptions(opts))
	return dsh.RuntimeIdentity(id), err
}
