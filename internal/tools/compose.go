package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type composeInput struct {
	Text         string `json:"text" jsonschema:"Text to rewrite"`
	Proofread    bool   `json:"proofread,omitempty" jsonschema:"Fix spelling and grammar"`
	Emojify      bool   `json:"emojify,omitempty" jsonschema:"Add fitting emoji"`
	TranslateTo  string `json:"translate_to,omitempty" jsonschema:"Language code to translate to, e.g. es or en"`
	Tone         string `json:"tone,omitempty" jsonschema:"Name of a Telegram writing tone. An unknown name returns the list of available tones"`
	Instructions string `json:"instructions,omitempty" jsonschema:"Free-form instructions for the rewrite. Cannot be combined with tone"`
}

func registerCompose(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_compose",
		Description: "Rewrite text with Telegram's AI: proofread, translate, add emoji or change the tone. Returns the result without sending it to any chat. The free quota is limited without Telegram Premium.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false, // Uses up the free quota.
			DestructiveHint: ptrBool(false),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input composeInput) (*mcp.CallToolResult, any, error) {
		return handleCompose(ctx, deps, input), nil, nil
	})
}

func handleCompose(ctx context.Context, deps *Deps, input composeInput) *mcp.CallToolResult {
	if input.Text == "" {
		return toolError("text is required")
	}
	if input.Tone != "" && input.Instructions != "" {
		return toolError("tone and instructions cannot be combined")
	}

	req := &tg.MessagesComposeMessageWithAIRequest{
		Text:            tg.TextWithEntities{Text: input.Text},
		Proofread:       input.Proofread,
		Emojify:         input.Emojify,
		TranslateToLang: input.TranslateTo,
	}
	switch {
	case input.Instructions != "":
		req.Tone = &tg.InputAiComposeToneSingleUse{CustomPrompt: input.Instructions}
	case input.Tone != "":
		tone, err := findTone(ctx, deps, input.Tone)
		if err != nil {
			return apiError("find the tone", err)
		}
		req.Tone = tone
	case !input.Proofread && !input.Emojify && input.TranslateTo == "":
		return toolError("nothing to do: set proofread, emojify, translate_to, tone, or instructions")
	}

	result, err := deps.API.MessagesComposeMessageWithAI(ctx, req)
	if err != nil {
		return apiError("compose", err)
	}
	return textResult(result.ResultText.Text)
}

// findTone looks up a built-in or saved tone by its name.
func findTone(ctx context.Context, deps *Deps, name string) (tg.InputAiComposeToneClass, error) {
	response, err := deps.API.AicomposeGetTones(ctx, 0)
	if err != nil {
		return nil, err
	}
	list, ok := response.(*tg.AicomposeTones)
	if !ok {
		return nil, fmt.Errorf("unexpected response type %T", response)
	}

	var available []string
	for _, class := range list.Tones {
		switch tone := class.(type) {
		case *tg.AiComposeToneDefault:
			if strings.EqualFold(name, tone.Title) || strings.EqualFold(name, tone.Tone) {
				return &tg.InputAiComposeToneDefault{Tone: tone.Tone}, nil
			}
			available = append(available, tone.Title)
		case *tg.AiComposeTone:
			if strings.EqualFold(name, tone.Title) {
				return &tg.InputAiComposeToneID{ID: tone.ID, AccessHash: tone.AccessHash}, nil
			}
			available = append(available, tone.Title)
		}
	}
	return nil, fmt.Errorf("unknown tone %q, available: %s", name, strings.Join(available, ", "))
}
