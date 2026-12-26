package tools

import (
	"context"
	"strings"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type scheduledInput struct {
	Chat string `json:"chat" jsonschema:"Chat reference: @username, user:ID, chat:ID, or channel:ID"`
}

func registerScheduled(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_scheduled",
		Description: "List your scheduled messages in a whitelisted chat with the time they will be sent. Use tg_send to schedule and tg_delete to cancel.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: ptrBool(false),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input scheduledInput) (*mcp.CallToolResult, any, error) {
		return handleScheduled(ctx, deps, input), nil, nil
	})
}

func handleScheduled(ctx context.Context, deps *Deps, input scheduledInput) *mcp.CallToolResult {
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermRead)
	if denied != nil {
		return denied
	}

	response, err := deps.API.MessagesGetScheduledHistory(ctx, &tg.MessagesGetScheduledHistoryRequest{
		Peer: chat.peer.InputPeer(),
	})
	if err != nil {
		return apiError("list scheduled messages", err)
	}
	result, ok := response.AsModified()
	if !ok {
		return toolError("unexpected scheduled messages response type")
	}

	entities := newEntities(result.GetUsers(), result.GetChats())
	quiet, dl := withoutDownloads(deps), downloader.NewDownloader()
	var lines []string
	for _, class := range result.GetMessages() {
		if msg, ok := class.AsNotEmpty(); ok {
			lines = append(lines, renderMessage(ctx, quiet, dl, msg, chat.peer.InputPeer(), entities))
		}
	}
	if len(lines) == 0 {
		return textResult("No scheduled messages.")
	}
	return textResult(strings.Join(lines, "\n"))
}
