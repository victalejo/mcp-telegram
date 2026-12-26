package tools

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/message/peer"
	"github.com/gotd/td/tg"
)

const messageTimeFormat = "2006-01-02 15:04"

// renderMessage formats a message, including service messages, as one entry of
// a message list: "[id] sender (time): text".
func renderMessage(ctx context.Context, deps *Deps, dl *downloader.Downloader, msg tg.NotEmptyMessage, entities peer.Entities) string {
	dialogPeer := displayPeer(msg.GetPeerID())
	var from, text string
	switch m := msg.(type) {
	case *tg.Message:
		from = resolveFromName(m, dialogPeer, entities)
		text = messageText(ctx, deps, dl, m, dialogPeer)
	case *tg.MessageService:
		from = resolveFromName(&tg.Message{FromID: m.FromID, Out: m.Out}, dialogPeer, entities)
		text = formatService(m.Action, entities)
	}

	ts := time.Unix(int64(msg.GetDate()), 0).In(time.Local).Format(messageTimeFormat)
	return fmt.Sprintf("[%d] %s (%s): %s", msg.GetID(), from, ts, text)
}

// messageText returns the text of a message followed by its media description.
func messageText(ctx context.Context, deps *Deps, dl *downloader.Downloader, msg *tg.Message, dialogPeer tg.InputPeerClass) string {
	text := plainMessageText(msg)
	if text == "" {
		return formatMedia(ctx, deps, dl, msg, dialogPeer)
	}
	if msg.Media != nil {
		text += " " + formatMedia(ctx, deps, dl, msg, dialogPeer)
	}
	return text
}

// plainMessageText returns the textual content of a message without its media.
func plainMessageText(msg *tg.Message) string {
	rich, ok := msg.GetRichMessage()
	if !ok {
		return msg.Message
	}
	text := richMessageText(rich)
	if rich.Part {
		text = joinNonEmpty("\n", text, "[truncated, use tg_message to read the rest]")
	}
	return text
}

func formatPoll(media *tg.MessageMediaPoll) string {
	poll := media.Poll
	if poll.Question.Text == "" {
		return "[poll]"
	}

	voters := make(map[string]tg.PollAnswerVoters, len(media.Results.Results))
	for _, result := range media.Results.Results {
		voters[string(result.Option)] = result
	}

	kind := "poll"
	if poll.Quiz {
		kind = "quiz"
	}
	var traits []string
	if poll.MultipleChoice {
		traits = append(traits, "multiple choice")
	}
	if poll.Closed {
		traits = append(traits, "closed")
	}
	if len(traits) > 0 {
		kind += " (" + strings.Join(traits, ", ") + ")"
	}

	parts := []string{kind + ": " + poll.Question.Text}
	for i, answer := range pollAnswers(poll) {
		option := fmt.Sprintf("%d) %s", i+1, answer.Text.Text)
		if result, ok := voters[string(answer.Option)]; ok {
			var notes []string
			if votes, ok := result.GetVoters(); ok {
				notes = append(notes, fmt.Sprintf("%d votes", votes))
			}
			if result.Chosen {
				notes = append(notes, "your vote")
			}
			if result.Correct {
				notes = append(notes, "correct")
			}
			if len(notes) > 0 {
				option += " (" + strings.Join(notes, ", ") + ")"
			}
		}
		parts = append(parts, option)
	}
	return "[" + strings.Join(parts, " | ") + "]"
}

// pollAnswers returns the votable answers in the order they are numbered in
// tool output.
func pollAnswers(poll tg.Poll) []*tg.PollAnswer {
	answers := make([]*tg.PollAnswer, 0, len(poll.Answers))
	for _, class := range poll.Answers {
		if answer, ok := class.(*tg.PollAnswer); ok {
			answers = append(answers, answer)
		}
	}
	return answers
}

func formatChecklist(media *tg.MessageMediaToDo) string {
	done := make(map[int]bool, len(media.Completions))
	for _, completion := range media.Completions {
		done[completion.ID] = true
	}

	parts := []string{joinNonEmpty(": ", "checklist", media.Todo.Title.Text)}
	for _, item := range media.Todo.List {
		parts = append(parts, checkmark(done[item.ID])+" "+item.Title.Text)
	}
	return "[" + strings.Join(parts, " | ") + "]"
}

func formatStory(media *tg.MessageMediaStory) string {
	if story, ok := media.Story.(*tg.StoryItem); ok && story.Caption != "" {
		return "[story: " + story.Caption + "]"
	}
	return "[story]"
}

func isAnimation(doc *tg.Document) bool {
	for _, attr := range doc.Attributes {
		if _, ok := attr.(*tg.DocumentAttributeAnimated); ok {
			return true
		}
	}
	return false
}

// stickerEmoji reports whether the document is a sticker and returns the emoji
// it stands for.
func stickerEmoji(doc *tg.Document) (string, bool) {
	for _, attr := range doc.Attributes {
		if sticker, ok := attr.(*tg.DocumentAttributeSticker); ok {
			return sticker.Alt, true
		}
	}
	return "", false
}

// formatService describes a service message such as a join, a pin or a call.
func formatService(action tg.MessageActionClass, entities peer.Entities) string {
	return "[service: " + serviceText(action, entities) + "]"
}

func serviceText(action tg.MessageActionClass, entities peer.Entities) string {
	switch a := action.(type) {
	case nil:
		return "unknown"
	case *tg.MessageActionCustomAction:
		return a.Message
	case *tg.MessageActionChatCreate:
		return fmt.Sprintf("created the group %q", a.Title)
	case *tg.MessageActionChannelCreate:
		return fmt.Sprintf("created the channel %q", a.Title)
	case *tg.MessageActionChatEditTitle:
		return fmt.Sprintf("changed the title to %q", a.Title)
	case *tg.MessageActionChatAddUser:
		return "added " + userNames(a.Users, entities)
	case *tg.MessageActionChatDeleteUser:
		return "removed " + userNames([]int64{a.UserID}, entities)
	case *tg.MessageActionPinMessage:
		return "pinned a message"
	case *tg.MessageActionTopicCreate:
		return fmt.Sprintf("created the topic %q", a.Title)
	case *tg.MessageActionPhoneCall:
		kind := "voice call"
		if a.Video {
			kind = "video call"
		}
		if _, missed := a.Reason.(*tg.PhoneCallDiscardReasonMissed); missed {
			return "missed " + kind
		}
		if duration, ok := a.GetDuration(); ok {
			return fmt.Sprintf("%s, %s", kind, time.Duration(duration)*time.Second)
		}
		return kind
	default:
		return humanizeAction(action.TypeName())
	}
}

// humanizeAction turns a TL constructor name such as
// "messageActionChatJoinedByLink" into "chat joined by link".
func humanizeAction(name string) string {
	var sb strings.Builder
	for i, r := range strings.TrimPrefix(name, "messageAction") {
		if i > 0 && unicode.IsUpper(r) {
			sb.WriteByte(' ')
		}
		sb.WriteRune(unicode.ToLower(r))
	}
	return sb.String()
}

func userNames(ids []int64, entities peer.Entities) string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, userName(id, entities))
	}
	return strings.Join(names, ", ")
}

func userName(id int64, entities peer.Entities) string {
	user, ok := entities.User(id)
	if !ok {
		return fmt.Sprintf("user:%d", id)
	}
	return joinNonEmpty(" ", user.FirstName, user.LastName)
}
