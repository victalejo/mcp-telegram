package tools

import (
	"strings"
	"testing"
	"time"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func TestHandleSearchGlobal_FiltersAndPages(t *testing.T) {
	outsider := &tg.PeerUser{UserID: 999}
	users := []tg.UserClass{
		&tg.User{ID: 100, AccessHash: 1, FirstName: "Ana"},
		&tg.User{ID: 999, AccessHash: 9, FirstName: "Secret"},
	}
	for _, user := range users {
		user.(*tg.User).SetAccessHash(user.(*tg.User).AccessHash)
	}
	page := func(rate int, messages ...tg.MessageClass) *tg.MessagesMessagesSlice {
		slice := &tg.MessagesMessagesSlice{Count: 500, Messages: messages, Users: users}
		slice.SetNextRate(rate)
		return slice
	}

	calls := 0
	deps, fake := newFakeDeps(t, func(bin.Encoder) bin.Encoder {
		calls++
		switch calls {
		case 1: // Only results outside the whitelist: another page is needed.
			return page(77, &tg.Message{ID: 50, PeerID: outsider, Message: "private"})
		case 2:
			return page(66, &tg.Message{ID: 40, PeerID: userChat.peer, Message: "allowed"})
		default:
			return &tg.MessagesMessages{}
		}
	}, config.PermRead)

	offsets := map[int]int{}
	inner := fake.handler
	fake.handler = func(request bin.Encoder) bin.Encoder {
		offsets[calls] = request.(*tg.MessagesSearchGlobalRequest).OffsetRate
		return inner(request)
	}

	result := handleSearchGlobal(ctx, deps, searchGlobalInput{Query: "x"})
	wantText(t, result, "Ana (user:100) [user] [40] Ana", "allowed")
	if text := resultText(result); strings.Contains(text, "private") || strings.Contains(text, "Secret") {
		t.Errorf("result leaks a chat outside the whitelist: %q", text)
	}
	if calls != 3 || offsets[0] != 0 || offsets[1] != 77 || offsets[2] != 66 {
		t.Errorf("calls = %d, offsets = %v", calls, offsets)
	}
}

func TestHandleSearchGlobal_StopsAfterMaxPages(t *testing.T) {
	outsider := &tg.User{ID: 999, FirstName: "Secret"}
	outsider.SetAccessHash(9)
	deps, fake := newFakeDeps(t, func(bin.Encoder) bin.Encoder {
		slice := &tg.MessagesMessagesSlice{Count: 9999, Messages: []tg.MessageClass{
			&tg.Message{ID: 50, PeerID: &tg.PeerUser{UserID: 999}, Message: "private"},
		}, Users: []tg.UserClass{outsider}}
		slice.SetNextRate(1)
		return slice
	}, config.PermRead)
	wantText(t, handleSearchGlobal(ctx, deps, searchGlobalInput{Query: "x"}), "No messages found")
	if len(fake.requests) != globalSearchMaxPages {
		t.Errorf("got %d requests, want %d", len(fake.requests), globalSearchMaxPages)
	}
}

func TestHandleTopics(t *testing.T) {
	topic := func(id int, title string) *tg.ForumTopic {
		return &tg.ForumTopic{ID: id, Title: title, Peer: channelChat.peer, FromID: userChat.peer}
	}
	busy := topic(7, "Releases")
	busy.Pinned, busy.Closed, busy.UnreadCount = true, true, 3
	deps, _ := newFakeDeps(t, func(bin.Encoder) bin.Encoder {
		return &tg.MessagesForumTopics{Count: 9, Topics: []tg.ForumTopicClass{topic(1, "General"), busy, &tg.ForumTopicDeleted{ID: 8}}}
	}, config.PermRead)
	wantText(t, handleTopics(ctx, deps, topicsInput{Chat: channelChat.ref}),
		"- [1] General\n- [7] Releases (pinned, closed) unread:3", "2 of 9 topics shown")
}

func TestHandleScheduled(t *testing.T) {
	deps, _ := newFakeDeps(t, func(bin.Encoder) bin.Encoder { return messagesIn(userChat.peer, 3) }, config.PermRead)
	wantText(t, handleScheduled(ctx, deps, scheduledInput{Chat: userChat.ref}), "[3]", "text 3")

	deps, _ = newFakeDeps(t, func(bin.Encoder) bin.Encoder { return &tg.MessagesMessages{} }, config.PermRead)
	wantText(t, handleScheduled(ctx, deps, scheduledInput{Chat: userChat.ref}), "No scheduled messages.")
}

func TestHandleMembers_Channel(t *testing.T) {
	admin := &tg.ChannelParticipantAdmin{UserID: 2}
	admin.SetRank("QA")
	deps, fake := newFakeDeps(t, func(bin.Encoder) bin.Encoder {
		return &tg.ChannelsChannelParticipants{
			Count:        10,
			Participants: []tg.ChannelParticipantClass{&tg.ChannelParticipantCreator{UserID: 1}, admin, &tg.ChannelParticipant{UserID: 3}},
			Users:        []tg.UserClass{&tg.User{ID: 1, FirstName: "Ana"}, &tg.User{ID: 2, FirstName: "Leo"}},
		}
	}, config.PermRead)
	wantText(t, handleMembers(ctx, deps, membersInput{Chat: channelChat.ref, Query: "a", Offset: 2, Limit: 3}),
		"- Ana (user:1) [owner]\n- Leo (user:2) [admin] tag:QA\n- User 3 (user:3)", "use offset=5")
	if req := requestOf[tg.ChannelsGetParticipantsRequest](t, fake); req.Filter.(*tg.ChannelParticipantsSearch).Q != "a" || req.Offset != 2 || req.Limit != 3 {
		t.Errorf("unexpected request: %+v", req)
	}
}

func TestHandleMembers_IgnoresInflatedCount(t *testing.T) {
	deps, _ := newFakeDeps(t, func(bin.Encoder) bin.Encoder {
		return &tg.ChannelsChannelParticipants{
			Count:        3,
			Participants: []tg.ChannelParticipantClass{&tg.ChannelParticipantCreator{UserID: 1}},
			Users:        []tg.UserClass{&tg.User{ID: 1, FirstName: "Ana"}},
		}
	}, config.PermRead)
	result := handleMembers(ctx, deps, membersInput{Chat: channelChat.ref, Query: "ana"})
	if got, want := resultText(result), "- Ana (user:1) [owner]"; got != want {
		t.Errorf("result = %q, want %q", got, want)
	}
}

func TestHandleMembers_Group(t *testing.T) {
	handler := func(bin.Encoder) bin.Encoder {
		return &tg.MessagesChatFull{
			FullChat: &tg.ChatFull{
				ID: 300,
				Participants: &tg.ChatParticipants{ChatID: 300, Participants: []tg.ChatParticipantClass{
					&tg.ChatParticipantCreator{UserID: 1}, &tg.ChatParticipant{UserID: 2}, &tg.ChatParticipant{UserID: 3},
				}},
			},
			Users: []tg.UserClass{&tg.User{ID: 1, FirstName: "Ana"}, &tg.User{ID: 2, FirstName: "Leo"}, &tg.User{ID: 3, FirstName: "Mia"}},
		}
	}
	tests := []struct {
		name  string
		input membersInput
		want  string
	}{
		{"page", membersInput{Offset: 1, Limit: 1}, "- Leo (user:2)\n\n[1 of 3 members shown, use offset=2 to load more]"},
		{"admins", membersInput{Admins: true}, "- Ana (user:1) [owner]"},
		{"query", membersInput{Query: "MI"}, "- Mia (user:3)"},
		{"offset past the end", membersInput{Offset: 9}, "No members found."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps, _ := newFakeDeps(t, handler, config.PermRead)
			tt.input.Chat = groupChat.ref
			result := handleMembers(ctx, deps, tt.input)
			if got := resultText(result); got != tt.want {
				t.Errorf("result = %q, want %q", got, tt.want)
			}
		})
	}

	deps, _ := newFakeDeps(t, handler, config.PermRead)
	wantError(t, handleMembers(ctx, deps, membersInput{Chat: userChat.ref}), "private chat")
}

