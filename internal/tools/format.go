package tools

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram/message/entity"
	"github.com/gotd/td/telegram/message/html"
	"github.com/gotd/td/telegram/message/markdown"
	"github.com/gotd/td/telegram/message/rich"
	"github.com/gotd/td/tg"
)

// messageContent is message text ready to be sent.
type messageContent struct {
	Text     string
	Entities []tg.MessageEntityClass
	Rich     tg.InputRichMessageClass // set instead of Text for the rich format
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
	case "rich":
		message, err := parseRich(ctx, deps, text)
		if err != nil {
			return messageContent{}, fmt.Errorf("invalid rich markdown: %w", err)
		}
		return messageContent{Rich: message}, nil
	default:
		return messageContent{}, fmt.Errorf("unknown format %q: use plain, markdown, html, or rich", format)
	}

	content := messageContent{}
	content.Text, content.Entities = builder.Complete()
	if content.Text == "" {
		return messageContent{}, fmt.Errorf("text is empty after applying the %s format", format)
	}
	return content, nil
}

var richMention = regexp.MustCompile(`tg://user\?id=(\d+)`)

// parseRich converts Markdown to the blocks of a rich message.
func parseRich(ctx context.Context, deps *Deps, text string) (*tg.InputRichMessage, error) {
	blocks, err := rich.ParseMarkdown(strings.NewReader(text))
	if err != nil {
		return nil, err
	}
	if len(blocks) == 0 {
		return nil, fmt.Errorf("the message is empty")
	}
	message := rich.New(blocks...).Input()

	// Blocks only carry the IDs of mentioned users, so the users themselves have
	// to be listed separately.
	resolve := mentionResolver(ctx, deps)
	seen := map[int64]bool{}
	for _, match := range richMention.FindAllStringSubmatch(text, -1) {
		id, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil || seen[id] {
			continue
		}
		seen[id] = true
		user, err := resolve(id)
		if err != nil {
			return nil, err
		}
		message.Users = append(message.Users, user)
	}
	return message, nil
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
