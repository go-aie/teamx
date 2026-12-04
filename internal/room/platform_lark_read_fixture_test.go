package room

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	lark "github.com/go-aie/teamx/internal/platform/lark/types"
	"github.com/go-aie/teamx/internal/platform/registry"
)

type larkTargetRequest = platformtools.ReadRequest
type larkTargetPage = platformtools.TargetPage

// Bounded reads use explicit per-Membership binding and settled call lifetimes.
type larkReadRequest struct {
	ServiceInfo
	Tool      string                `json:"tool,omitempty"`
	Caller    Caller                `json:"caller"`
	Messages  *lark.MessagesRequest `json:"messages,omitempty"`
	MessageID string                `json:"message_id,omitempty"`
	Target    *larkTargetRequest    `json:"target,omitempty"`
}

func (m *roomManager) readLark(ctx context.Context, r larkReadRequest) (json.RawMessage, error) {
	q := platforms.ToolReadRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: r.ServiceInfo, Caller: r.Caller}, Tool: r.Tool, Target: r.Target, Messages: platformtools.MessageReadRequest{MessageID: r.MessageID}}
	if r.Messages != nil {
		value, _ := json.Marshal(r.Messages)
		raw := json.RawMessage(value)
		q.Messages.Messages = &raw
	}
	return m.readPlatformTool(ctx, "lark", q)
}
func (m *roomManager) recordLarkReadFailureLocked(a registry.Account, err error) error {
	return m.recordToolReadFailureLocked(a, err)
}
