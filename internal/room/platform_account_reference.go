package room

import (
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func accountReferenceAccess(id MemberIdentity, a registry.Account) platform.AccessContext {
	return platform.AccessContext{RoomIdentity: id.RoomIdentity, AgentID: id.AgentID, MembershipID: id.MembershipID, Account: a.Identity, PlatformID: a.PlatformID, Generation: a.Generation, PlatformVersion: a.PlatformVersion, CredentialVersion: a.CredentialVersion}
}
