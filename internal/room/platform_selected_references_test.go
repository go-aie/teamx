package room

import (
	"context"
	"errors"
	"reflect"
	"testing"

	gitlabapp "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	larkapp "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	scionapp "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func replaceReferenceApplication(t *testing.T, m *roomManager, provider string, change func(*platforms.Definition)) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	var factories []platforms.Factory
	for _, d := range m.platformCatalog.Definitions() {
		if d.Type.Provider == provider {
			change(&d)
		}
		factories = append(factories, func() platforms.Definition { return d })
	}
	catalog, err := platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	m.platformCatalog = catalog
}

func TestSelectedReferenceApplicationsOwnNativeBindingAndSettleFailedPreparation(t *testing.T) {
	for _, provider := range []string{"lark", "gitlab"} {
		t.Run(provider, func(t *testing.T) {
			var m *roomManager
			var id MemberIdentity
			var platformID string
			if provider == "lark" {
				h := newLarkHarness(t)
				m = h.m
				id = MemberIdentity{RoomIdentity: h.room.RoomIdentity, AgentID: h.members[0].AgentID, MembershipID: h.members[0].MembershipID}
				platformID = h.c.ID
				bindCLITool(t, m, id.RoomIdentity, h.members[0], h.c, "lark", 0)
			} else {
				var room roomSummary
				var svc *service
				var c managedPlatform
				var members []MemberState
				m, room, svc, c, members = cliToolFixture(t, "exit 99\n")
				_ = svc
				platformID = c.ID
				id = MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: members[0].AgentID, MembershipID: members[0].MembershipID}
				bindCLITool(t, m, id.RoomIdentity, members[0], c, "gitlab", 0)
			}
			sentinel := errors.New("selected binding unavailable")
			calls := 0
			replaceReferenceApplication(t, m, provider, func(d *platforms.Definition) {
				d.ReferenceApplication.Bind = func(h platforms.ReferenceHost) (platformtools.ActionSession, error) {
					calls++
					if h.Account.PlatformID != platformID || h.Access.PlatformID != platformID || h.Access.RoomIdentity != id.RoomIdentity || h.Access.MembershipID != id.MembershipID || h.Runtime.Native != m.connectionProviders[provider].Runtime.Native {
						t.Error("selected runtime or exact account lost")
					}
					if err := h.Check(h.Context); err != nil {
						t.Error(err)
					}
					return platformtools.ActionSession{}, sentinel
				}
			})
			_, err := m.referenceExecutors[provider](t.Context(), id, platform.AccessContext{})
			if !errors.Is(err, sentinel) || calls != 1 {
				t.Fatal("native binding bypassed", calls, err)
			}
			m.mu.Lock()
			active := m.platformCalls.Len()
			m.mu.Unlock()
			if active != 0 {
				t.Fatal("failed preparation leaked Call", active)
			}
			replaceReferenceApplication(t, m, provider, func(d *platforms.Definition) { d.ReferenceApplication = nil })
			if _, err = m.referenceExecutors[provider](t.Context(), id, platform.AccessContext{}); !errors.Is(err, platform.ErrReference) || calls != 1 {
				t.Fatal("missing binding fell back", calls, err)
			}
		})
	}
}

func TestSelectedReferenceRegistrationsAndScionUnsupported(t *testing.T) {
	for _, factory := range []platforms.Factory{nil, larkapp.Definition, gitlabapp.Definition, scionapp.Definition} {
		var factories []platforms.Factory
		if factory != nil {
			factories = append(factories, factory)
		}
		catalog, err := platforms.NewCatalog(factories...)
		if err != nil {
			t.Fatal(err)
		}
		m := &roomManager{platformCatalog: catalog}
		m.initPlatformReferences()
		for _, provider := range []string{"lark", "gitlab", "scion"} {
			_, selected := catalog.ReferenceApplication(provider)
			if (m.referenceExecutors[provider] != nil) != selected || (m.actionResolvers[provider] != nil) != selected || (m.referenceResolvers[provider] != nil) != selected {
				t.Fatal("unselected reference handler registered", provider)
			}
		}
		_, err = m.prepareReferenceAction(context.Background(), MemberIdentity{}, platform.AccessContext{}, "scion", false)
		if !errors.Is(err, platform.ErrReference) {
			t.Fatal("Scion action was misrouted", err)
		}
	}
}

