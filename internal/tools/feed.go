package tools

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	feedPageSize = 50
	feedMaxPages = 5
)

type feedInput struct {
	Limit  int    `json:"limit,omitempty" jsonschema:"Max posts to return (default from config)"`
	Offset string `json:"offset,omitempty" jsonschema:"Continue from an earlier result: the offset value it ended with"`
}

func registerFeed(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_feed",
		Description: "Read the latest posts of the channels you follow as one feed, newest first. Only channels with 'read' permission are shown.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: ptrBool(false),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input feedInput) (*mcp.CallToolResult, any, error) {
		return handleFeed(ctx, deps, input), nil, nil
	})
}

func handleFeed(ctx context.Context, deps *Deps, input feedInput) *mcp.CallToolResult {
	req := &tg.FeedGetFeedRequest{Limit: feedPageSize}
	if input.Offset != "" {
		offset, err := parseFeedOffset(input.Offset)
		if err != nil {
			return toolError(err.Error())
		}
		req.OffsetPosition = offset
	}

	limit := clampLimit(input.Limit, deps.Limits.MaxMessagesPerRequest)
	quiet, dl := withoutDownloads(deps), downloader.NewDownloader()

	var lines []string
	var lastShown tg.FeedPosition
	for page := 0; page < feedMaxPages && len(lines) < limit; page++ {
		response, err := deps.API.FeedGetFeed(ctx, req)
		if err != nil {
			return apiError("read the feed", err)
		}
		result, ok := response.(*tg.FeedFeedMessages)
		if !ok {
			return toolError(fmt.Sprintf("unexpected response type %T", response))
		}

		entities := newEntities(result.Users, result.Chats)
		posts := newestFirst(result.Messages)
		for _, msg := range posts {
			identity, ref, name, _ := describePeer(msg.GetPeerID(), entities)
			if len(lines) >= limit || !deps.ACL.Allowed(identity, config.PermRead) {
				continue
			}
			lines = append(lines, fmt.Sprintf("%s (%s) %s", name, ref,
				renderMessage(ctx, quiet, dl, msg, displayPeer(msg.GetPeerID()), entities)))
			lastShown = feedPosition(msg)
		}

		if len(posts) == 0 {
			break
		}
		next := feedPosition(posts[len(posts)-1])
		if minimum, ok := result.GetMinPosition(); ok && minimum.Date <= next.Date {
			next = minimum
		}
		if !req.OffsetPosition.Zero() && next.String() == req.OffsetPosition.String() {
			break
		}
		req.OffsetPosition = next
	}

	if len(lines) == 0 {
		return textResult("No posts from whitelisted channels found in the feed.")
	}
	// Only a post that was shown can be the offset: any other one could give
	// away a channel outside the whitelist.
	if offset := formatFeedOffset(lastShown); offset != "" {
		lines = append(lines, fmt.Sprintf("\n[use offset=%s to load older posts]", offset))
	}
	return textResult(strings.Join(lines, "\n"))
}

func newestFirst(classes []tg.MessageClass) []tg.NotEmptyMessage {
	var posts []tg.NotEmptyMessage
	for _, class := range classes {
		if msg, ok := class.AsNotEmpty(); ok {
			posts = append(posts, msg)
		}
	}
	slices.SortStableFunc(posts, func(a, b tg.NotEmptyMessage) int {
		return cmp.Compare(b.GetDate(), a.GetDate())
	})
	return posts
}

func feedPosition(msg tg.NotEmptyMessage) tg.FeedPosition {
	return tg.FeedPosition{Date: msg.GetDate(), Peer: msg.GetPeerID(), ID: msg.GetID()}
}

// formatFeedOffset encodes a feed position as "date:channel:message".
func formatFeedOffset(position tg.FeedPosition) string {
	channel, ok := position.Peer.(*tg.PeerChannel)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d", position.Date, channel.ChannelID, position.ID)
}

func parseFeedOffset(offset string) (tg.FeedPosition, error) {
	var date, id int
	var channelID int64
	if n, err := fmt.Sscanf(offset, "%d:%d:%d", &date, &channelID, &id); err != nil || n != 3 {
		return tg.FeedPosition{}, fmt.Errorf("invalid offset %q: use the value from an earlier result", offset)
	}
	return tg.FeedPosition{Date: date, Peer: &tg.PeerChannel{ChannelID: channelID}, ID: id}, nil
}
