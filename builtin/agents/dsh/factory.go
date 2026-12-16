// Package dsh supplies TeamX's current DSH backend. NewFactory is pure; only
// Open and InspectRuntime can start a process. It does not manage a Gordis host.
package dsh

import (
	"context"
	"github.com/go-aie/teamx/agent"
	component "github.com/go-aie/teamx/internal/agent/dsh"
)

type factory struct{}

func NewFactory() agent.Factory { return factory{} }

func (f factory) OpenSession(ctx context.Context, host agent.Host, resume bool) (*agent.Session, error) {
	return agent.OpenSession(ctx, f, host, resume)
}

func (factory) Open(ctx context.Context, launch agent.Launch, resume bool) (agent.Component, error) {
	open := component.Open
	if resume {
		open = component.Resume
	}
	session, err := open(ctx, options(launch))
	if session == nil {
		return nil, err
	}
	return session, err
}

func (factory) CheckResume(path string) error { return component.CheckResume(path) }
func (factory) CheckReset(path string) error  { return component.CheckReset(path) }
func (factory) CheckResumeConfig(launch agent.Launch) error {
	return component.CheckResumeConfig(options(launch))
}
func (factory) InspectRuntime(ctx context.Context, launch agent.Launch) (agent.RuntimeIdentity, error) {
	id, err := component.InspectRuntime(ctx, options(launch))
	return agent.RuntimeIdentity(id), err
}

func (factory) Reference(host agent.Checkpoints, id agent.MemberIdentity, statePath string) (agent.Reference, bool, error) {
	return agent.SessionReference(host, id, statePath)
}

func options(l agent.Launch) component.Options {
	var credential *component.Credential
	if l.Credential != nil {
		credential = &component.Credential{Ref: l.Credential.Ref, Value: l.Credential.Value}
	}
	return component.Options{Execution: l.Execution, ExecutionBinding: l.ExecutionBinding, BinaryPath: l.BinaryPath, BinaryArgs: l.BinaryArgs, Artifact: l.Artifact,
		Workspace: l.Workspace, StateDir: l.StateDir, Instructions: l.Instructions, ResumeFrozenInstructions: l.ResumeFrozenInstructions,
		Model: component.ModelConfig(l.Model), Credential: credential, Environment: l.Environment, ToolEnv: l.ToolEnv,
		ExecutionToken: l.ExecutionToken, MCPServers: l.MCPServers, InputBridge: l.InputBridge, DisableSubagents: l.DisableSubagents, CapabilityDigest: l.CapabilityDigest,
		ObserveActivity: l.ObserveActivity, Limits: component.Limits{TextBytes: l.TextBytes, TurnTimeout: l.TurnTimeout}}
}
