package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/gotd/td/telegram/message/entity"
	"github.com/gotd/td/telegram/message/html"
	"github.com/gotd/td/telegram/message/markdown"
	"github.com/gotd/td/tg"
)

// messageContent is message text ready to be sent.
type messageContent struct {
	Text     string
	Entities []tg.MessageEntityClass
}

// parseContent converts text in the given format to message content. An empty
// format means plain text.
func parseContent(ctx context.Context, deps *Deps, format, text string) (messageContent, error) {
	if text == "" {
		return messageContent{}, nil
	}

	var builder entity.Builder
	switch format {
	case "", "plain":
		return messageContent{Text: text}, nil
	case "markdown":
		opts := markdown.Options{UserResolver: mentionResolver(ctx, deps)}
		if err := markdown.Markdown(strings.NewReader(text), &builder, opts); err != nil {
			return messageContent{}, fmt.Errorf("invalid markdown: %w", err)
		}
	case "html":
		opts := html.Options{UserResolver: mentionResolver(ctx, deps)}
		if err := html.HTML(strings.NewReader(text), &builder, opts); err != nil {
			return messageContent{}, fmt.Errorf("invalid html: %w", err)
		}
	default:
		return messageContent{}, fmt.Errorf("unknown format %q: use plain, markdown, or html", format)
	}

	content := messageContent{}
	content.Text, content.Entities = builder.Complete()
	if content.Text == "" {
		return messageContent{}, fmt.Errorf("text is empty after applying the %s format", format)
	}
	return content, nil
}

// mentionResolver supplies the access hash that user accounts need to mention
// someone by ID.
func mentionResolver(ctx context.Context, deps *Deps) entity.UserResolver {
	return func(id int64) (tg.InputUserClass, error) {
		resolved, _, err := deps.Resolver.ResolvePeerForTool(ctx, fmt.Sprintf("user:%d", id))
		if err != nil {
			return nil, err
		}
		switch user := resolved.InputPeer().(type) {
		case *tg.InputPeerUser:
			return &tg.InputUser{UserID: user.UserID, AccessHash: user.AccessHash}, nil
		case *tg.InputPeerSelf:
			return &tg.InputUserSelf{}, nil
		default:
			return nil, fmt.Errorf("user:%d is not a user", id)
		}
	}
}
