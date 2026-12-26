package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/message/peer"
	"github.com/gotd/td/tg"
)

func plain(s string) tg.RichTextClass { return &tg.TextPlain{Text: s} }

func newRichMessage(part bool, blocks ...tg.PageBlockClass) *tg.Message {
	msg := &tg.Message{ID: 1}
	msg.SetRichMessage(tg.RichMessage{Part: part, Blocks: blocks})
	return msg
}

func TestMessageText_Rich(t *testing.T) {
	list := &tg.PageBlockOrderedList{Items: []tg.PageListOrderedItemClass{
		&tg.PageListOrderedItemText{Text: plain("one")},
		&tg.PageListOrderedItemText{Text: plain("two")},
	}}
	list.SetStart(3)

	tests := []struct {
		name string
		msg  *tg.Message
		want string
	}{
		{"paragraph", newRichMessage(false, &tg.PageBlockParagraph{Text: plain("hello")}), "hello"},
		{"truncated", newRichMessage(true, &tg.PageBlockParagraph{Text: plain("hello")}), "hello\n[truncated, use tg_message to read the rest]"},
		{"heading", newRichMessage(false, &tg.PageBlockHeading2{Text: plain("Title")}), "## Title"},
		{
			"nested inline styles",
			newRichMessage(false, &tg.PageBlockParagraph{Text: &tg.TextConcat{Texts: []tg.RichTextClass{
				&tg.TextBold{Text: &tg.TextItalic{Text: plain("see ")}},
				&tg.TextURL{Text: plain("docs"), URL: "https://example.com"},
			}}}),
			"see [docs](https://example.com)",
		},
		{
			"checklist",
			newRichMessage(false, &tg.PageBlockList{Items: []tg.PageListItemClass{
				&tg.PageListItemText{Checkbox: true, Checked: true, Text: plain("done")},
				&tg.PageListItemText{Checkbox: true, Text: plain("pending")},
			}}),
			"- [x] done\n- [ ] pending",
		},
		{"ordered list with start", newRichMessage(false, list), "3. one\n4. two"},
		{
			"table",
			newRichMessage(false, &tg.PageBlockTable{Title: &tg.TextEmpty{}, Rows: []tg.PageTableRow{
				{Cells: []tg.PageTableCell{{Text: plain("a")}, {Text: plain("b")}}},
				{Cells: []tg.PageTableCell{{Text: plain("1")}, {}}},
			}}),
			"| a | b |\n| 1 |  |",
		},
		{
			"quote with blocks",
			newRichMessage(false, &tg.PageBlockBlockquoteBlocks{Blocks: []tg.PageBlockClass{
				&tg.PageBlockParagraph{Text: plain("a")},
				&tg.PageBlockParagraph{Text: plain("b")},
			}}),
			"> a\n> b",
		},
		{"photo", newRichMessage(false, &tg.PageBlockPhoto{Caption: tg.PageCaption{Text: plain("cat")}}), "[photo] cat"},
		{"unsupported block", newRichMessage(false, &tg.PageBlockUnsupported{}), "[unsupported block]"},
		{"no blocks", newRichMessage(false), "[empty]"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := messageText(context.Background(), &Deps{}, downloader.NewDownloader(), tt.msg, &tg.InputPeerUser{UserID: 1})
			if got != tt.want {
				t.Errorf("messageText() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatMedia_Content(t *testing.T) {
	yes := tg.PollAnswerVoters{Option: []byte{0}, Chosen: true}
	yes.SetVoters(3)
	text := func(s string) tg.TextWithEntities { return tg.TextWithEntities{Text: s} }

	tests := []struct {
		name  string
		media tg.MessageMediaClass
		want  string
	}{
		{
			"poll",
			&tg.MessageMediaPoll{
				Poll: tg.Poll{
					Closed:   true,
					Question: text("Lunch?"),
					Answers: []tg.PollAnswerClass{
						&tg.PollAnswer{Text: text("Yes"), Option: []byte{0}},
						&tg.PollAnswer{Text: text("No"), Option: []byte{1}},
					},
				},
				Results: tg.PollResults{Results: []tg.PollAnswerVoters{yes}},
			},
			"[poll (closed): Lunch? | 1) Yes (3 votes, your vote) | 2) No]",
		},
		{
			"checklist",
			&tg.MessageMediaToDo{
				Todo:        tg.TodoList{Title: text("Trip"), List: []tg.TodoItem{{ID: 1, Title: text("Pack")}, {ID: 2, Title: text("Fly")}}},
				Completions: []tg.TodoCompletion{{ID: 1}},
			},
			"[checklist: Trip | [x] Pack | [ ] Fly]",
		},
		{"story", &tg.MessageMediaStory{Story: &tg.StoryItem{Caption: "hi"}}, "[story: hi]"},
		{"story without content", &tg.MessageMediaStory{}, "[story]"},
		{"widget", &tg.MessageMediaWidget{}, "[widget]"},
		{
			"sticker",
			&tg.MessageMediaDocument{Document: &tg.Document{Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeSticker{Alt: "👍"},
			}}},
			"[sticker 👍]",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := &tg.Message{ID: 1, Media: tt.media}
			got := formatMedia(context.Background(), &Deps{}, downloader.NewDownloader(), msg, &tg.InputPeerUser{UserID: 1})
			if got != tt.want {
				t.Errorf("formatMedia() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatService(t *testing.T) {
	entities := peer.NewEntities(map[int64]*tg.User{7: {ID: 7, FirstName: "Ana", LastName: "Ruiz"}}, nil, nil)
	call := &tg.MessageActionPhoneCall{Video: true}
	call.SetDuration(65)

	tests := []struct {
		name   string
		action tg.MessageActionClass
		want   string
	}{
		{"added users", &tg.MessageActionChatAddUser{Users: []int64{7, 8}}, "[service: added Ana Ruiz, user:8]"},
		{"title", &tg.MessageActionChatEditTitle{Title: "New"}, `[service: changed the title to "New"]`},
		{"call", call, "[service: video call, 1m5s]"},
		{"missed call", &tg.MessageActionPhoneCall{Reason: &tg.PhoneCallDiscardReasonMissed{}}, "[service: missed voice call]"},
		{"fallback", &tg.MessageActionChatJoinedByLink{}, "[service: chat joined by link]"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatService(tt.action, entities); got != tt.want {
				t.Errorf("formatService() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRenderMessage_Sender(t *testing.T) {
	entities := newEntities([]tg.UserClass{
		&tg.User{ID: 1, Self: true, FirstName: "Me"},
		&tg.User{ID: 100, FirstName: "Ana"},
	}, nil)
	withSender := &tg.Message{Out: true, PeerID: userChat.peer}
	withSender.SetFromID(&tg.PeerUser{UserID: 1})

	tests := []struct {
		name     string
		msg      tg.NotEmptyMessage
		entities peer.Entities
		want     string
	}{
		{"incoming", &tg.Message{PeerID: userChat.peer}, entities, "Ana"},
		{"outgoing", &tg.Message{Out: true, PeerID: userChat.peer}, entities, "Me"},
		{"outgoing with sender", withSender, entities, "Me"},
		{"outgoing, own account not included", &tg.Message{Out: true, PeerID: userChat.peer}, peer.Entities{}, "me"},
		{"outgoing service message", &tg.MessageService{Out: true, PeerID: userChat.peer, Action: &tg.MessageActionPinMessage{}}, entities, "Me"},
		{"saved messages", &tg.Message{PeerID: &tg.PeerUser{UserID: 1}}, entities, "Me"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderMessage(ctx, &Deps{}, nil, tt.msg, tt.entities)
			if !strings.HasPrefix(got, "[0] "+tt.want+" (") {
				t.Errorf("renderMessage() = %q, want sender %q", got, tt.want)
			}
		})
	}
}

func TestFormatMedia_Animation(t *testing.T) {
	media := &tg.MessageMediaDocument{}
	media.SetDocument(&tg.Document{Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{}, &tg.DocumentAttributeAnimated{}}})
	msg := &tg.Message{Media: media}
	if got := formatMedia(ctx, &Deps{}, nil, msg, &tg.InputPeerUser{UserID: 100}); got != "[gif]" {
		t.Errorf("formatMedia() = %q, want [gif]", got)
	}
}
