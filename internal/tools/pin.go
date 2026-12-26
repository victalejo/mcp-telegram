package tools

import (
	"context"
	"fmt"

	"github.com/Prgebish/mcp-telegram/internal/acl"
	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type pinInput struct {
	Chat        string `json:"chat" jsonschema:"Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	MessageID   int    `json:"message_id" jsonschema:"ID of the message to pin or unpin"`
	Unpin       bool   `json:"unpin,omitempty" jsonschema:"Unpin the message instead of pinning it"`
	Notify      bool   `json:"notify,omitempty" jsonschema:"Notify the members about the pinned message (default: pin silently)"`
	ForEveryone bool   `json:"for_everyone,omitempty" jsonschema:"In private chats, also pin for the other person. In groups and channels messages are always pinned for everyone"`
}

func registerPin(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_pin",
		Description: "Pin or unpin a message in a whitelisted chat. Requires 'pin' permission.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: ptrBool(false),
			IdempotentHint:  true,
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input pinInput) (*mcp.CallToolResult, any, error) {
		return handlePin(ctx, deps, input), nil, nil
	})
}

func handlePin(ctx context.Context, deps *Deps, input pinInput) *mcp.CallToolResult {
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermPin)
	if denied != nil {
		return denied
	}
	if err := checkMessages(ctx, deps, chat, input.MessageID); err != nil {
		return apiError("update the pinned message", err)
	}

	_, err := deps.API.MessagesUpdatePinnedMessage(ctx, &tg.MessagesUpdatePinnedMessageRequest{
		Peer:      chat.peer.InputPeer(),
		ID:        input.MessageID,
		Unpin:     input.Unpin,
		Silent:    !input.Notify,
		PmOneside: chat.identity.Kind == acl.KindUser && !input.ForEveryone,
	})
	if err != nil {
		return apiError("update the pinned message", err)
	}

	action := "Pinned"
	if input.Unpin {
		action = "Unpinned"
	}
	return textResult(fmt.Sprintf("%s message %d in %s", action, input.MessageID, input.Chat))
}
