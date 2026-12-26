package tools

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Prgebish/mcp-telegram/internal/acl"
	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/Prgebish/mcp-telegram/internal/mediafile"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxReadFileSize = 500 << 20
	// Clients reject results over about 1 MB, and images grow by a third when
	// encoded as text.
	maxResultImageBytes = 700_000
	maxResultText       = 40_000

	defaultPDFPages = 20
	minPageText     = 20 // Pages with less text than this are shown as images.
	pdfImageSide    = 1280

	maxSpeechPerCall = 10 * time.Minute
	// Telegram often fails to transcribe voice messages of five minutes or more.
	speechPart     = 2 * time.Minute
	maxDirectVoice = 3 * time.Minute
	parallelParts  = 2
	defaultFrames  = 6
	maxFrames      = 12
	frameSide      = 640

	transcriptionTimeout  = 90 * time.Second
	transcriptionAttempts = 3
	maxFloodWait          = 45 * time.Second
	floodAttempts         = 4
)

// transcriptionPoll is how often an unfinished transcription is requested again.
var transcriptionPoll = 2 * time.Second

// openFiles limits how many files are processed at once: decoding takes a lot
// of memory.
var openFiles = make(chan struct{}, 2)

type readFileInput struct {
	Chat      string `json:"chat" jsonschema:"Chat reference: @username, user:ID, chat:ID, or channel:ID"`
	MessageID int    `json:"message_id" jsonschema:"ID of the message that has the file"`
	Pages     string `json:"pages,omitempty" jsonschema:"PDF only: pages to read, such as 3 or 5-12 (default: the first 20)"`
	Sheet     string `json:"sheet,omitempty" jsonschema:"Excel only: name of the sheet to read, which can be a hidden one (default: all that are not hidden)"`
	Lines     string `json:"lines,omitempty" jsonschema:"Excel and Word only: rows or paragraphs to read, such as 201-400 (default: as many as fit)"`
	Start     int    `json:"start,omitempty" jsonschema:"Audio and video only: second to start at (default: 0)"`
	End       int    `json:"end,omitempty" jsonschema:"Audio and video only: second to stop at (default and maximum: 10 minutes after start)"`
	Frames    int    `json:"frames,omitempty" jsonschema:"Video only: number of frames to show, spread evenly between start and end (default: 6, maximum: 12)"`
}

func registerReadFile(server *mcp.Server, deps *Deps) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "tg_read_file",
		Description: "Read the PDF, Word, Excel, audio or video file of a message in a whitelisted chat. PDFs return their text, and scanned pages as images. " +
			"Word files (.docx) return their text and tables, and Excel files (.xlsx) a table for each sheet. " +
			"Audio returns a transcription. Videos return frames and a transcription of the sound. " +
			"Use pages, lines, or start and end, to read long files in parts. Transcriptions need Telegram Premium. " +
			"For audio and video that are not voice messages, temporary voice messages are sent to Saved Messages and deleted.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false, // Transcribing creates temporary messages.
			DestructiveHint: ptrBool(false),
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input readFileInput) (*mcp.CallToolResult, any, error) {
		return handleReadFile(ctx, deps, input), nil, nil
	})
}

