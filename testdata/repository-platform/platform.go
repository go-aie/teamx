// Package repositoryplatform is a controlled internal second consumer. It adds
// repository evidence to the public account example without inheriting Scion's
// schema-4 member protocol. It is never selected by the product defaults.
package repositoryplatform

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/workspace"
	"github.com/go-aie/teamx/platform/account"
	sample "github.com/go-aie/teamx/testdata/account-platform"
)

type Native interface {
	sample.Native
	Repository(context.Context, platform.AccountIdentity, string) (string, error)
}

type State struct {
	Native   sample.State                  `json:"native"`
	Config   notification.RepositoryConfig `json:"config"`
	Evidence string                        `json:"evidence"`
}

func (s State) Metadata() notification.Metadata { return s.Native.Metadata() }
func (s State) Validate(owner platform.RoomIdentity) error {
	if s.Native.Validate(owner) != nil || !validConfig(s.Config) || s.Config.PlatformID != s.Native.Config.PlatformID || s.Config.Target != s.Native.Config.Target || s.Config.Enabled != s.Native.Config.Enabled || s.Evidence == "" {
		return notification.ErrInvalid
	}
	return nil
}
func (s State) with(v notification.State) State { s.Native = v.(sample.State); return s }
func (s State) CloneState() notification.State {
	s.Config.ObjectTypes = append([]string(nil), s.Config.ObjectTypes...)
	return s.with(s.Native.CloneState())
}
func (s State) PendingItems() []notification.Item               { return s.Native.PendingItems() }
func (s State) Notification(k string) (notification.Item, bool) { return s.Native.Notification(k) }
func (s State) Acknowledge(k string) notification.State         { return s.with(s.Native.Acknowledge(k)) }
func (s State) WithDeliveryError(c string) notification.State {
	return s.with(s.Native.WithDeliveryError(c))
}
func (s State) InvalidateCredential() (notification.State, error) {
	v, e := s.Native.InvalidateCredential()
	return s.with(v), e
}
func (s State) ScopeFailed(e error) notification.State { return s.with(s.Native.ScopeFailed(e)) }
func (s State) QueryPaused() bool                      { return s.Native.QueryPaused() }

type source struct{ notification.Source }

func (s source) Decode(b []byte, owner platform.RoomIdentity) (notification.State, error) {
	var v State
	if !platforms.DecodeSelectionValue(b, &v) || v.Native.Provider != s.ID().Provider {
		return nil, notification.ErrInvalid
	}
	return v, v.Validate(owner)
}
func (s source) NewRunner(h notification.StepHost) notification.Runner {
	return s.Source.NewRunner(stepHost{StepHost: h})
}

type stepHost struct{ notification.StepHost }

