package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type voteInput struct {
	Chat      string `json:"chat" jsonschema:"Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	MessageID int    `json:"message_id" jsonschema:"ID of the message with the poll"`
	Options   string `json:"options,omitempty" jsonschema:"Comma-separated option numbers as shown by tg_history (e.g. 1 or 1,3). Leave empty to retract your vote"`
}

func registerVote(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_vote",
		Description: "Vote in a poll, or retract your vote, in a whitelisted chat. Votes in public polls are visible to others. Requires 'vote' permission.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: ptrBool(true),
			IdempotentHint:  true,
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input voteInput) (*mcp.CallToolResult, any, error) {
		return handleVote(ctx, deps, input), nil, nil
	})
}

func handleVote(ctx context.Context, deps *Deps, input voteInput) *mcp.CallToolResult {
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermVote)
	if denied != nil {
		return denied
	}
	msg, _, err := fetchMessage(ctx, deps, chat, input.MessageID)
	if err != nil {
		return apiError("load the poll", err)
	}
	media, ok := msg.Media.(*tg.MessageMediaPoll)
	if !ok {
		return toolError(fmt.Sprintf("message %d is not a poll", input.MessageID))
	}

	answers := pollAnswers(media.Poll)
	var options [][]byte
	var chosen []string
	if strings.TrimSpace(input.Options) != "" {
		numbers, err := parseMessageIDs(input.Options)
		if err != nil {
			return toolError(fmt.Sprintf("invalid options: %v", err))
		}
		for _, number := range numbers {
			if number > len(answers) {
				return toolError(fmt.Sprintf("invalid options: the poll has %d options, got %d", len(answers), number))
			}
			answer := answers[number-1]
			options = append(options, answer.Option)
			chosen = append(chosen, answer.Text.Text)
		}
	}

	_, err = deps.API.MessagesSendVote(ctx, &tg.MessagesSendVoteRequest{
		Peer:    chat.peer.InputPeer(),
		MsgID:   input.MessageID,
		Options: options,
	})
	if err != nil {
		return apiError("vote", err)
	}
	if len(options) == 0 {
		return textResult(fmt.Sprintf("Retracted the vote in %q", media.Poll.Question.Text))
	}
	return textResult(fmt.Sprintf("Voted for %s in %q", strings.Join(chosen, ", "), media.Poll.Question.Text))
}
