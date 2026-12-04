package room

import (
	native "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/tool"
	"time"
)

func defaultLarkActionGrants(caps platform.ReferenceCapabilities) []tool.ActionGrant {
	return native.DefaultActionGrants(caps)
}
func larkToolGrantPlan(caps platform.ReferenceCapabilities, b tool.Binding, actions []string, old *tool.Binding) ([]tool.ActionGrant, []tool.ActionGrant, error) {
	requested, grants, err := native.ToolGrantPlan(caps, b, actions, old)
	if err != nil {
		return nil, nil, ErrRequest
	}
	return requested, grants, nil
}

const larkCapabilityMaxAge = time.Minute

func projectLarkMemberCapabilities(a platform.AccessContext, operator string, b *tool.Binding, revision uint64, p platformCapabilityResult, caps platform.ReferenceCapabilities, defaults []tool.ActionGrant, now time.Time) memberCapabilityResult {
	return native.Definition().Capabilities.ProjectMember(a, operator, b, revision, p, caps, defaults, now)
}
func validLarkConfigurationReceipt(id MemberIdentity, platformID string, a platform.AccountIdentity, requested []tool.ActionGrant, auth *tool.ActionAuthorization, c *memberCapabilityResult) bool {
	return native.Definition().Capabilities.ValidReceipt(id, platformID, a, requested, auth, c)
}
