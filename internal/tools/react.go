package tools

import (
	"context"
	"fmt"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type reactInput struct {
	Chat      string `json:"chat" jsonschema:"Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	MessageID int    `json:"message_id" jsonschema:"ID of the message to react to"`
	Emoji     string `json:"emoji,omitempty" jsonschema:"Reaction emoji, e.g. 👍. Replaces your current reaction; leave empty to remove it"`
}

func registerReact(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_react",
		Description: "Set or remove your emoji reaction on a message in a whitelisted chat. Requires 'react' permission.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: ptrBool(false),
			IdempotentHint:  true,
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input reactInput) (*mcp.CallToolResult, any, error) {
		return handleReact(ctx, deps, input), nil, nil
	})
}

func handleReact(ctx context.Context, deps *Deps, input reactInput) *mcp.CallToolResult {
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermReact)
	if denied != nil {
		return denied
	}
	if err := checkMessages(ctx, deps, chat, input.MessageID); err != nil {
		return apiError("react", err)
	}

	req := &tg.MessagesSendReactionRequest{
		Peer:  chat.peer.InputPeer(),
		MsgID: input.MessageID,
	}
	if input.Emoji != "" {
		req.Reaction = []tg.ReactionClass{&tg.ReactionEmoji{Emoticon: input.Emoji}}
	}
	if _, err := deps.API.MessagesSendReaction(ctx, req); err != nil {
		return apiError("react", err)
	}

	if input.Emoji == "" {
		return textResult(fmt.Sprintf("Removed the reaction from message %d in %s", input.MessageID, input.Chat))
	}
	return textResult(fmt.Sprintf("Reacted with %s to message %d in %s", input.Emoji, input.MessageID, input.Chat))
}
