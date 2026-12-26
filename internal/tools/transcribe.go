package tools

import (
	"context"
	"fmt"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type transcribeInput struct {
	Chat      string `json:"chat" jsonschema:"Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	MessageID int    `json:"message_id" jsonschema:"ID of the voice or video message"`
}

func registerTranscribe(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_transcribe",
		Description: "Transcribe a voice or video message in a whitelisted chat with Telegram's speech recognition. Without Telegram Premium, Telegram allows only a few free transcriptions or none at all.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false, // Uses up the free quota.
			DestructiveHint: ptrBool(false),
			IdempotentHint:  true,
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input transcribeInput) (*mcp.CallToolResult, any, error) {
		return handleTranscribe(ctx, deps, input), nil, nil
	})
}

func handleTranscribe(ctx context.Context, deps *Deps, input transcribeInput) *mcp.CallToolResult {
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermRead)
	if denied != nil {
		return denied
	}
	if err := checkMessages(ctx, deps, chat, input.MessageID); err != nil {
		return apiError("transcribe", err)
	}

	result, err := deps.API.MessagesTranscribeAudio(ctx, &tg.MessagesTranscribeAudioRequest{
		Peer:  chat.peer.InputPeer(),
		MsgID: input.MessageID,
	})
	if err != nil {
		return apiError("transcribe", err)
	}

	text := result.Text
	if result.Pending {
		text = joinNonEmpty("\n\n", text, "[Transcription in progress, call again in a few seconds for the full text]")
	} else if text == "" {
		text = "[no speech recognized]"
	}
	if remaining, ok := result.GetTrialRemainsNum(); ok {
		text += fmt.Sprintf("\n\n[%d free transcriptions left]", remaining)
	}
	return textResult(text)
}