func handleReadFile(ctx context.Context, deps *Deps, input readFileInput) *mcp.CallToolResult {
	chat, denied := resolveChat(ctx, deps, input.Chat, config.PermRead)
	if denied != nil {
		return denied
	}
	msg, _, err := fetchMessage(ctx, deps, chat, input.MessageID)
	if err != nil {
		return apiError("read file", err)
	}
	media, ok := msg.Media.(*tg.MessageMediaDocument)
	if !ok || media.Document == nil {
		return toolError(fmt.Sprintf("message %d has no file: use tg_message for texts and photos", input.MessageID))
	}
	doc, ok := media.Document.AsNotEmpty()
	if !ok {
		return toolError("the file is no longer available")
	}
	kind := readableKind(doc)
	if kind == "" {
		return toolError(fmt.Sprintf("cannot read %s (%s): only PDF, Word (.docx), Excel (.xlsx), audio and video files are supported", describeDocument(doc), doc.MimeType))
	}

	// Telegram transcribes these itself, so there is nothing to download.
	if kind == "voice" && documentDuration(doc) <= maxDirectVoice {
		text, err := transcribe(ctx, deps, chat.peer.InputPeer(), msg.ID)
		if err != nil {
			return apiError("transcribe", err)
		}
		return textResult(fmt.Sprintf("[%s]\n\n%s", describeDocument(doc), text))
	}

	maxSize := int64(maxReadFileSize)
	if kind == "word" || kind == "excel" {
		maxSize = maxOfficeFileSize
	}
	if doc.Size > maxSize {
		return toolError(fmt.Sprintf("the file is too large: %s (maximum: %s)", formatSize(doc.Size), formatSize(maxSize)))
	}
	select {
	case openFiles <- struct{}{}:
		defer func() { <-openFiles }()
	case <-ctx.Done():
		return apiError("read file", ctx.Err())
	}
	dir, err := os.MkdirTemp("", "mcp-telegram-")
	if err != nil {
		return apiError("read file", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "file")
	if _, err := downloader.NewDownloader().Download(deps.API, doc.AsInputDocumentFileLocation("")).WithThreads(4).ToPath(ctx, path); err != nil {
		return apiError("download the file", err)
	}

	var content []mcp.Content
	switch kind {
	case "pdf":
		content, err = readPDF(ctx, path, input.Pages)
	case "word":
		content, err = readWord(ctx, path, input.Lines)
	case "excel":
		content, err = readExcel(ctx, path, input.Sheet, input.Lines)
	default:
		content, err = readRecording(ctx, deps, path, input, func(ctx context.Context) (string, error) {
			return transcribe(ctx, deps, chat.peer.InputPeer(), msg.ID)
		}, isRoundVideo(doc))
	}
	if err != nil {
		return apiError("read file", err)
	}
	header := &mcp.TextContent{Text: "[" + describeDocument(doc) + "]"}
	return &mcp.CallToolResult{Content: append([]mcp.Content{header}, content...)}
}

// readableKind returns pdf, word, excel, voice, audio or video, or nothing if
// the file cannot be read.
func readableKind(doc *tg.Document) string {
	if _, sticker := stickerEmoji(doc); sticker {
		return ""
	}
	kind := classifyDocument(doc)
	extension := strings.ToLower(filepath.Ext(documentName(doc)))
	switch {
	case kind != "document":
		return kind
	case doc.MimeType == "application/pdf" || extension == ".pdf":
		return "pdf"
	case doc.MimeType == "application/vnd.openxmlformats-officedocument.wordprocessingml.document" || extension == ".docx" || extension == ".docm":
		return "word"
	case doc.MimeType == "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" || extension == ".xlsx" || extension == ".xlsm":
		return "excel"
	case strings.HasPrefix(doc.MimeType, "audio/"):
		return "audio"
	case strings.HasPrefix(doc.MimeType, "video/"):
		return "video"
	}
	return ""
}

func isRoundVideo(doc *tg.Document) bool {
	for _, attr := range doc.Attributes {
		if video, ok := attr.(*tg.DocumentAttributeVideo); ok {
			return video.RoundMessage
		}
	}
	return false
}

func readPDF(ctx context.Context, path, pages string) ([]mcp.Content, error) {
	total, err := mediafile.PDFPages(ctx, path)
	if err != nil {
		return nil, err
	}
	first, last, err := parsePages(pages, total)
	if err != nil {
		return nil, err
	}

	var content []mcp.Content
	textLeft, imagesLeft := maxResultText, maxResultImageBytes
	next := first
	for ; next <= last; next++ {
		text, err := mediafile.PDFText(ctx, path, next)
		if err != nil {
			return nil, err
		}
		title := fmt.Sprintf("--- Page %d of %d ---", next, total)
		if len(strings.Join(strings.Fields(text), "")) < minPageText {
			image, err := mediafile.PDFImage(ctx, path, next, pdfImageSide)
			if err != nil {
				return nil, err
			}
			if len(image) > imagesLeft && len(content) > 0 {
				break
			}
			imagesLeft -= len(image)
			content = append(content,
				&mcp.TextContent{Text: joinNonEmpty("\n", title, text)},
				&mcp.ImageContent{Data: image, MIMEType: "image/jpeg"})
			continue
		}
		if len(text) > textLeft {
			if len(content) > 0 {
				break
			}
			text = strings.ToValidUTF8(text[:textLeft], "") + "\n[the rest of this page is too long to show]"
		}
		textLeft = max(0, textLeft-len(text))
		content = append(content, &mcp.TextContent{Text: title + "\n" + text})
	}
	if next <= total {
		content = append(content, &mcp.TextContent{Text: fmt.Sprintf("[Use pages=%d-%d to read more]", next, min(next+defaultPDFPages-1, total))})
	}
	return content, nil
}

func parsePages(pages string, total int) (first, last int, err error) {
	if pages == "" {
		return 1, min(defaultPDFPages, total), nil
	}
	first, last, ok := parseRange(pages)
	if !ok {
		return 0, 0, fmt.Errorf("invalid pages %q: use a page or a range, such as 3 or 5-12", pages)
	}
	if first > total {
		return 0, 0, fmt.Errorf("invalid pages %q: the PDF has %d page(s)", pages, total)
	}
	return first, min(last, total), nil
}

// parseRange reads a number or a range, such as 3 or 5-12.
func parseRange(value string) (first, last int, ok bool) {
	from, to, isRange := strings.Cut(value, "-")
	first, err := strconv.Atoi(strings.TrimSpace(from))
	last = first
	if err == nil && isRange {
		last, err = strconv.Atoi(strings.TrimSpace(to))
	}
	return first, last, err == nil && first >= 1 && last >= first
}

// readRecording returns the frames and the speech of an audio or video file.
// For round videos, transcribeOriginal is used instead of converting the sound.
func readRecording(ctx context.Context, deps *Deps, path string, input readFileInput, transcribeOriginal func(context.Context) (string, error), round bool) ([]mcp.Content, error) {
	info, err := mediafile.Probe(ctx, path)
	if err != nil {
		return nil, err
	}
	start, end, err := timeWindow(input.Start, input.End, info.Duration)
	if err != nil {
		return nil, err
	}

	var content []mcp.Content
	if info.HasVideo {
		content = append(content, videoFrames(ctx, path, start, end, input.Frames)...)
	}

	// The frames are useful without the speech, so a failure is only noted.
	speech := "[no sound]"
	if info.HasAudio {
		if round {
			speech, err = transcribeOriginal(ctx)
		} else {
			speech, err = transcribeFile(ctx, deps, path, start, end-start)
		}
		if err != nil && !info.HasVideo {
			return nil, err
		}
		if err != nil {
			speech = "[could not transcribe the sound: " + resultMessage(apiError("transcribe", err)) + "]"
		}
	}
	content = append(content, &mcp.TextContent{Text: fmt.Sprintf("--- Speech from %s to %s ---\n%s", formatOffset(start), formatOffset(end), speech)})
	if end < info.Duration.Truncate(time.Second) {
		content = append(content, &mcp.TextContent{Text: fmt.Sprintf("[Use start=%d to continue; the total duration is %s]", int(end.Seconds()), formatOffset(info.Duration))})
	}
	return content, nil
}

func timeWindow(startSecond, endSecond int, duration time.Duration) (start, end time.Duration, err error) {
	start, end = time.Duration(startSecond)*time.Second, time.Duration(endSecond)*time.Second
	if startSecond < 0 || endSecond < 0 || (endSecond > 0 && end <= start) {
		return 0, 0, errors.New("invalid start or end: end must be greater than start")
	}
	if duration > 0 && start >= duration {
		return 0, 0, fmt.Errorf("invalid start: the file lasts %s", formatOffset(duration))
	}
	if endSecond == 0 || end-start > maxSpeechPerCall {
		end = start + maxSpeechPerCall
	}
	if duration > 0 {
		end = min(end, duration)
	}
	return start, end, nil
}

func videoFrames(ctx context.Context, path string, start, end time.Duration, count int) []mcp.Content {
	if count <= 0 {
		count = defaultFrames
	}
	count = min(count, maxFrames)

	var content []mcp.Content
	bytesLeft := maxResultImageBytes
	for i := range count {
		// The middle of each part avoids the black first and last frames.
		at := start + (end-start)*time.Duration(2*i+1)/time.Duration(2*count)
		frame, err := mediafile.Frame(ctx, path, at, frameSide)
		if err != nil {
			content = append(content, &mcp.TextContent{Text: fmt.Sprintf("[no frame at %s: %v]", formatOffset(at), err)})
			continue
		}
		if bytesLeft -= len(frame); bytesLeft < 0 {
			break
		}
		content = append(content,
			&mcp.TextContent{Text: "Frame at " + formatOffset(at)},
			&mcp.ImageContent{Data: frame, MIMEType: "image/jpeg"})
	}
	return content
}

// transcribe waits for the transcription of a voice message or round video.
func transcribe(ctx context.Context, deps *Deps, peer tg.InputPeerClass, id int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, transcriptionTimeout)
	defer cancel()
	for failures := 0; ; {
		result, err := patiently(ctx, func() (*tg.MessagesTranscribedAudio, error) {
			return deps.API.MessagesTranscribeAudio(ctx, &tg.MessagesTranscribeAudioRequest{Peer: peer, MsgID: id})
		})
		if err != nil {
			// Internal errors of Telegram are usually temporary.
			failures++
			if rpcErr, ok := tgerr.As(err); !ok || rpcErr.Code < 500 || failures == transcriptionAttempts {
				return "", err
			}
			result = &tg.MessagesTranscribedAudio{Pending: true}
		}
		if !result.Pending {
			if result.Text == "" {
				return "[no speech recognized]", nil
			}
			return result.Text, nil
		}
		select {
		case <-time.After(transcriptionPoll):
		case <-ctx.Done():
			return joinNonEmpty("\n\n", result.Text, "[the transcription is not finished, call again in a while]"), nil
		}
	}
}

