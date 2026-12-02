package lark

import (
	"context"

	"github.com/go-aie/teamx/internal/platform"
	larktypes "github.com/go-aie/teamx/internal/platform/lark/types"
)

type Chat = larktypes.Chat

func (c *Client) Chat(ctx context.Context, account platform.AccountIdentity, id string) (Chat, error) {
	var chat Chat
	if !nativeID(id, "oc_") {
		return chat, failure("invalid_request")
	}
	err := c.guarded(ctx, account, func(ctx context.Context) error {
		if err := c.api(ctx, "/open-apis/im/v1/chats/"+id, map[string]string{"user_id_type": "open_id"}, &chat); err != nil {
			return err
		}
		chat.ID = id // get is addressed by the exact path and does not return chat_id.
		if !chat.Valid() {
			return failure("invalid_response")
		}
		return nil
	})
	if err != nil {
		return Chat{}, err
	}
	return chat, nil
}

type MessageReader interface {
	Messages(context.Context, platform.AccountIdentity, MessagesRequest) (MessagePage, error)
	Message(context.Context, platform.AccountIdentity, string) (Message, error)
	Chat(context.Context, platform.AccountIdentity, string) (Chat, error)
}
