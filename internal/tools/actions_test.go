package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var ctx = context.Background()

// messageActions are the tools that act on one message by ID.
var messageActions = map[string]struct {
	perm config.Permission
	call func(deps *Deps, chat string) *mcp.CallToolResult
}{
	"edit": {config.PermEdit, func(deps *Deps, chat string) *mcp.CallToolResult {
		return handleEdit(ctx, deps, editInput{Chat: chat, MessageID: 5, Text: "new"})
	}},
	"delete": {config.PermDelete, func(deps *Deps, chat string) *mcp.CallToolResult {
		return handleDelete(ctx, deps, deleteInput{Chat: chat, MessageIDs: "5"})
	}},
	"react": {config.PermReact, func(deps *Deps, chat string) *mcp.CallToolResult {
		return handleReact(ctx, deps, reactInput{Chat: chat, MessageID: 5, Emoji: "👍"})
	}},
	"pin": {config.PermPin, func(deps *Deps, chat string) *mcp.CallToolResult {
		return handlePin(ctx, deps, pinInput{Chat: chat, MessageID: 5})
	}},
	"vote": {config.PermVote, func(deps *Deps, chat string) *mcp.CallToolResult {
		return handleVote(ctx, deps, voteInput{Chat: chat, MessageID: 5, Options: "1"})
	}},
	"transcribe": {config.PermRead, func(deps *Deps, chat string) *mcp.CallToolResult {
		return handleTranscribe(ctx, deps, transcribeInput{Chat: chat, MessageID: 5})
	}},
	"forward": {config.PermRead, func(deps *Deps, chat string) *mcp.CallToolResult {
		return handleForward(ctx, deps, forwardInput{FromChat: chat, ToChat: chat, MessageIDs: "5"})
	}},
	"message": {config.PermRead, func(deps *Deps, chat string) *mcp.CallToolResult {
		return handleMessage(ctx, deps, messageInput{Chat: chat, MessageID: 5})
	}},
	"summarize": {config.PermRead, func(deps *Deps, chat string) *mcp.CallToolResult {
		return handleSummarize(ctx, deps, summarizeInput{Chat: chat, MessageID: 5})
	}},
	"translate": {config.PermRead, func(deps *Deps, chat string) *mcp.CallToolResult {
		return handleTranslate(ctx, deps, translateInput{Chat: chat, MessageIDs: "5", Language: "es"})
	}},
}

func TestMessageActions_RequireOwnPermission(t *testing.T) {
	all := []config.Permission{
		config.PermRead, config.PermSend, config.PermDraft, config.PermMarkRead, config.PermEdit,
		config.PermDelete, config.PermReact, config.PermPin, config.PermVote,
	}
	for name, action := range messageActions {
		t.Run(name, func(t *testing.T) {
			var others []config.Permission
			for _, perm := range all {
				if perm != action.perm {
					others = append(others, perm)
				}
			}
			deps, fake := newFakeDeps(t, nil, others...)
			wantError(t, action.call(deps, userChat.ref), "does not have '"+string(action.perm)+"' permission")
			if len(fake.requests) > 0 {
				t.Errorf("a denied call reached Telegram: %T", fake.requests[0])
			}
		})
	}
}

// Private chats and basic groups share one ID sequence, so a message of a chat
// outside the whitelist can be addressed by ID through a whitelisted one.
func TestMessageActions_RejectMessagesOfOtherChats(t *testing.T) {
	for name, action := range messageActions {
		for _, chat := range []chatFixture{userChat, groupChat} {
			t.Run(name+" "+chat.ref, func(t *testing.T) {
				deps, fake := newFakeDeps(t, func(request bin.Encoder) bin.Encoder {
					if _, ok := request.(*tg.MessagesGetMessagesRequest); ok {
						return messagesIn(&tg.PeerUser{UserID: 999}, 5)
					}
					return nil
				}, action.perm, config.PermSend) // forwarding also needs a destination

				result := action.call(deps, chat.ref)
				wantError(t, result, "message 5 not found in "+chat.ref)
				if strings.Contains(resultText(result), "999") {
					t.Errorf("the error reveals the other chat: %q", resultText(result))
				}
				if len(fake.requests) != 1 {
					t.Errorf("got %d requests, want only the lookup", len(fake.requests))
				}
			})
		}
	}
}