// transcribeFile transcribes a part of any audio or video file. Telegram only
// does that for voice messages, so the sound is sent to Saved Messages as
// several short ones that are deleted afterwards.
func transcribeFile(ctx context.Context, deps *Deps, path string, start, length time.Duration) (string, error) {
	if err := checkSavedMessages(ctx, deps); err != nil {
		return "", err
	}

	lengths := splitSpeech(length)
	texts, errs := make([]string, len(lengths)), make([]error, len(lengths))
	slots := make(chan struct{}, parallelParts)
	var parts sync.WaitGroup
	for i, partLength := range lengths {
		at := start + time.Duration(i)*speechPart
		parts.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			voice, err := mediafile.Voice(ctx, path, at, partLength)
			if err == nil {
				texts[i], err = transcribeVoice(ctx, deps, voice, partLength)
			}
			if err != nil {
				errs[i] = err
				texts[i] = fmt.Sprintf("[could not transcribe from %s to %s: %v]", formatOffset(at), formatOffset(at+partLength), err)
			}
		})
	}
	parts.Wait()

	// The other parts are still useful if one fails.
	if !slices.Contains(errs, nil) {
		return "", errs[0]
	}
	return strings.Join(texts, "\n"), nil
}

// splitSpeech returns the lengths of the parts to transcribe separately. A very
// short rest is added to the last part instead of becoming one.
func splitSpeech(length time.Duration) []time.Duration {
	var parts []time.Duration
	for length > speechPart+speechPart/4 {
		parts = append(parts, speechPart)
		length -= speechPart
	}
	return append(parts, length)
}

