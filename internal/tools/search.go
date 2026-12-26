package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/message/peer"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type searchInput struct {
	Chat     string `json:"chat" jsonschema:"required,Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	Query    string `json:"query,omitempty" jsonschema:"Text to search for; file names match too. Optional with kind"`
	Kind     string `json:"kind,omitempty" jsonschema:"Only messages with this content: photo, video, document, audio, voice, link or gif. PDFs and other files are documents"`
	Limit    int    `json:"limit,omitempty" jsonschema:"Max results to return (default from config)"`
	OffsetID int    `json:"offset_id,omitempty" jsonschema:"Message ID to start from for pagination"`
	From     string `json:"from,omitempty" jsonschema:"Filter by sender: @username or user:ID"`
	Topic    int    `json:"topic,omitempty" jsonschema:"Only search in this forum topic (see tg_topics)"`
}

func registerSearch(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_search",
		Description: "Search for messages in a whitelisted chat by text, by kind of content (photos, videos, documents, voice messages...) or both, newest first. Supports pagination (offset_id) and sender filter (from).",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: ptrBool(false),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input searchInput) (*mcp.CallToolResult, any, error) {
		return handleSearch(ctx, deps, input), nil, nil
	})
}

func handleSearch(ctx context.Context, deps *Deps, input searchInput) *mcp.CallToolResult {
	filter, err := searchFilter(input.Query, input.Kind)
	if err != nil {
		return toolError(err.Error())
	}

	chatPeer, identity, err := deps.Resolver.ResolvePeerForTool(ctx, input.Chat)
	if err != nil {
		return toolError(fmt.Sprintf("cannot resolve chat: %v", err))
	}

	if !deps.ACL.Allowed(identity, config.PermRead) {
		return toolError(fmt.Sprintf("access denied: %s does not have 'read' permission", input.Chat))
	}

	limit := input.Limit
	if limit <= 0 || limit > deps.Limits.MaxMessagesPerRequest {
		limit = deps.Limits.MaxMessagesPerRequest
	}

	req := &tg.MessagesSearchRequest{
		Peer:     chatPeer.InputPeer(),
		Q:        input.Query,
		Filter:   filter,
		Limit:    limit,
		OffsetID: input.OffsetID,
		TopMsgID: input.Topic,
	}

	// Optional sender filter.
	if input.From != "" {
		fromPeer, _, err := deps.Resolver.ResolvePeerForTool(ctx, input.From)
		if err != nil {
			return toolError(fmt.Sprintf("cannot resolve from: %v", err))
		}
		req.SetFromID(fromPeer.InputPeer())
	}

	result, err := deps.API.MessagesSearch(ctx, req)
	if err != nil {
		return toolError(fmt.Sprintf("search failed: %v", err))
	}

	modified, ok := result.AsModified()
	if !ok {
		return toolError("unexpected search response type")
	}

	messages := modified.GetMessages()
	users := modified.GetUsers()
	chats := modified.GetChats()

	usersMap := make(map[int64]*tg.User, len(users))
	for _, u := range users {
		if user, ok := u.AsNotEmpty(); ok {
			usersMap[user.ID] = user
		}
	}
	chatsMap := make(map[int64]*tg.Chat)
	channelsMap := make(map[int64]*tg.Channel)
	for _, c := range chats {
		switch v := c.(type) {
		case *tg.Chat:
			chatsMap[v.ID] = v
		case *tg.Channel:
			channelsMap[v.ID] = v
		}
	}

	entities := peer.NewEntities(usersMap, chatsMap, channelsMap)
	dl := downloader.NewDownloader()

	var lines []string
	var lastID int
	for _, msgClass := range messages {
		msg, ok := msgClass.AsNotEmpty()
		if !ok {
			continue
		}

		lines = append(lines, renderMessage(ctx, deps, dl, msg, entities))
		lastID = msg.GetID()
	}

	if len(lines) == 0 {
		return textResult(fmt.Sprintf("No messages found matching %s.", describeSearch(input.Query, input.Kind)))
	}

	out := strings.Join(lines, "\n")
	if len(lines) == limit && lastID > 0 {
		out += fmt.Sprintf("\n\n[Use offset_id=%d to load more results]", lastID)
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: out},
		},
	}
}

// searchFilter returns Telegram's filter for a kind of content. Telegram needs
// a text, a kind or both.
func searchFilter(query, kind string) (tg.MessagesFilterClass, error) {
	switch kind {
	case "":
		if query == "" {
			return nil, errors.New("query is required unless kind is set")
		}
		return &tg.InputMessagesFilterEmpty{}, nil
	case "photo":
		return &tg.InputMessagesFilterPhotos{}, nil
	case "video":
		return &tg.InputMessagesFilterVideo{}, nil
	case "document":
		return &tg.InputMessagesFilterDocument{}, nil
	case "audio":
		return &tg.InputMessagesFilterMusic{}, nil
	case "voice":
		return &tg.InputMessagesFilterRoundVoice{}, nil
	case "link":
		return &tg.InputMessagesFilterURL{}, nil
	case "gif":
		return &tg.InputMessagesFilterGif{}, nil
	default:
		return nil, fmt.Errorf("unknown kind %q: use photo, video, document, audio, voice, link or gif", kind)
	}
}

func describeSearch(query, kind string) string {
	switch {
	case kind == "":
		return fmt.Sprintf("%q", query)
	case query == "":
		return "kind " + kind
	default:
		return fmt.Sprintf("%q with kind %s", query, kind)
	}
}