func (h stepHost) Read(ctx context.Context) (notification.State, notification.Scope, error) {
	v, scope, e := h.StepHost.Read(ctx)
	if e != nil {
		return nil, scope, e
	}
	return v.(State).Native, scope, nil
}
func (h stepHost) Commit(v notification.State) error {
	current, _, e := h.StepHost.Read(context.Background())
	if e != nil {
		return e
	}
	return h.StepHost.Commit(current.(State).with(v))
}
func validConfig(c notification.RepositoryConfig) bool {
	return c.PlatformID != "" && c.Target.Valid() && c.Target.Mode == "inbox" && c.Repository != "" && !strings.Contains(c.Repository, "..") && len(c.ObjectTypes) == 1 && c.ObjectTypes[0] == "issue" && c.IntervalSeconds >= 1 && c.IntervalSeconds <= 3600 && c.BackfillSeconds == 0 && c.BackfillStart.IsZero()
}
func Config(id string, target notification.Target, repo string) notification.RepositoryConfig {
	return notification.RepositoryConfig{PlatformID: id, Target: target, Repository: repo, ObjectTypes: []string{"issue"}, IntervalSeconds: 3}
}
func binding(a registry.Account) notification.AccountBinding {
	return notification.AccountBinding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}
}
func observed(s State) platforms.RepositoryWorkspaceObservation {
	return platforms.RepositoryWorkspaceObservation{Binding: notification.AccountBinding{PlatformID: s.Native.Account.PlatformID, Generation: s.Native.Account.Generation, Account: s.Native.Account.Identity, CredentialVersion: s.Native.Account.CredentialVersion, Fingerprint: s.Native.Account.CredentialFingerprint}, Config: s.Config, Repository: s.Evidence}
}
func Definition(provider string, n Native) platforms.Definition {
	selected, e := extension.Compose(extension.Extension{Name: provider, Accounts: []account.Declaration{sample.Declaration(provider, n)}})
	if e != nil {
		panic(e)
	}
	c, e := extensions.Catalog(selected)
	if e != nil {
		panic(e)
	}
	d := c.Definitions()[0]
	d.Connection.ProfileSettings = nil // The controlled static settings contribution owns its fixed profile editor.
	original := *d.Sources[0].Application
	nativeSource := d.Sources[0].New
	originalBind := d.Sources[0].BindExecution
	d.Sources[0].New = func() notification.Source { return source{nativeSource()} }
	d.Sources[0].BindExecution = func(s notification.Source, h notification.RuntimeHost, x platforms.NotificationExecution) (notification.Runtime, error) {
		r, e := originalBind(s.(source).Source, h, x)
		if e != nil {
			return r, e
		}
		admit := r.Admit
		r.Source = s
		r.Admit = func(ctx context.Context, v notification.State) (notification.Scope, error) {
			return admit(ctx, v.(State).Native)
		}
		return r, nil
	}
	app := *d.Sources[0].Application
	app.Settings = &platforms.NotificationSettings{
		Decode: func(raw json.RawMessage) (any, error) {
			var cfg notification.RepositoryConfig
			if !platforms.DecodeSelectionValue(raw, &cfg) || !validConfig(cfg) {
				return nil, notification.ErrRequest
			}
			return cfg, nil
		},
		ConfigHeader: func(v any) (platforms.NotificationConfigHeader, error) {
			cfg, ok := v.(notification.RepositoryConfig)
			if !ok || !validConfig(cfg) {
				return platforms.NotificationConfigHeader{}, notification.ErrRequest
			}
			return platforms.NotificationConfigHeader{PlatformID: cfg.PlatformID, Target: cfg.Target, Enabled: cfg.Enabled}, nil
		},
		Defaults: func(id string, t notification.Target) any { return Config(id, t, "") },
	}
	app.Settings.Repository = &platforms.NotificationRepositorySettings{
		Name: func(v any) string { return v.(notification.RepositoryConfig).Repository },
		Prepare: func(current notification.State, a registry.Account, v any) (any, any, error) {
			var evidence any
			if current != nil {
				s := current.(State)
				if s.Config.Repository != v.(notification.RepositoryConfig).Repository {
					return nil, nil, notification.ErrConflict
				}
				evidence = s.Evidence
			}
			return v, evidence, nil
		},
		Workspace: &platforms.NotificationRepositoryWorkspace{
			Directory: provider + "-workspace-intents", RetryPath: "/v1/platform/" + provider + "/workspace/retry", SelectionKind: "repositories",
			ValidBinding: func(b notification.AccountBinding) bool {
				return b.Account.Provider == provider && b.Account.Valid() && b.PlatformID != "" && b.Generation != "" && b.CredentialVersion > 0
			},
			NormalizeRepository: func(origin, repo string) (string, error) {
				if origin == "" || repo == "" || strings.Contains(repo, "..") || strings.HasPrefix(repo, "/") {
					return "", notification.ErrRequest
				}
				return repo, nil
			},
			Observe: func(v notification.State) (platforms.RepositoryWorkspaceObservation, bool) {
				s, ok := v.(State)
				return observed(s), ok
			},
			SelectionConfig: func(in platforms.SelectionInput, d platforms.SelectionDraft, t notification.Target) (notification.RepositoryConfig, error) {
				var r evidence
				if in.Provider != provider || in.Kind != "repositories" || d.Repository == nil || !platforms.DecodeSelectionValue(*d.Repository, &r) || r.Name == "" || r.Stamp == "" {
					return notification.RepositoryConfig{}, notification.ErrRequest
				}
				cfg := Config(in.PlatformID, t, r.Name)
				cfg.Enabled = true
				return cfg, nil
			},
			SelectionEvidence: func(d platforms.SelectionDraft) any {
				var r evidence
				if d.Repository != nil {
					platforms.DecodeSelectionValue(*d.Repository, &r)
				}
				return r.Stamp
			},
			Target: func(a registry.Account, repo string) (workspace.Source, platform.ProjectBinding) {
				return workspace.Source{URL: a.URL + "/" + repo}, platform.ProjectBinding{Provider: provider, URL: a.URL, Project: repo, PlatformID: a.PlatformID}
			},
		},
	}
	app.ReadRepository = func(ctx context.Context, _ platforms.NotificationExecution, a platforms.NotificationAccess, repo string) (any, error) {
		return n.Repository(ctx, a.Account.Identity, repo)
	}
	app.Configure = func(owner platform.RoomIdentity, current notification.State, a registry.Account, v, ev any, now time.Time, schema int) (notification.State, error) {
		cfg := v.(notification.RepositoryConfig)
		var old notification.State
		if current != nil {
			old = current.(State).Native
		}
		base := sample.DefaultConfig(cfg.PlatformID, cfg.Target)
		base.Enabled = cfg.Enabled
		base.IntervalSeconds = cfg.IntervalSeconds
		next, e := original.Configure(owner, old, a, base, nil, now, schema)
		if e != nil {
			return nil, e
		}
		stamp, ok := ev.(string)
		if !ok {
			return nil, notification.ErrInvalid
		}
		s := State{Native: next.(sample.State), Config: cfg, Evidence: stamp}
		return s, s.Validate(owner)
	}
	app.Inspect = func(v notification.State) (any, bool) { s, ok := v.(State); return s, ok }
	app.NeedsRecovery = func(v notification.State, verified bool) bool {
		return original.NeedsRecovery(v.(State).Native, verified)
	}
	app.Recover = func(v notification.State, a registry.Account, now time.Time, b bool, i int) (notification.State, error) {
		s := v.(State)
		next, e := original.Recover(s.Native, a, now, b, i)
		if e != nil {
			return nil, e
		}
		return s.with(next), nil
	}
	app.Retire = func(v notification.State) (notification.State, error) {
		s := v.(State)
		next, e := original.Retire(s.Native)
		if e != nil {
			return nil, e
		}
		return s.with(next), nil
	}
	app.Summary = func(v notification.State, now time.Time) platforms.NotificationSummary {
		return original.Summary(v.(State).Native, now)
	}
	app.View = func(owner platform.RoomIdentity, v notification.State, now time.Time, p notification.ExpiryPolicy, i int) platforms.NotificationView {
		var base notification.State
		if v != nil {
			base = v.(State).Native
		}
		out := original.View(owner, base, now, p, i)
		if v != nil {
			out.Config = v.(State).Config
		}
		return out
	}
	app.MemberConfig = func(q platforms.NotificationMemberRequest) (platforms.NotificationMemberResult, error) {
		cfg := Config(q.PlatformID, q.Target, "")
		if q.Config != nil {
			cfg = q.Config.(notification.RepositoryConfig)
		}
		if q.Patch != nil {
			cfg = q.Patch.(notification.RepositoryConfig)
		}
		if q.NotificationEnabled != nil {
			cfg.Enabled = *q.NotificationEnabled
		}
		if cfg.PlatformID != q.PlatformID || cfg.Target != q.Target || !validConfig(cfg) {
			return platforms.NotificationMemberResult{}, notification.ErrRequest
		}
		return platforms.NotificationMemberResult{Config: cfg}, nil
	}
	d.Sources[0].Application = &app
	d.Workspace = &platforms.WorkspaceApplication{Kind: provider, TrackCall: true,
		Normalize: func(s workspace.Source, b *platform.ProjectBinding, _ bool) (workspace.Source, *platform.ProjectBinding, error) {
			if b == nil || b.Provider != provider || b.PlatformID == "" || s.URL != b.URL+"/"+b.Project {
				return s, b, notification.ErrRequest
			}
			return s, b, nil
		},
		Repository: func(_ platform.Execute, s workspace.Source, _ *platform.ProjectBinding) workspace.Repository {
			return repository{s}
		},
		Verify: func(ctx context.Context, h platforms.WorkspaceHost, q platforms.WorkspaceRequest) (platforms.WorkspaceVerification, error) {
			_, e := n.Repository(ctx, h.Account.Identity, q.Binding.Project)
			return platforms.WorkspaceVerification{Branch: "main"}, e
		},
		Prepare: func(ctx context.Context, h platforms.WorkspaceHost, q platforms.WorkspaceRequest) (workspace.Access, error) {
			_, e := n.Repository(ctx, h.Account.Identity, q.Binding.Project)
			return workspace.Access{Env: map[string]string{}}, e
		},
		Execute: func(context.Context, platforms.WorkspaceHost, string, map[string]string, string, ...string) ([]byte, error) {
			return nil, notification.ErrRequest
		},
	}
	d.Selection = &platforms.Selection{Timeout: time.Second, MemberContext: true, Target: true,
		ValidInput: func(in platforms.SelectionInput) bool {
			return in.Provider == provider && in.Kind == "repositories" && in.PlatformID != "" && in.PlatformVersion > 0
		},
		ValidDraft: func(in platforms.SelectionInput, d platforms.SelectionDraft) bool {
			if d.Repository == nil {
				return d.Workspace == nil
			}
			var r evidence
			return platforms.DecodeSelectionValue(*d.Repository, &r) && r.Name != "" && r.Stamp != ""
		},
		ValidResult: func(v platforms.SelectionEvidence) bool {
			return v.Status != "completed" || v.Account.Provider == provider && v.Draft.Repository != nil
		},
		Summary: func(v platforms.SelectionEvidence) string {
			return platforms.SelectionOutcome(v, "受控仓库", provider)
		},
		Bind: func(platforms.ConnectionRuntime) platforms.SelectionQueryFunc {
			return func(ctx context.Context, a platforms.SelectionAccess, q platforms.SelectionQuery) (platforms.SelectionQueryResult, error) {
				name := a.Account.Identity.ID.Value + "/repo"
				stamp, e := n.Repository(ctx, a.Account.Identity, name)
				if e != nil {
					return platforms.SelectionQueryResult{}, e
				}
				r := evidence{Name: name, Stamp: stamp}
				if q.Submit {
					var selected evidence
					if q.Draft.Repository == nil || !platforms.DecodeSelectionValue(*q.Draft.Repository, &selected) || selected != r {
						return platforms.SelectionQueryResult{}, notification.ErrConflict
					}
				}
				return platforms.SelectionQueryResult{Candidates: []evidence{r}}, nil
			}
		},
	}
	return d
}

type evidence struct {
	Name  string `json:"name"`
	Stamp string `json:"stamp"`
}
type repository struct{ source workspace.Source }

func (r repository) Check(ctx context.Context, target string, initial bool) (bool, error) {
	b, e := os.ReadFile(filepath.Join(target, "controlled-repository.json"))
	if os.IsNotExist(e) && initial {
		return false, nil
	}
	var s workspace.Source
	if e != nil || !platforms.DecodeSelectionValue(b, &s) || s != r.source {
		return false, notification.ErrInvalid
	}
	return true, ctx.Err()
}
func (r repository) Clone(ctx context.Context, parent, target string, _ map[string]string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if e := os.MkdirAll(target, 0700); e != nil {
		return e
	}
	b, _ := json.Marshal(r.source)
	return os.WriteFile(filepath.Join(target, "controlled-repository.json"), b, 0600)
}
func (r repository) Configure(ctx context.Context, target string, _ bool, _ workspace.Access) error {
	_, e := r.Check(ctx, target, false)
	return e
}
