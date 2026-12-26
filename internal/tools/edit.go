package tools

import (
	"context"
	"fmt"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type editInput struct {
	Chat      string `json:"chat" jsonschema:"Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	MessageID int    `json:"message_id" jsonschema:"ID of the message to edit"`
	Text      string `json:"text" jsonschema:"New message text, or new caption if the message has media"`
	Format    string `json:"format,omitempty" jsonschema:"How to interpret text: plain (default), markdown, html, or rich (Markdown with headings, lists, tables and formulas; may require Telegram Premium)"`
}

func registerEdit(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_edit",
		Description: "Replace the text or caption of a message you sent in a whitelisted chat. Requires 'edit' permission.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: ptrBool(true),
			IdempotentHint:  true,
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input editInput) (*mcp.CallToolResult, any, error) {
		return handleEdit(ctx, deps, input), nil, nil
	})
}

func handleEdit(ctx context.Context, deps *Deps, input editInput) *mcp.CallToolResult {
	if input.Text == "" {
		return toolError("text is required")
	}
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermEdit)
	if denied != nil {
		return denied
	}
	content, err := parseContent(ctx, deps, input.Format, input.Text)
	if err != nil {
		return toolError(err.Error())
	}
	if err := checkMessages(ctx, deps, chat, input.MessageID); err != nil {
		return apiError("edit message", err)
	}

	_, err = deps.API.MessagesEditMessage(ctx, &tg.MessagesEditMessageRequest{
		Peer:        chat.peer.InputPeer(),
		ID:          input.MessageID,
		Message:     content.Text,
		Entities:    content.Entities,
		RichMessage: content.Rich,
	})
	if err != nil {
		return apiError("edit message", err)
	}
	return textResult(fmt.Sprintf("Edited message %d in %s", input.MessageID, input.Chat))
}
