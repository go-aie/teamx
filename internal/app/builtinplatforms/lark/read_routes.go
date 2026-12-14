package lark

import (
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/identity"
	lark "github.com/go-aie/teamx/internal/platform/lark/types"
	"github.com/go-aie/teamx/internal/platform/registry"
)

type larkTargetRequest = platformtools.ReadRequest
type toolReadWire struct {
	identity.ServiceInfo
	Tool      string                `json:"tool,omitempty"`
	Caller    identity.Caller       `json:"caller"`
	Messages  *lark.MessagesRequest `json:"messages,omitempty"`
	MessageID string                `json:"message_id,omitempty"`
	Target    *larkTargetRequest    `json:"target,omitempty"`
}

func toolReadRoutes() *platforms.ToolReads {
	return &platforms.ToolReads{Routes: []platforms.ToolReadRoute{{Method: "POST", Path: "/v1/platform/lark/target"}, {Method: "POST", Path: "/v1/platform/lark/messages"}, {Method: "POST", Path: "/v1/platform/lark/message"}}, Decode: func(path string, raw json.RawMessage) (platforms.ToolReadRequest, error) {
		var req toolReadWire
		if !platforms.DecodeSelectionValue(raw, &req) || req.Caller.Kind != "agent" || (path == "/v1/platform/lark/target" && (req.Target == nil || req.Messages != nil || req.MessageID != "")) || (path != "/v1/platform/lark/target" && req.Target != nil) || (path == "/v1/platform/lark/messages" && (req.Messages == nil || req.MessageID != "")) || (path == "/v1/platform/lark/message" && (req.Messages != nil || req.MessageID == "")) {
			return platforms.ToolReadRequest{}, registry.ErrRequest
		}
		out := platforms.ToolReadRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: req.ServiceInfo, Caller: req.Caller}, Tool: req.Tool, Target: req.Target, Messages: platformtools.MessageReadRequest{MessageID: req.MessageID}}
		if req.Messages != nil {
			value, _ := json.Marshal(req.Messages)
			r := json.RawMessage(value)
			out.Messages.Messages = &r
		}
		return out, nil
	}}
}