func transcribeVoice(ctx context.Context, deps *Deps, path string, length time.Duration) (_ string, err error) {
	file, err := uploader.NewUploader(deps.API).FromPath(ctx, path)
	if err != nil {
		return "", fmt.Errorf("upload the sound: %w", err)
	}
	// Once the message may exist, a cancelled call must still delete it.
	cleanupCtx := context.WithoutCancel(ctx)
	request := &tg.MessagesSendMediaRequest{
		Peer:     &tg.InputPeerSelf{},
		Silent:   true,
		RandomID: rand.Int64(),
		Media: &tg.InputMediaUploadedDocument{
			File:       file,
			MimeType:   "audio/ogg",
			Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{Voice: true, Duration: int(length.Seconds())}},
		},
	}
	updates, err := patiently(cleanupCtx, func() (tg.UpdatesClass, error) {
		return deps.API.MessagesSendMedia(cleanupCtx, request)
	})
	if err != nil {
		return "", err
	}
	ids := sentMessageIDs(updates)
	if len(ids) != 1 {
		return "", errors.New("Telegram did not return the ID of the temporary voice message: delete it from Saved Messages")
	}
	id, err := strconv.Atoi(ids[0])
	if err != nil {
		return "", err
	}
	defer func() {
		if _, deleteErr := patiently(cleanupCtx, func() (*tg.MessagesAffectedMessages, error) {
			return deps.API.MessagesDeleteMessages(cleanupCtx, &tg.MessagesDeleteMessagesRequest{Revoke: true, ID: []int{id}})
		}); deleteErr != nil {
			err = errors.Join(err, fmt.Errorf("the temporary voice message %d is still in Saved Messages: %w", id, deleteErr))
		}
	}()
	return transcribe(ctx, deps, &tg.InputPeerSelf{}, id)
}

