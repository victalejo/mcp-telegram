package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	globalSearchPageSize = 100
	globalSearchMaxPages = 5
)

type searchGlobalInput struct {
	Query string `json:"query" jsonschema:"Text to search for"`
	Limit int    `json:"limit,omitempty" jsonschema:"Max results to return (default from config)"`
}

func registerSearchGlobal(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_search_global",
		Description: "Search for messages by text across all chats with 'read' permission. Use tg_search to look deeper into a single chat.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: ptrBool(false),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input searchGlobalInput) (*mcp.CallToolResult, any, error) {
		return handleSearchGlobal(ctx, deps, input), nil, nil
	})
}

func handleSearchGlobal(ctx context.Context, deps *Deps, input searchGlobalInput) *mcp.CallToolResult {
	if input.Query == "" {
		return toolError("query is required")
	}

	limit := clampLimit(input.Limit, deps.Limits.MaxMessagesPerRequest)
	quiet, dl := withoutDownloads(deps), downloader.NewDownloader()
	req := &tg.MessagesSearchGlobalRequest{
		Q:          input.Query,
		Filter:     &tg.InputMessagesFilterEmpty{},
		OffsetPeer: &tg.InputPeerEmpty{},
		Limit:      globalSearchPageSize,
	}

	// Telegram searches the whole account, so results outside the whitelist are
	// dropped here and more pages are read to make up for them.
	var lines []string
	exhausted := false
	for page := 0; page < globalSearchMaxPages && len(lines) < limit && !exhausted; page++ {
		response, err := deps.API.MessagesSearchGlobal(ctx, req)
		if err != nil {
			return apiError("search", err)
		}
		result, ok := response.AsModified()
		if !ok {
			return toolError("unexpected search response type")
		}

		entities := newEntities(result.GetUsers(), result.GetChats())
		found := result.GetMessages()
		for _, class := range found {
			msg, ok := class.AsNotEmpty()
			if !ok || len(lines) >= limit {
				continue
			}
			identity, ref, name, _ := describePeer(msg.GetPeerID(), entities)
			if !deps.ACL.Allowed(identity, config.PermRead) {
				continue
			}
			lines = append(lines, fmt.Sprintf("%s (%s) %s", name, ref,
				renderMessage(ctx, quiet, dl, msg, displayPeer(msg.GetPeerID()), entities)))
		}

		exhausted = !nextGlobalPage(req, result, found)
	}

	if len(lines) == 0 {
		return textResult(fmt.Sprintf("No messages found matching %q in whitelisted chats.", input.Query))
	}
	return textResult(strings.Join(lines, "\n"))
}

// nextGlobalPage moves the request offsets past the page just received. It
// reports false when there are no more pages.
func nextGlobalPage(req *tg.MessagesSearchGlobalRequest, result tg.ModifiedMessagesMessages, found []tg.MessageClass) bool {
	slice, ok := result.(*tg.MessagesMessagesSlice)
	if !ok || len(found) == 0 {
		return false
	}
	last, ok := found[len(found)-1].AsNotEmpty()
	if !ok {
		return false
	}
	offsetPeer, err := newEntities(slice.Users, slice.Chats).ExtractPeer(last.GetPeerID())
	if err != nil {
		return false
	}
	req.OffsetRate = slice.NextRate
	req.OffsetPeer = offsetPeer
	req.OffsetID = last.GetID()
	return true
}
