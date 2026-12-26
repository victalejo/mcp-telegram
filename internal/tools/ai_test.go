package tools

import (
	"strings"
	"testing"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func richMessage(id int, part bool, paragraphs ...string) *tg.Message {
	msg := &tg.Message{ID: id, PeerID: channelChat.peer, Date: 1700000000}
	content := tg.RichMessage{Part: part}
	for _, text := range paragraphs {
		content.Blocks = append(content.Blocks, &tg.PageBlockParagraph{Text: &tg.TextPlain{Text: text}})
	}
	msg.SetRichMessage(content)
	return msg
}

// partialMessage answers with a truncated rich message until the full one is
// requested.
func partialMessage(request bin.Encoder) bin.Encoder {
	switch request.(type) {
	case *tg.ChannelsGetMessagesRequest:
		return &tg.MessagesMessages{Messages: []tg.MessageClass{richMessage(5, true, "beginning")}}
	case *tg.MessagesGetRichMessageRequest:
		return &tg.MessagesMessages{Messages: []tg.MessageClass{richMessage(5, false, "beginning", "ending")}}
	}
	return nil
}

func TestHandleMessage_LoadsTruncatedMessages(t *testing.T) {
	deps, _ := newFakeDeps(t, partialMessage, config.PermRead)
	result := handleMessage(ctx, deps, messageInput{Chat: channelChat.ref, MessageID: 5})
	wantText(t, result, "[5]", "beginning", "ending")
	if strings.Contains(resultText(result), "truncated") {
		t.Errorf("result = %q", resultText(result))
	}
}

func TestHandleSummarize(t *testing.T) {
	deps, fake := newFakeDeps(t, func(bin.Encoder) bin.Encoder { return &tg.TextWithEntities{Text: "short"} }, config.PermRead)
	wantText(t, handleSummarize(ctx, deps, summarizeInput{Chat: channelChat.ref, MessageID: 5, Language: "es"}), "short")
	if req := requestOf[tg.MessagesSummarizeTextRequest](t, fake); req.ID != 5 || req.ToLang != "es" {
		t.Errorf("unexpected request: %+v", req)
	}

	deps, _ = newFakeDeps(t, func(bin.Encoder) bin.Encoder { return failure("SUMMARY_FLOOD_PREMIUM") }, config.PermRead)
	wantError(t, handleSummarize(ctx, deps, summarizeInput{Chat: channelChat.ref, MessageID: 5}), "Telegram Premium is required")
}

func TestHandleTranslate(t *testing.T) {
	translate := func(request bin.Encoder) bin.Encoder {
		r, ok := request.(*tg.MessagesTranslateTextRequest)
		if !ok {
			return partialMessage(request)
		}
		result := &tg.MessagesTranslateResult{}
		for _, text := range r.Text {
			result.Result = append(result.Result, tg.TextWithEntities{Text: r.ToLang + ":" + text.Text})
		}
		return result
	}

	deps, _ := newFakeDeps(t, translate)
	wantText(t, handleTranslate(ctx, deps, translateInput{Language: "es", Text: "hi"}), "es:hi")

	deps, _ = newFakeDeps(t, translate, config.PermRead)
	wantText(t, handleTranslate(ctx, deps, translateInput{Language: "es", Chat: channelChat.ref, MessageIDs: "5"}), "[5] es:beginning", "ending")

	for _, input := range []translateInput{
		{Text: "hi"},
		{Language: "es"},
		{Language: "es", Text: "hi", Chat: channelChat.ref, MessageIDs: "5"},
		{Language: "es", Chat: channelChat.ref},
	} {
		if result := handleTranslate(ctx, deps, input); !result.IsError {
			t.Errorf("%+v should be rejected, got %q", input, resultText(result))
		}
	}
}

func TestHandleCompose(t *testing.T) {
	handler := func(request bin.Encoder) bin.Encoder {
		if _, ok := request.(*tg.AicomposeGetTonesRequest); ok {
			return &tg.AicomposeTones{Tones: []tg.AiComposeToneClass{
				&tg.AiComposeToneDefault{Tone: "formal", Title: "Formal"},
				&tg.AiComposeTone{ID: 7, AccessHash: 8, Title: "Pirate"},
			}}
		}
		return &tg.MessagesComposedMessageWithAI{ResultText: tg.TextWithEntities{Text: "better"}}
	}

	tests := []struct {
		name  string
		input composeInput
		check func(*tg.MessagesComposeMessageWithAIRequest) bool
	}{
		{"flags", composeInput{Proofread: true, Emojify: true, TranslateTo: "en"}, func(r *tg.MessagesComposeMessageWithAIRequest) bool {
			return r.Proofread && r.Emojify && r.TranslateToLang == "en" && r.Tone == nil
		}},
		{"built-in tone", composeInput{Tone: "formal"}, func(r *tg.MessagesComposeMessageWithAIRequest) bool {
			tone, ok := r.Tone.(*tg.InputAiComposeToneDefault)
			return ok && tone.Tone == "formal"
		}},
		{"saved tone", composeInput{Tone: "pirate"}, func(r *tg.MessagesComposeMessageWithAIRequest) bool {
			tone, ok := r.Tone.(*tg.InputAiComposeToneID)
			return ok && tone.ID == 7 && tone.AccessHash == 8
		}},
		{"instructions", composeInput{Instructions: "shorter"}, func(r *tg.MessagesComposeMessageWithAIRequest) bool {
			tone, ok := r.Tone.(*tg.InputAiComposeToneSingleUse)
			return ok && tone.CustomPrompt == "shorter"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps, fake := newFakeDeps(t, handler)
			tt.input.Text = "good"
			wantText(t, handleCompose(ctx, deps, tt.input), "better")
			if req := requestOf[tg.MessagesComposeMessageWithAIRequest](t, fake); !tt.check(req) {
				t.Errorf("unexpected request: %+v", req)
			}
		})
	}

	deps, _ := newFakeDeps(t, handler)
	wantError(t, handleCompose(ctx, deps, composeInput{Text: "good", Tone: "sad"}), "available: Formal, Pirate")
	wantError(t, handleCompose(ctx, deps, composeInput{Text: "good"}), "nothing to do")
	wantError(t, handleCompose(ctx, deps, composeInput{Text: "good", Tone: "formal", Instructions: "shorter"}), "cannot be combined")
}

func TestRichFormat(t *testing.T) {
	deps, fake := newFakeDeps(t, func(request bin.Encoder) bin.Encoder { return &tg.Updates{} }, config.PermSend)
	text := "# Title\n\nHello [Ana](tg://user?id=100) and [Ana](tg://user?id=100)\n\n| a | b |\n|---|---|\n| 1 | 2 |"
	wantText(t, handleSend(ctx, deps, sendInput{Chat: channelChat.ref, Text: text, Format: "rich"}), "Message sent")

	req := requestOf[tg.MessagesSendMessageRequest](t, fake)
	message, ok := req.RichMessage.(*tg.InputRichMessage)
	if !ok || req.Message != "" || len(message.Blocks) != 3 {
		t.Fatalf("unexpected request: %+v", req)
	}
	if len(message.Users) != 1 || message.Users[0].(*tg.InputUser).AccessHash != 1 {
		t.Errorf("mentioned users = %+v", message.Users)
	}
	wantError(t, handleSend(ctx, deps, sendInput{Chat: channelChat.ref, Text: text, Format: "rich", File: "/tmp/a.jpg"}), "captions cannot use the rich format")

	deps, _ = newFakeDeps(t, func(bin.Encoder) bin.Encoder { return failure("RICH_MESSAGE_UNSUPPORTED") }, config.PermSend)
	wantError(t, handleSend(ctx, deps, sendInput{Chat: channelChat.ref, Text: text, Format: "rich"}), "Telegram Premium is required")
}
