package room

import (
	"context"
	"encoding/json"
	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/scion/settings"
	native "github.com/go-aie/teamx/internal/platform/scionauth"
	"github.com/go-aie/teamx/internal/platform/tool"
	"io"
	"net/http"
)

type scionAuthRequest = builtin.AuthenticationRequest
type scionAuthView = builtin.AuthenticationView
type scionPAT = builtin.AuthenticationPAT
type scionAuthPlatform = platforms.AuthenticationImpact
type scionAccountRuntime interface {
	Discover(context.Context, platforms.ConnectionEnvironment, string, tool.Definition) (native.Discovery, error)
}

func (m *roomManager) scionEnabled() bool { return m.platformEnabled("scion") }
func (m *roomManager) scionProgram(p *platform.CLIProfile) (tool.Definition, error) {
	return m.selectedPlatformProgram("scion", p)
}
func (m *roomManager) configureScionNotification(ctx context.Context, key notification.Key, version uint64, cfg settings.Config) (settings.Subscription, error) {
	raw, _ := json.Marshal(cfg)
	next, err := m.configureSelectedNotification(ctx, key, version, raw)
	if next == nil {
		return settings.Subscription{}, err
	}
	view, ok := notificationInspect[settings.Subscription](m, next)
	if !ok {
		return settings.Subscription{}, ErrInvalid
	}
	return view, err
}
func (m *roomManager) verifyScionNotificationRepository(ctx context.Context, owner RoomIdentity, cfg settings.Config) (settings.RepositoryEvidence, error) {
	raw, _ := json.Marshal(cfg)
	repo, err := m.verifyNotificationRepository(ctx, notification.Key{Owner: owner, Source: settings.WorkitemsSourceID}, raw)
	if err != nil {
		return settings.RepositoryEvidence{}, err
	}
	v, ok := repo.(settings.RepositoryEvidence)
	if !ok {
		return v, ErrInvalid
	}
	return v, nil
}
func (m *roomManager) syncScionSubscription(ctx context.Context, key notification.Key, version uint64, target notification.Target) error {
	return m.syncSelectedNotification(ctx, key, version, target)
}
func (m *roomManager) resumeScionSubscriptionsLocked(id string) error {
	return m.resumeNotificationSubscriptionsLocked(id, "scion", true)
}
func (m *roomManager) scionNotificationViewLocked(owner RoomIdentity, s notification.State) (notificationView, error) {
	return m.notificationViewLocked(owner, settings.WorkitemsSourceID, s)
}
func scionBinding(a platform.AccountSnapshot) settings.Binding { return notificationAccountBinding(a) }
func (m *roomManager) scionWorkspaceExecute(owner RoomIdentity, w workspaceConfig, run platform.Execute) platform.Execute {
	return m.platformWorkspaceExecute(owner, w, run)
}
func runScionPreparation(ctx context.Context, dir string, env map[string]string, executable string, args ...string) ([]byte, error) {
	return runIsolatedPreparation(ctx, dir, env, executable, args...)
}

func (m *roomManager) currentScionObservationLocked(req platformMemberRequest) (*settings.Subscription, error) {
	state, err := m.notifications.CurrentLocked(req.RoomIdentity, settings.WorkitemsSourceID, req.Input.PlatformID, platformMemberTarget(req.member()))
	if err != nil || state == nil {
		return nil, err
	}
	s, ok := notificationInspect[settings.Subscription](m, state)
	if !ok {
		return nil, ErrInvalid
	}
	return &s, nil
}
func scionNotificationAccess(q settings.QueryScope) platforms.NotificationAccess {
	return platforms.NotificationAccess{Key: notification.Key{Owner: q.Owner, Source: settings.WorkitemsSourceID, SubscriptionID: q.SubscriptionID}, Target: q.Target, Account: notification.Account{PlatformID: q.Binding.PlatformID, Generation: q.Binding.Generation, Identity: q.Binding.Account, CLIProfile: &q.Profile, PlatformVersion: q.PlatformVersion, CredentialVersion: q.Binding.CredentialVersion, CredentialFingerprint: q.Binding.Fingerprint}}
}
func (m *roomManager) scionAccounts() (scionAccountRuntime, error) {
	a, ok := m.connectionProviders["scion"].Runtime.Native.(scionAccountRuntime)
	if !ok {
		return nil, ErrRequest
	}
	return a, nil
}

type scionRepositoriesRequest struct {
	ServiceEpoch string `json:"service_epoch"`
	RoomIdentity
	Caller          Caller              `json:"caller"`
	PlatformID      string              `json:"platform_id"`
	PlatformVersion uint64              `json:"platform_version"`
	Target          notification.Target `json:"target"`
	Query           string              `json:"query,omitempty"`
	PageToken       string              `json:"page_token,omitempty"`
}

func activeAuthenticationRuns(m *roomManager) int {
	n := 0
	for _, run := range m.authenticationRuns {
		select {
		case <-run.done:
		default:
			n++
		}
	}
	return n
}

func selectionRepository(d platformSelectionDraft) settings.RepositoryEvidence {
	var r settings.RepositoryEvidence
	if d.Repository != nil {
		platforms.DecodeSelectionValue(*d.Repository, &r)
	}
	return r
}

func runPlatformMemberCLI(ctx context.Context, args []string, out, errout io.Writer, env func(string) string, h *http.Client) error {
	return runPlatformMemberCLIWithCatalog(ctx, args, out, errout, env, h, defaultPlatformCatalog())
}
func runPlatformSelectionCLI(ctx context.Context, args []string, out, errout io.Writer, env func(string) string, h *http.Client) error {
	return runPlatformSelectionCLIWithCatalog(ctx, args, out, errout, env, h, defaultPlatformCatalog())
}
