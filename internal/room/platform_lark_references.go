package room

import (
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func larkReferenceAccess(id MemberIdentity, account registry.Account, source platform.SourceRef) platform.AccessContext {
	a := platform.AccessContext{RoomIdentity: id.RoomIdentity, AgentID: id.AgentID, MembershipID: id.MembershipID, Account: account.Identity, PlatformID: account.PlatformID, Generation: account.Generation, PlatformVersion: account.PlatformVersion, CredentialVersion: account.CredentialVersion}
	if source.Reference.RecipientID.Valid() {
		a.Receiver = platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "lark", Instance: source.Instance, Tenant: source.Reference.AccountTenant}, ID: source.Reference.RecipientID}
	}
	return a
}