func TestHandleEdit(t *testing.T) {
	deps, fake := newFakeDeps(t, func(request bin.Encoder) bin.Encoder {
		if _, ok := request.(*tg.MessagesGetMessagesRequest); ok {
			return messagesIn(userChat.peer, 5)
		}
		return &tg.Updates{}
	}, config.PermEdit)

	wantText(t, handleEdit(ctx, deps, editInput{Chat: userChat.ref, MessageID: 5, Text: "**bold** text", Format: "markdown"}), "Edited message 5")
	req := requestOf[tg.MessagesEditMessageRequest](t, fake)
	if req.ID != 5 || req.Message != "bold text" || len(req.Entities) != 1 {
		t.Errorf("unexpected request: %+v", req)
	}
	wantError(t, handleEdit(ctx, deps, editInput{Chat: userChat.ref, MessageID: 5}), "text is required")
}

func TestHandleDelete_PrivateChat(t *testing.T) {
	for _, forEveryone := range []bool{false, true} {
		deps, fake := newFakeDeps(t, func(request bin.Encoder) bin.Encoder {
			if _, ok := request.(*tg.MessagesGetMessagesRequest); ok {
				return messagesIn(userChat.peer, 5, 6)
			}
			return &tg.MessagesAffectedMessages{PtsCount: 2}
		}, config.PermDelete)

		wantText(t, handleDelete(ctx, deps, deleteInput{Chat: userChat.ref, MessageIDs: "5,6", ForEveryone: forEveryone}), "Deleted 2 of 2")
		if req := requestOf[tg.MessagesDeleteMessagesRequest](t, fake); req.Revoke != forEveryone || len(req.ID) != 2 {
			t.Errorf("unexpected request: %+v", req)
		}
	}
}

func TestHandleDelete_Channel(t *testing.T) {
	deps, fake := newFakeDeps(t, func(bin.Encoder) bin.Encoder { return &tg.MessagesAffectedMessages{PtsCount: 1} }, config.PermDelete)
	wantText(t, handleDelete(ctx, deps, deleteInput{Chat: channelChat.ref, MessageIDs: "5"}), "Deleted 1 of 1")
	if req := requestOf[tg.ChannelsDeleteMessagesRequest](t, fake); req == nil || req.Channel.(*tg.InputChannel).ChannelID != 200 {
		t.Errorf("unexpected request: %+v", req)
	}
	if requestOf[tg.MessagesDeleteMessagesRequest](t, fake) != nil {
		t.Error("channel messages must not be deleted with the method that ignores the chat")
	}
}

func TestHandleDelete_Scheduled(t *testing.T) {
	deps, fake := newFakeDeps(t, func(bin.Encoder) bin.Encoder { return &tg.Updates{} }, config.PermDelete)
	wantText(t, handleDelete(ctx, deps, deleteInput{Chat: userChat.ref, MessageIDs: "5", Scheduled: true}), "Cancelled 1 scheduled")
	if len(fake.requests) != 1 || requestOf[tg.MessagesDeleteScheduledMessagesRequest](t, fake) == nil {
		t.Errorf("unexpected requests: %v", fake.requests)
	}
}

func TestHandleReact(t *testing.T) {
	for _, emoji := range []string{"👍", ""} {
		deps, fake := newFakeDeps(t, func(bin.Encoder) bin.Encoder { return &tg.Updates{} }, config.PermReact)
		wantText(t, handleReact(ctx, deps, reactInput{Chat: channelChat.ref, MessageID: 5, Emoji: emoji}), "message 5")
		req := requestOf[tg.MessagesSendReactionRequest](t, fake)
		if _, set := req.GetReaction(); set != (emoji != "") {
			t.Errorf("emoji %q: reaction set = %v", emoji, set)
		}
	}
}

