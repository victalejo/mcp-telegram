package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type topicsInput struct {
	Chat  string `json:"chat" jsonschema:"Forum group reference: @username or channel:ID"`
	Query string `json:"query,omitempty" jsonschema:"Only return topics whose title matches this text"`
	Limit int    `json:"limit,omitempty" jsonschema:"Max topics to return (default from config)"`
}

func registerTopics(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_topics",
		Description: "List the topics of a whitelisted forum group. Use the topic ID with tg_history, tg_search and tg_send.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: ptrBool(false),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input topicsInput) (*mcp.CallToolResult, any, error) {
		return handleTopics(ctx, deps, input), nil, nil
	})
}

func handleTopics(ctx context.Context, deps *Deps, input topicsInput) *mcp.CallToolResult {
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermRead)
	if denied != nil {
		return denied
	}

	limit := min(clampLimit(input.Limit, deps.Limits.MaxDialogsPerRequest), 100)
	result, err := deps.API.MessagesGetForumTopics(ctx, &tg.MessagesGetForumTopicsRequest{
		Peer:  chat.peer.InputPeer(),
		Q:     input.Query,
		Limit: limit,
	})
	if err != nil {
		return apiError("list topics", err)
	}

	var lines []string
	for _, class := range result.Topics {
		topic, ok := class.(*tg.ForumTopic)
		if !ok {
			continue
		}
		line := fmt.Sprintf("- [%d] %s", topic.ID, topic.Title)
		var traits []string
		if topic.Pinned {
			traits = append(traits, "pinned")
		}
		if topic.Closed {
			traits = append(traits, "closed")
		}
		if topic.Hidden {
			traits = append(traits, "hidden")
		}
		if len(traits) > 0 {
			line += " (" + strings.Join(traits, ", ") + ")"
		}
		if topic.UnreadCount > 0 {
			line += fmt.Sprintf(" unread:%d", topic.UnreadCount)
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return textResult("No topics found.")
	}
	if result.Count > len(lines) {
		lines = append(lines, fmt.Sprintf("\n[%d of %d topics shown, use query to narrow down]", len(lines), result.Count))
	}
	return textResult(strings.Join(lines, "\n"))
}
