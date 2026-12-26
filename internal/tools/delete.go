package tools

import (
	"context"
	"fmt"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type deleteInput struct {
	Chat        string `json:"chat" jsonschema:"Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	MessageIDs  string `json:"message_ids" jsonschema:"Comma-separated message IDs to delete (e.g. 123,456,789)"`
	ForEveryone bool   `json:"for_everyone,omitempty" jsonschema:"In private chats and basic groups, also delete for the other participants. In channels and supergroups messages are always deleted for everyone"`
	Scheduled   bool   `json:"scheduled,omitempty" jsonschema:"The IDs are of scheduled messages (see tg_scheduled)"`
}

func registerDelete(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_delete",
		Description: "Permanently delete messages, or cancel scheduled ones, in a whitelisted chat. This cannot be undone. Requires 'delete' permission.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: ptrBool(true),
			IdempotentHint:  true,
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input deleteInput) (*mcp.CallToolResult, any, error) {
		return handleDelete(ctx, deps, input), nil, nil
	})
}

func handleDelete(ctx context.Context, deps *Deps, input deleteInput) *mcp.CallToolResult {
	ids, err := parseMessageIDs(input.MessageIDs)
	if err != nil {
		return toolError(fmt.Sprintf("invalid message_ids: %v", err))
	}
	if len(ids) > deps.Limits.MaxMessagesPerRequest {
		return toolError(fmt.Sprintf("too many messages: %d (max %d)", len(ids), deps.Limits.MaxMessagesPerRequest))
	}
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermDelete)
	if denied != nil {
		return denied
	}

	if input.Scheduled {
		_, err := deps.API.MessagesDeleteScheduledMessages(ctx, &tg.MessagesDeleteScheduledMessagesRequest{
			Peer: chat.peer.InputPeer(),
			ID:   ids,
		})
		if err != nil {
			return apiError("delete scheduled messages", err)
		}
		return textResult(fmt.Sprintf("Cancelled %d scheduled message(s) in %s", len(ids), input.Chat))
	}

	var affected *tg.MessagesAffectedMessages
	if channel, ok := chat.peer.(ChannelPeer); ok {
		affected, err = deps.API.ChannelsDeleteMessages(ctx, &tg.ChannelsDeleteMessagesRequest{
			Channel: channel.InputChannel(),
			ID:      ids,
		})
	} else {
		// This method takes no chat at all, only IDs.
		if err := checkMessages(ctx, deps, chat, ids...); err != nil {
			return apiError("delete messages", err)
		}
		affected, err = deps.API.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{
			Revoke: input.ForEveryone,
			ID:     ids,
		})
	}
	if err != nil {
		return apiError("delete messages", err)
	}
	return textResult(fmt.Sprintf("Deleted %d of %d message(s) in %s", affected.PtsCount, len(ids), input.Chat))
}