func TestSelectedWorkspaceApplicationsRetainAccountCallsAndMissingCapabilityProtection(t *testing.T) {
	for _, provider := range []string{"gitlab", "scion"} {
		t.Run(provider, func(t *testing.T) {
			var m *roomManager
			var room roomSummary
			var c managedPlatform
			var req workspaceApplyRequest
			if provider == "scion" {
				m, room, c, _ = scionWorkspaceManager(t)
				req = scionWorkspaceRequest(m, room, c)
			} else {
				m, room, _, c, _ = cliToolFixture(t, "exit 99\n")
				req = workspaceRequest(t, m, room, workspaceConfig{Repository: &workspaceRepository{URL: c.URL + "/group/project.git"}, Binding: &workspaceBinding{Provider: provider, URL: c.URL, Project: "group/project", PlatformID: c.ID}})
				req.PlatformVersion = c.Version
			}
			before, _ := readManagedRoom(t, m, room)
			sentinel := errors.New("selected workspace failure")
			verifies, executes := 0, 0
			replaceReferenceApplication(t, m, provider, func(d *platforms.Definition) {
				d.Workspace.Verify = func(ctx context.Context, h platforms.WorkspaceHost, q platforms.WorkspaceRequest) (platforms.WorkspaceVerification, error) {
					verifies++
					if !m.mu.TryLock() {
						t.Error("native verification holds manager lock")
					} else {
						m.mu.Unlock()
					}
					if h.Account.PlatformID != c.ID || q.Owner != room.RoomIdentity || q.Binding.PlatformID != c.ID {
						t.Error("workspace account changed")
					}
					return platforms.WorkspaceVerification{}, sentinel
				}
				d.Workspace.Execute = func(ctx context.Context, h platforms.WorkspaceHost, _ string, _ map[string]string, _ string, _ ...string) ([]byte, error) {
					executes++
					if h.Account.PlatformID != c.ID || h.Runtime.Native != m.connectionProviders[provider].Runtime.Native {
						t.Error("workspace runtime changed")
					}
					if err := h.Check(); err != nil {
						t.Error(err)
					}
					return nil, sentinel
				}
			})
			if err := m.prepareWorkspacePlatform(t.Context(), &req); !errors.Is(err, sentinel) || verifies != 1 {
				t.Fatal("workspace native verification bypassed", verifies, err)
			}
			run := m.platformWorkspaceExecute(room.RoomIdentity, req.Target, func(context.Context, string, map[string]string, string, ...string) ([]byte, error) {
				t.Error("fallback executed")
				return nil, nil
			})
			if _, err := run(t.Context(), "", nil, "unused"); !errors.Is(err, sentinel) || executes != 1 {
				t.Fatal("workspace selected execution bypassed", executes, err)
			}
			m.mu.Lock()
			active := m.platformCalls.Len()
			m.mu.Unlock()
			if active != 0 {
				t.Fatal("workspace leaked Call", active)
			}
			replaceReferenceApplication(t, m, provider, func(d *platforms.Definition) {
				d.Workspace = nil
				d.Collaboration = nil // TaskSource requires the Workspace capability.
				d.CodeRepository = nil
				d.CodeReviews = nil
				// The dependent intent entry is absent in the same composition.
				for i := range d.Sources {
					a := d.Sources[i].Application
					if a != nil && a.Settings != nil && a.Settings.Repository != nil {
						a.Settings.Repository.Workspace = nil
					}
				}
			})
			if err := m.prepareWorkspacePlatform(t.Context(), &req); !errors.Is(err, ErrRequest) {
				t.Fatal("missing workspace verification fell back", err)
			}
			if _, err := run(t.Context(), "", nil, "unused"); !errors.Is(err, ErrRequest) || executes != 1 {
				t.Fatal("missing workspace execution fell back", err)
			}
			after, _ := readManagedRoom(t, m, room)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("failed/missing native capability changed effective Workspace")
			}
		})
	}
}

func TestSelectedLarkActionGrantPlanDoesNotFallBack(t *testing.T) {
	h := larkToolConfigurationHarness(t)
	req := larkConfigurationChange(h)
	calls := 0
	replaceReferenceApplication(t, h.m, "lark", func(d *platforms.Definition) {
		d.ReferenceApplication.GrantPlan = func(_ platform.ReferenceCapabilities, b tool.Binding, _ []string, _ *tool.Binding) ([]tool.ActionGrant, []tool.ActionGrant, error) {
			calls++
			if b.PlatformID != h.c.ID {
				t.Error("grant plan switched account")
			}
			return nil, nil, errors.New("selected grant rejection")
		}
	})
	if err := h.m.prepareBindingEvidence(t.Context(), &req); !errors.Is(err, ErrRequest) || calls != 1 {
		t.Fatal("selected grant plan bypassed", calls, err)
	}
	replaceReferenceApplication(t, h.m, "lark", func(d *platforms.Definition) { d.ReferenceApplication.GrantPlan = nil })
	if err := h.m.prepareBindingEvidence(t.Context(), &req); !errors.Is(err, ErrRequest) || calls != 1 {
		t.Fatal("missing native grant plan fell back", calls, err)
	}
	if req.prepared != nil {
		t.Fatal("failed native grant plan produced commit evidence")
	}
}
