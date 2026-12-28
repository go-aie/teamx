// Package lark assembles the existing lark capabilities without starting resources.
package lark

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Definition declares static capabilities; it does not access accounts or start queries.
func Definition() platforms.Definition {
	refs := lark.WithImageActions(lark.AcceptedActionCapabilities(nil, nil, nil), nil, nil, nil, nil)
	refs.ValidateResolution = lark.ValidateNotificationResolution
	return platforms.Definition{
		ProfileAuthorization: profileAuthorization(),
		Capabilities:         capabilityApplication(),
		Directory:            directory(),
		ToolReads:            toolReadRoutes(),
		Attachments:          attachmentApplication(),
		ReferenceApplication: referenceApplication(),
		Selection:            selection(),
		Guidance:             platformGuidance(),
		Type:                 platform.TypeDefinition{Provider: "lark", ToolType: "lark", NotificationChannels: []string{"messages"}},
		Connection: &platforms.Connection{ValidMemberAccount: validMemberAccount, Bind: func() platforms.ConnectionRuntime { return BindAccounts(NewConnectionRuntime(nil)) }, Normalize: registry.Normalize, ValidProfile: func(origin string, p platform.CLIProfile) bool {
			return lark.ValidProfile(p) && origin == lark.Origin(p.Brand)
		}},
		Tool: &platforms.Tool{Guidance: toolGuidance(), Bind: BindTool,
			MemberRead: bindMemberReader, MemberReadDescription: "飞书群消息只读查询，按群名或群 ID 和时间范围读取",
			Definition: tool.Definition{Name: "lark", Description: "飞书消息与文档读取、已开放的托管动作；使用入口 --help 查看命令", Provider: "lark", Version: "lark-cli 1.0.99", InternalOnly: true}},
		Sources: []platforms.Source{{ID: lark.MessagesSourceID, Upgrade: notificationUpgrade(), Application: notificationApplication(), BindExecution: BindExecution, New: func() notification.Source {
			return &lark.SearchSource{}
		}, Bind: BindRuntime}},
		Notifications: lark.NotificationCapabilities(), References: &refs,
	}
}
