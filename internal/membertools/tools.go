// Package membertools describes the tools available to ordinary Room members.
// The host retains responsibility for authorization, execution and receipts.
package membertools

import (
	"slices"

	"github.com/go-aie/teamx/internal/inputstream"
)

const (
	Send        = "send"
	HistoryList = "history_list"
	HistoryRead = "history_read"

	SendDescription = "Publish one Room message after host confirmation."
	SendTitle       = "发送消息"
	historyTitle    = "查询历史"
)

// Schema is raw JSON. Keep it immutable, including its original field order.
type Definition struct {
	Name, Description, Schema, Title string
}

var roomTextV1 = []Definition{
	{
		Name: Send, Description: SendDescription, Title: SendTitle,
		Schema: `{"additionalProperties":false,"properties":{"reply_to":{"minimum":1,"type":"integer"},"text":{"type":"string"}},"required":["text"],"type":"object"}`,
	},
	{
		Name: HistoryList, Title: historyTitle,
		Description: "List visible Room history without consuming input. Continue with cursor only.",
		Schema:      string(inputstream.ListSchema()),
	},
	{
		Name: HistoryRead, Title: historyTitle,
		Description: "Read visible Room history without consuming it. Start with stream_ref and optional limit. Continue toward older entries with cursor only.",
		Schema:      string(inputstream.HistoryReadSchema()),
	},
}

// RoomTextV1 returns a private copy in native registration order.
func RoomTextV1() []Definition { return slices.Clone(roomTextV1) }

func AllowsRoomTextV1(name string) bool {
	return slices.ContainsFunc(roomTextV1, func(d Definition) bool { return d.Name == name })
}
