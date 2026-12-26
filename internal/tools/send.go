package tools

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxAlbumSize = 10

	// generalTopicID is the forum topic that is addressed like a regular chat.
	generalTopicID = 1

	// minScheduleDelay is how far ahead a message has to be scheduled: with less
	// than 10 seconds left, Telegram sends it right away.
	minScheduleDelay = 15 * time.Second
)

type sendInput struct {
	Chat       string   `json:"chat" jsonschema:"required,Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	Text       string   `json:"text,omitempty" jsonschema:"Message text to send, or the caption when sending files"`
	Format     string   `json:"format,omitempty" jsonschema:"How to interpret text: plain (default), markdown, html, or rich (Markdown with headings, lists, tables and formulas; may require Telegram Premium)"`
	File       string   `json:"file,omitempty" jsonschema:"Absolute path to a file to send"`
	Files      []string `json:"files,omitempty" jsonschema:"Absolute paths of 2 to 10 files to send together as an album. Photos and videos can be mixed; documents and audio cannot be mixed with other types"`
	ReplyTo    string   `json:"reply_to,omitempty" jsonschema:"Message ID to reply to"`
	Topic      int      `json:"topic,omitempty" jsonschema:"Forum topic ID to send to (see tg_topics)"`
	ScheduleAt string   `json:"schedule_at,omitempty" jsonschema:"Send later, at this local time (format: 2006-01-02 15:04)"`
	Silent     bool     `json:"silent,omitempty" jsonschema:"Send without a notification sound"`
}

// outgoing holds the delivery options shared by text, file and album messages.
type outgoing struct {
	chat         chatTarget
	content      messageContent
	replyTo      tg.InputReplyToClass
	scheduleDate int
	silent       bool
}

func registerSend(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "tg_send",
		Description: "Send a message, a file or an album to a whitelisted chat. Supports formatting, replies, forum topics and scheduling.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: ptrBool(true),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input sendInput) (*mcp.CallToolResult, any, error) {
		return handleSend(ctx, deps, input), nil, nil
	})
}

func handleSend(ctx context.Context, deps *Deps, input sendInput) *mcp.CallToolResult {
	files := input.Files
	if input.File != "" {
		files = append([]string{input.File}, files...)
	}
	if input.Text == "" && len(files) == 0 {
		return toolError("either text or file (or both) must be provided")
	}
	if len(files) > maxAlbumSize {
		return toolError(fmt.Sprintf("too many files: %d (max %d)", len(files), maxAlbumSize))
	}
	if input.Format == "rich" && len(files) > 0 {
		return toolError("captions cannot use the rich format: use markdown or html, or send the text separately")
	}
	for _, file := range files {
		if err := checkUploadPath(deps, file); err != nil {
			return toolError(err.Error())
		}
	}

	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermSend)
	if denied != nil {
		return denied
	}

	out := outgoing{chat: chat, silent: input.Silent}
	var err error
	if out.replyTo, err = replyTarget(input.ReplyTo, input.Topic); err != nil {
		return toolError(err.Error())
	}
	if out.scheduleDate, err = parseSchedule(input.ScheduleAt, time.Now()); err != nil {
		return toolError(err.Error())
	}
	if out.content, err = parseContent(ctx, deps, input.Format, input.Text); err != nil {
		return toolError(err.Error())
	}

	var subject string
	var updates tg.UpdatesClass
	switch len(files) {
	case 0:
		subject = "Message"
		updates, err = sendText(ctx, deps, out)
	case 1:
		subject = "File " + filepath.Base(files[0])
		updates, err = sendFile(ctx, deps, out, files[0])
	default:
		subject = fmt.Sprintf("Album of %d files", len(files))
		updates, err = sendAlbum(ctx, deps, out, files)
	}
	if err != nil {
		return apiError("send message", err)
	}

	result := fmt.Sprintf("%s sent to %s", subject, input.Chat)
	if out.scheduleDate != 0 {
		result = fmt.Sprintf("%s scheduled in %s for %s", subject, input.Chat, input.ScheduleAt)
	}
	if len(files) > 0 && input.Text != "" {
		result += " with caption"
	}
	if input.ReplyTo != "" {
		result += fmt.Sprintf(" (reply to %s)", input.ReplyTo)
	}
	if ids := sentMessageIDs(updates); len(ids) > 0 {
		result += " [message ID: " + strings.Join(ids, ", ") + "]"
	}
	return textResult(result)
}

func sendText(ctx context.Context, deps *Deps, out outgoing) (tg.UpdatesClass, error) {
	return deps.API.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
		Peer:         out.chat.peer.InputPeer(),
		Message:      out.content.Text,
		Entities:     out.content.Entities,
		RichMessage:  out.content.Rich,
		RandomID:     rand.Int64(),
		ReplyTo:      out.replyTo,
		ScheduleDate: out.scheduleDate,
		Silent:       out.silent,
	})
}

func sendFile(ctx context.Context, deps *Deps, out outgoing, path string) (tg.UpdatesClass, error) {
	media, err := uploadFile(ctx, deps, path)
	if err != nil {
		return nil, err
	}
	return deps.API.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
		Peer:         out.chat.peer.InputPeer(),
		Media:        media,
		Message:      out.content.Text,
		Entities:     out.content.Entities,
		RandomID:     rand.Int64(),
		ReplyTo:      out.replyTo,
		ScheduleDate: out.scheduleDate,
		Silent:       out.silent,
	})
}

func sendAlbum(ctx context.Context, deps *Deps, out outgoing, paths []string) (tg.UpdatesClass, error) {
	album := make([]tg.InputSingleMedia, 0, len(paths))
	for i, path := range paths {
		uploaded, err := uploadFile(ctx, deps, path)
		if err != nil {
			return nil, err
		}
		// Albums only accept media that is already stored on the server.
		stored, err := deps.API.MessagesUploadMedia(ctx, &tg.MessagesUploadMediaRequest{
			Peer:  out.chat.peer.InputPeer(),
			Media: uploaded,
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		media, err := storedMedia(stored)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}

		item := tg.InputSingleMedia{Media: media, RandomID: rand.Int64()}
		if i == 0 { // Clients show the caption of the first item as the album caption.
			item.Message, item.Entities = out.content.Text, out.content.Entities
		}
		album = append(album, item)
	}

	return deps.API.MessagesSendMultiMedia(ctx, &tg.MessagesSendMultiMediaRequest{
		Peer:         out.chat.peer.InputPeer(),
		MultiMedia:   album,
		ReplyTo:      out.replyTo,
		ScheduleDate: out.scheduleDate,
		Silent:       out.silent,
	})
}

func checkUploadPath(deps *Deps, path string) error {
	if len(deps.Media.AllowedUploadDirs) == 0 {
		return fmt.Errorf("file sending requires media.allowed_upload_dirs to be configured")
	}
	if !isPathUnder(path, deps.Media.AllowedUploadDirs) {
		return fmt.Errorf("file path is not under any allowed upload directory: %s", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("file not found: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("cannot send a directory: %s", path)
	}
	return nil
}

func uploadFile(ctx context.Context, deps *Deps, path string) (tg.InputMediaClass, error) {
	uploaded, err := uploader.NewUploader(deps.API).FromPath(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("upload %s: %w", filepath.Base(path), err)
	}
	return uploadedMedia(uploaded, path), nil
}

// replyTarget builds the reply header that places a message under another
// message, inside a forum topic, or both.
func replyTarget(replyTo string, topic int) (tg.InputReplyToClass, error) {
	if topic < 0 {
		return nil, fmt.Errorf("invalid topic: must be positive")
	}
	if topic == generalTopicID {
		topic = 0
	}

	if replyTo == "" {
		if topic == 0 {
			return nil, nil
		}
		return &tg.InputReplyToMessage{ReplyToMsgID: topic}, nil
	}

	id, err := strconv.Atoi(replyTo)
	if err != nil {
		return nil, fmt.Errorf("invalid reply_to: %w", err)
	}
	return &tg.InputReplyToMessage{ReplyToMsgID: id, TopMsgID: topic}, nil
}

// parseSchedule returns the Unix time to send at, or 0 to send immediately.
func parseSchedule(at string, now time.Time) (int, error) {
	if at == "" {
		return 0, nil
	}
	when, err := parseDate(at)
	if err != nil {
		return 0, fmt.Errorf("invalid schedule_at: %w", err)
	}
	if when.Sub(now) < minScheduleDelay {
		return 0, fmt.Errorf("invalid schedule_at: %s is not in the future", at)
	}
	return int(when.Unix()), nil
}

// sentMessageIDs extracts the IDs assigned to the messages just sent.
func sentMessageIDs(updates tg.UpdatesClass) []string {
	var list []tg.UpdateClass
	switch u := updates.(type) {
	case *tg.UpdateShortSentMessage:
		return []string{strconv.Itoa(u.ID)}
	case *tg.Updates:
		list = u.Updates
	case *tg.UpdatesCombined:
		list = u.Updates
	}

	var ids []string
	for _, update := range list {
		if sent, ok := update.(*tg.UpdateMessageID); ok {
			ids = append(ids, strconv.Itoa(sent.ID))
		}
	}
	return ids
}