func TestHandlePin(t *testing.T) {
	tests := []struct {
		name    string
		chat    chatFixture
		input   pinInput
		oneside bool
	}{
		{"private chat, own side by default", userChat, pinInput{}, true},
		{"private chat, both sides", userChat, pinInput{ForEveryone: true}, false},
		{"channel", channelChat, pinInput{Unpin: true, Notify: true}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps, fake := newFakeDeps(t, func(request bin.Encoder) bin.Encoder {
				if _, ok := request.(*tg.MessagesGetMessagesRequest); ok {
					return messagesIn(tt.chat.peer, 5)
				}
				return &tg.Updates{}
			}, config.PermPin)
			tt.input.Chat, tt.input.MessageID = tt.chat.ref, 5
			wantText(t, handlePin(ctx, deps, tt.input), "message 5")
			req := requestOf[tg.MessagesUpdatePinnedMessageRequest](t, fake)
			if req.PmOneside != tt.oneside || req.Unpin != tt.input.Unpin || req.Silent == tt.input.Notify {
				t.Errorf("unexpected request: %+v", req)
			}
		})
	}
}

func TestHandleVote(t *testing.T) {
	poll := &tg.MessageMediaPoll{Poll: tg.Poll{
		Question: tg.TextWithEntities{Text: "Lunch?"},
		Answers: []tg.PollAnswerClass{
			&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Pizza"}, Option: []byte{10}},
			&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Sushi"}, Option: []byte{20}},
		},
	}}
	handler := func(request bin.Encoder) bin.Encoder {
		if _, ok := request.(*tg.ChannelsGetMessagesRequest); ok {
			return &tg.MessagesMessages{Messages: []tg.MessageClass{&tg.Message{ID: 5, PeerID: channelChat.peer, Media: poll}}}
		}
		return &tg.Updates{}
	}

	deps, fake := newFakeDeps(t, handler, config.PermVote)
	wantText(t, handleVote(ctx, deps, voteInput{Chat: channelChat.ref, MessageID: 5, Options: "2"}), `Voted for Sushi in "Lunch?"`)
	if req := requestOf[tg.MessagesSendVoteRequest](t, fake); len(req.Options) != 1 || req.Options[0][0] != 20 {
		t.Errorf("unexpected options: %v", req.Options)
	}

	deps, _ = newFakeDeps(t, handler, config.PermVote)
	wantText(t, handleVote(ctx, deps, voteInput{Chat: channelChat.ref, MessageID: 5}), "Retracted the vote")

	deps, fake = newFakeDeps(t, handler, config.PermVote)
	wantError(t, handleVote(ctx, deps, voteInput{Chat: channelChat.ref, MessageID: 5, Options: "3"}), "the poll has 2 options")
	if requestOf[tg.MessagesSendVoteRequest](t, fake) != nil {
		t.Error("an invalid option must not be sent")
	}

	deps, _ = newFakeDeps(t, func(bin.Encoder) bin.Encoder { return messagesIn(channelChat.peer, 5) }, config.PermVote)
	wantError(t, handleVote(ctx, deps, voteInput{Chat: channelChat.ref, MessageID: 5, Options: "1"}), "is not a poll")
}

func TestHandleTranscribe(t *testing.T) {
	done := &tg.MessagesTranscribedAudio{Text: "hello"}
	done.SetTrialRemainsNum(1)
	tests := []struct {
		name     string
		response bin.Encoder
		want     string
	}{
		{"done", done, "hello\n\n[1 free transcriptions left]"},
		{"pending", &tg.MessagesTranscribedAudio{Pending: true, Text: "hel"}, "hel\n\n[Transcription in progress"},
		{"silence", &tg.MessagesTranscribedAudio{}, "[no speech recognized]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps, _ := newFakeDeps(t, func(bin.Encoder) bin.Encoder { return tt.response }, config.PermRead)
			wantText(t, handleTranscribe(ctx, deps, transcribeInput{Chat: channelChat.ref, MessageID: 5}), tt.want)
		})
	}

	deps, _ := newFakeDeps(t, func(bin.Encoder) bin.Encoder { return failure("PREMIUM_ACCOUNT_REQUIRED") }, config.PermRead)
	wantError(t, handleTranscribe(ctx, deps, transcribeInput{Chat: channelChat.ref, MessageID: 5}), "Telegram Premium is required")
}
