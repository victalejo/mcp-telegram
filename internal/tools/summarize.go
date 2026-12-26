package tools

import (
	"context"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type summarizeInput struct {
	Chat      string `json:"chat" jsonschema:"Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	MessageID int    `json:"message_id" jsonschema:"ID of the message to summarize"`
	Language  string `json:"language,omitempty" jsonschema:"Language code of the summary, e.g. es or en (default: the language of the message)"`
}

func registerSummarize(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_summarize",
		Description: "Summarize one long message of a whitelisted chat with Telegram's AI. The free quota is limited without Telegram Premium.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false, // Uses up the free quota.
			DestructiveHint: ptrBool(false),
			IdempotentHint:  true,
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input summarizeInput) (*mcp.CallToolResult, any, error) {
		return handleSummarize(ctx, deps, input), nil, nil
	})
}

func handleSummarize(ctx context.Context, deps *Deps, input summarizeInput) *mcp.CallToolResult {
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermRead)
	if denied != nil {
		return denied
	}
	if err := checkMessages(ctx, deps, chat, input.MessageID); err != nil {
		return apiError("summarize", err)
	}

	summary, err := deps.API.MessagesSummarizeText(ctx, &tg.MessagesSummarizeTextRequest{
		Peer:   chat.peer.InputPeer(),
		ID:     input.MessageID,
		ToLang: input.Language,
	})
	if err != nil {
		return apiError("summarize", err)
	}
	return textResult(summary.Text)
}