func TestHandleSearchGlobal_ByKind(t *testing.T) {
	deps, fake := newFakeDeps(t, func(bin.Encoder) bin.Encoder { return &tg.MessagesMessages{} }, config.PermRead)
	wantText(t, handleSearchGlobal(ctx, deps, searchGlobalInput{Kind: "document", In: "private"}), "No messages found matching kind document")
	request := requestOf[tg.MessagesSearchGlobalRequest](t, fake)
	if _, ok := request.Filter.(*tg.InputMessagesFilterDocument); !ok || !request.UsersOnly || request.GroupsOnly || request.BroadcastsOnly {
		t.Errorf("request = %+v, want documents in private chats", request)
	}

	sent := len(fake.requests)
	wantError(t, handleSearchGlobal(ctx, deps, searchGlobalInput{In: "private"}), "query is required")
	wantError(t, handleSearchGlobal(ctx, deps, searchGlobalInput{Kind: "pdf"}), "unknown kind")
	wantError(t, handleSearchGlobal(ctx, deps, searchGlobalInput{Kind: "photo", In: "everywhere"}), "unknown value")
	if len(fake.requests) != sent {
		t.Errorf("invalid searches reached Telegram")
	}
}

func TestHandleSearch_ByKind(t *testing.T) {
	deps, fake := newFakeDeps(t, func(bin.Encoder) bin.Encoder { return &tg.MessagesMessages{} }, config.PermRead)
	wantText(t, handleSearch(ctx, deps, searchInput{Chat: "user:100", Kind: "voice"}), "No messages found matching kind voice")
	if request := requestOf[tg.MessagesSearchRequest](t, fake); request.Filter.TypeID() != tg.InputMessagesFilterRoundVoiceTypeID || request.Q != "" {
		t.Errorf("request = %+v, want voice messages without a text", request)
	}
}

func TestHandleDialogs_LastMessageDate(t *testing.T) {
	last := time.Date(2026, 12, 26, 17, 9, 0, 0, time.Local)
	user := &tg.User{ID: 100, FirstName: "Ana"}
	user.SetAccessHash(1)
	deps, _ := newFakeDeps(t, func(bin.Encoder) bin.Encoder {
		return &tg.MessagesDialogs{
			Dialogs:  []tg.DialogClass{&tg.Dialog{Peer: userChat.peer, TopMessage: 5, UnreadCount: 2}},
			Messages: []tg.MessageClass{&tg.Message{ID: 5, PeerID: userChat.peer, Date: int(last.Unix())}},
			Users:    []tg.UserClass{user},
		}
	}, config.PermRead)
	deps.Limits.MaxDialogsPerRequest = 10
	wantText(t, handleDialogs(ctx, deps, dialogsInput{}), "- Ana (user:100) [user] unread:2 last:2026-12-26 17:09")
}
