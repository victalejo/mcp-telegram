package tools

import (
	"bytes"
	"context"
	"fmt"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/query/messages"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type messageInput struct {
	Chat      string `json:"chat" jsonschema:"Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	MessageID int    `json:"message_id" jsonschema:"ID of the message to read"`
}

func registerMessage(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_message",
		Description: "Read one message of a whitelisted chat in full, including long rich messages that tg_history shows as truncated. If the message has a photo, the image is returned too.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: ptrBool(false),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input messageInput) (*mcp.CallToolResult, any, error) {
		return handleMessage(ctx, deps, input), nil, nil
	})
}

func handleMessage(ctx context.Context, deps *Deps, input messageInput) *mcp.CallToolResult {
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermRead)
	if denied != nil {
		return denied
	}
	elems, err := fetchFullMessages(ctx, deps, chat, input.MessageID)
	if err != nil {
		return apiError("read message", err)
	}
	dl := downloader.NewDownloader()
	result := textResult(renderMessage(ctx, deps, dl, elems[0].Msg, elems[0].Entities))
	if msg, ok := elems[0].Msg.(*tg.Message); ok {
		if media, ok := msg.Media.(*tg.MessageMediaPhoto); ok {
			result.Content = append(result.Content, photoContent(ctx, deps, dl, media))
		}
	}
	return result
}

// maxInlinePhotoSide limits the photos returned to the model: clients reject
// large results, and more pixels than this are scaled down anyway.
const maxInlinePhotoSide = 1280

// photoContent returns the photo itself, or a note explaining why it is
// missing: the text of the message is still useful without it.
func photoContent(ctx context.Context, deps *Deps, dl *downloader.Downloader, media *tg.MessageMediaPhoto) mcp.Content {
	var data bytes.Buffer
	location, err := photoLocation(media, maxInlinePhotoSide)
	if err == nil {
		_, err = dl.Download(deps.API, location).Stream(ctx, &data)
	}
	if err != nil {
		return &mcp.TextContent{Text: fmt.Sprintf("[the photo could not be loaded: %v]", err)}
	}
	return &mcp.ImageContent{Data: data.Bytes(), MIMEType: "image/jpeg"}
}

// fetchFullMessages is fetchMessages for callers that need the whole text:
// Telegram only includes the beginning of long rich messages in regular
// responses.
func fetchFullMessages(ctx context.Context, deps *Deps, chat chatTarget, ids ...int) ([]messages.Elem, error) {
	elems, err := fetchMessages(ctx, deps, chat, ids...)
	if err != nil {
		return nil, err
	}
	for _, elem := range elems {
		msg, ok := elem.Msg.(*tg.Message)
		if !ok || !msg.RichMessage.Part {
			continue
		}
		response, err := deps.API.MessagesGetRichMessage(ctx, &tg.MessagesGetRichMessageRequest{
			Peer: chat.peer.InputPeer(),
			ID:   msg.ID,
		})
		if err != nil {
			return nil, err
		}
		result, ok := response.AsModified()
		if !ok {
			continue
		}
		for _, class := range result.GetMessages() {
			if full, ok := class.(*tg.Message); ok && full.ID == msg.ID {
				msg.RichMessage = full.RichMessage
			}
		}
	}
	return elems, nil
}
