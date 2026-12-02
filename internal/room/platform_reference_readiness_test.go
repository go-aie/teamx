package room

import (
	"context"
	"encoding/json"
	"path/filepath"

	gitlabapp "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	larkruntime "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func (m *roomManager) prepareLarkReferenceActionWithReadiness(ctx context.Context, id MemberIdentity, old platform.AccessContext, replyDisabled, sendDisabled string) (referenceActionSession, error) {
	return m.prepareLarkReferenceActions(ctx, id, old, func(r lark.SendReader, p lark.ReplyWriter, s lark.SendWriter) platform.ReferenceCapabilities {
		return lark.ActionCapabilities(r, p, s, replyDisabled, sendDisabled)
	})
}

func (m *roomManager) prepareLarkReferenceActions(ctx context.Context, id MemberIdentity, old platform.AccessContext, caps func(lark.SendReader, lark.ReplyWriter, lark.SendWriter) platform.ReferenceCapabilities) (referenceActionSession, error) {
	return m.prepareReferenceActionWithBinding(ctx, id, old, "lark", false, func(h platforms.ReferenceHost) (referenceActionSession, error) {
		return larkruntime.BindReferenceActions(h, caps, false)
	})
}

func (m *roomManager) inboxLarkConversation(ctx context.Context, svc *service, source platform.SourceRef) (lark.ConversationRelation, error) {
	raw, err := m.resolvePlatformInboxAdmission(ctx, svc, source)
	var relation lark.ConversationRelation
	if err == nil {
		err = json.Unmarshal(raw, &relation)
	}
	return relation, err
}

func (m *roomManager) prepareLarkReferenceAction(ctx context.Context, id MemberIdentity, a platform.AccessContext) (referenceActionSession, error) {
	return m.prepareReferenceAction(ctx, id, a, "lark", false)
}

func (m *roomManager) resolveLarkActionTarget(ctx context.Context, id MemberIdentity, l platform.TargetLocator) (platform.TargetResolution, referenceActionSession, error) {
	return m.resolveReferenceActionTarget(ctx, id, l, "lark")
}

func (m *roomManager) checkLarkReferenceAccessLocked(ctx context.Context, q toolsRequest, a platform.AccessContext) error {
	return m.checkReferenceAccessLocked(ctx, q, a)
}

func (m *roomManager) resolveLarkFollowup(ctx context.Context, id MemberIdentity, s platform.SourceRef) (platform.TargetResolution, platform.AccessContext, error) {
	return m.resolveReferenceFollowup(ctx, id, s)
}

func (m *roomManager) prepareGitlabReferenceAction(ctx context.Context, id MemberIdentity, a platform.AccessContext) (referenceActionSession, error) {
	return m.prepareReferenceAction(ctx, id, a, "gitlab", false)
}

func (m *roomManager) resolveGitlabActionTarget(ctx context.Context, id MemberIdentity, l platform.TargetLocator) (platform.TargetResolution, referenceActionSession, error) {
	return m.resolveReferenceActionTarget(ctx, id, l, "gitlab")
}

func (m *roomManager) resolveGitlabFollowup(ctx context.Context, id MemberIdentity, s platform.SourceRef) (platform.TargetResolution, platform.AccessContext, error) {
	return m.resolveReferenceFollowup(ctx, id, s)
}

func (m *roomManager) checkGitlabReferenceAccessLocked(ctx context.Context, q toolsRequest, a platform.AccessContext) error {
	return m.checkReferenceAccessLocked(ctx, q, a)
}

func gitlabReferenceAccess(id MemberIdentity, a registry.Account, receiver platform.ExternalID) platform.AccessContext {
	return gitlabapp.Definition().ReferenceApplication.Access(referenceAccessBase(id, a), a, platform.AccountIdentity{ID: receiver})
}

func gitlabAccount(origin string, id platform.ExternalID) platform.AccountIdentity {
	return platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "gitlab", Instance: origin}, ID: id}
}

func bOwner(b gitlab.Binding) RoomIdentity {
	return RoomIdentity{RoomID: b.RoomID, RoomInstance: b.RoomInstance}
}

func workspacePlatformTools(b workspaceBinding) string {
	return filepath.Join("resources", "platforms", "gitlab-platforms", b.PlatformID, b.PlatformGeneration)
}
