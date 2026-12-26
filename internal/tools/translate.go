package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxTranslateMessages is how many texts Telegram translates in one request.
const maxTranslateMessages = 20

type translateInput struct {
	Language   string `json:"language" jsonschema:"Language code to translate to, e.g. es or en"`
	Text       string `json:"text,omitempty" jsonschema:"Text to translate. Use either this or chat and message_ids"`
	Chat       string `json:"chat,omitempty" jsonschema:"Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	MessageIDs string `json:"message_ids,omitempty" jsonschema:"Comma-separated IDs of the messages to translate (max 20)"`
}

func registerTranslate(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_translate",
		Description: "Translate messages of a whitelisted chat, or any text, with Telegram's translator. Nothing is sent to any chat.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: ptrBool(false),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input translateInput) (*mcp.CallToolResult, any, error) {
		return handleTranslate(ctx, deps, input), nil, nil
	})
}

func handleTranslate(ctx context.Context, deps *Deps, input translateInput) *mcp.CallToolResult {
	if input.Language == "" {
		return toolError("language is required")
	}
	fromChat := input.Chat != "" || input.MessageIDs != ""
	if fromChat == (input.Text != "") {
		return toolError("provide either text, or chat and message_ids")
	}
	if !fromChat {
		translated, err := translateTexts(ctx, deps, input.Language, input.Text)
		if err != nil {
			return apiError("translate", err)
		}
		return textResult(translated[0])
	}

	ids, err := parseMessageIDs(input.MessageIDs)
	if err != nil {
		return toolError(fmt.Sprintf("invalid message_ids: %v", err))
	}
	if len(ids) > maxTranslateMessages {
		return toolError(fmt.Sprintf("too many messages: %d (max %d)", len(ids), maxTranslateMessages))
	}
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermRead)
	if denied != nil {
		return denied
	}

	elems, err := fetchFullMessages(ctx, deps, chat, ids...)
	if err != nil {
		return apiError("translate", err)
	}
	// Telegram can translate messages by ID, but that skips rich messages, so
	// their text is sent instead.
	texts := make([]string, 0, len(elems))
	for _, elem := range elems {
		var text string
		if msg, ok := elem.Msg.(*tg.Message); ok {
			text = plainMessageText(msg)
		}
		if text == "" {
			return toolError(fmt.Sprintf("message %d has no text to translate", elem.Msg.GetID()))
		}
		texts = append(texts, text)
	}

	translated, err := translateTexts(ctx, deps, input.Language, texts...)
	if err != nil {
		return apiError("translate", err)
	}
	lines := make([]string, len(translated))
	for i, text := range translated {
		lines[i] = fmt.Sprintf("[%d] %s", ids[i], text)
	}
	return textResult(strings.Join(lines, "\n"))
}

// translateTexts returns one translation per text, in the same order.
func translateTexts(ctx context.Context, deps *Deps, language string, texts ...string) ([]string, error) {
	req := &tg.MessagesTranslateTextRequest{ToLang: language}
	for _, text := range texts {
		req.Text = append(req.Text, tg.TextWithEntities{Text: text})
	}
	response, err := deps.API.MessagesTranslateText(ctx, req)
	if err != nil {
		return nil, err
	}
	if len(response.Result) != len(texts) {
		return nil, fmt.Errorf("got %d translations for %d texts", len(response.Result), len(texts))
	}
	translated := make([]string, len(texts))
	for i, result := range response.Result {
		translated[i] = result.Text
	}
	return translated, nil
}