// patiently repeats a call that Telegram asks to delay for a short time.
func patiently[T any](ctx context.Context, call func() (T, error)) (T, error) {
	for attempt := 1; ; attempt++ {
		result, err := call()
		wait, limited := tgerr.AsFloodWait(err)
		if !limited || wait > maxFloodWait || attempt == floodAttempts {
			return result, err
		}
		select {
		case <-time.After(wait + 500*time.Millisecond):
		case <-ctx.Done():
			return result, err
		}
	}
}

// checkSavedMessages verifies that the ACL lets the server send and delete
// messages in Saved Messages.
func checkSavedMessages(ctx context.Context, deps *Deps) error {
	users, err := deps.API.UsersGetUsers(ctx, []tg.InputUserClass{&tg.InputUserSelf{}})
	if err != nil {
		return err
	}
	if len(users) != 1 {
		return errors.New("cannot identify the account")
	}
	self := acl.PeerIdentity{Kind: acl.KindUser, ID: users[0].GetID()}
	if user, ok := users[0].AsNotEmpty(); ok {
		self.Username = user.Username
		if user.Phone != "" {
			self.Phone = "+" + user.Phone
		}
	}
	for _, perm := range []config.Permission{config.PermSend, config.PermDelete} {
		if !deps.ACL.Allowed(self, perm) {
			return fmt.Errorf("access denied: transcribing a file needs the '%s' permission in Saved Messages (user:%d)", perm, self.ID)
		}
	}
	return nil
}

// describeDocument returns the kind of a file and what a client shows about it:
// name, duration and size.
func describeDocument(doc *tg.Document) string {
	kind := classifyDocument(doc)
	if isAnimation(doc) {
		kind = "gif"
	}

	var details []string
	for _, attr := range doc.Attributes {
		if audio, ok := attr.(*tg.DocumentAttributeAudio); ok {
			if title := joinNonEmpty(" - ", audio.Performer, audio.Title); title != "" {
				details = append(details, printable(title))
			}
		}
	}
	if name := documentName(doc); name != "" && len(details) == 0 {
		details = append(details, printable(name))
	}
	if duration := documentDuration(doc); duration > 0 {
		details = append(details, formatOffset(duration))
	}
	if doc.Size > 0 && kind != "voice" {
		details = append(details, formatSize(doc.Size))
	}
	return joinNonEmpty(": ", kind, strings.Join(details, ", "))
}

func documentDuration(doc *tg.Document) time.Duration {
	for _, attr := range doc.Attributes {
		switch a := attr.(type) {
		case *tg.DocumentAttributeAudio:
			return time.Duration(a.Duration) * time.Second
		case *tg.DocumentAttributeVideo:
			return time.Duration(a.Duration * float64(time.Second))
		}
	}
	return 0
}

func documentName(doc *tg.Document) string {
	for _, attr := range doc.Attributes {
		if name, ok := attr.(*tg.DocumentAttributeFilename); ok {
			return name.FileName
		}
	}
	return ""
}

// printable keeps names chosen by other people on one line.
func printable(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, name)
}

func formatOffset(d time.Duration) string {
	total := int(d.Seconds())
	if total >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", total/3600, total/60%60, total%60)
	}
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

func formatSize(size int64) string {
	switch {
	case size >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(size)/(1<<20))
	case size >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(size)/(1<<10))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

func resultMessage(result *mcp.CallToolResult) string {
	if text, ok := result.Content[0].(*mcp.TextContent); ok {
		return text.Text
	}
	return ""
}
