package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// rpcFailure is a handler response that fails the call with a Telegram error.
type rpcFailure struct{ err *tgerr.Error }

func (f rpcFailure) Error() string            { return f.err.Error() }
func (f rpcFailure) Unwrap() error            { return f.err }
func (f rpcFailure) Encode(*bin.Buffer) error { return f }

func documentMessage(doc *tg.Document) *tg.MessagesMessages {
	result := messagesIn(userChat.peer, 5)
	result.Messages[0].(*tg.Message).Media = &tg.MessageMediaDocument{Document: doc}
	return result
}

func TestHandleReadFile_VoiceWaitsForTranscription(t *testing.T) {
	transcriptionPoll = time.Millisecond
	calls := 0
	deps, _ := newFakeDeps(t, func(request bin.Encoder) bin.Encoder {
		switch r := request.(type) {
		case *tg.MessagesGetMessagesRequest:
			return documentMessage(&tg.Document{MimeType: "audio/ogg", Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{Voice: true, Duration: 75}}})
		case *tg.MessagesTranscribeAudioRequest:
			if r.MsgID != 5 {
				t.Errorf("transcribed message %d, want 5", r.MsgID)
			}
			calls++
			if calls == 1 {
				return rpcFailure{tgerr.New(500, "INTERDC_CALL_ERROR")}
			}
			return &tg.MessagesTranscribedAudio{Pending: calls < 3, Text: strings.Repeat("word ", calls)}
		}
		return nil
	}, config.PermRead)

	result := handleReadFile(ctx, deps, readFileInput{Chat: userChat.ref, MessageID: 5})
	wantText(t, result, "[voice: 1:15]", "word word word")
}

func TestHandleReadFile_Rejections(t *testing.T) {
	doc := &tg.Document{MimeType: "application/zip", Size: 2048, Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: "a.zip"}}}
	respond := func(bin.Encoder) bin.Encoder { return documentMessage(doc) }

	deps, _ := newFakeDeps(t, respond, config.PermSend)
	wantError(t, handleReadFile(ctx, deps, readFileInput{Chat: userChat.ref, MessageID: 5}), "'read' permission")

	deps, _ = newFakeDeps(t, respond, config.PermRead)
	wantError(t, handleReadFile(ctx, deps, readFileInput{Chat: userChat.ref, MessageID: 5}), "cannot read document: a.zip, 2.0 KB (application/zip)")
	wantError(t, handleReadFile(ctx, deps, readFileInput{Chat: groupChat.ref, MessageID: 5}), "not found in chat:300")

	doc = &tg.Document{MimeType: "application/pdf", Size: maxReadFileSize + 1}
	wantError(t, handleReadFile(ctx, deps, readFileInput{Chat: userChat.ref, MessageID: 5}), "too large")

	deps, _ = newFakeDeps(t, func(bin.Encoder) bin.Encoder { return messagesIn(userChat.peer, 5) }, config.PermRead)
	wantError(t, handleReadFile(ctx, deps, readFileInput{Chat: userChat.ref, MessageID: 5}), "has no file")
}

func TestTranscribeVoice_AlwaysDeletesTheTemporaryMessage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "voice.ogg")
	if err := os.WriteFile(path, []byte("sound"), 0600); err != nil {
		t.Fatal(err)
	}
	flooded := false
	for name, transcription := range map[string]bin.Encoder{
		"success": &tg.MessagesTranscribedAudio{Text: "hello"},
		"failure": failure("TRANSCRIPTION_FAILED"),
	} {
		t.Run(name, func(t *testing.T) {
			deps, fake := newFakeDeps(t, func(request bin.Encoder) bin.Encoder {
				switch request.(type) {
				case *tg.UploadSaveFilePartRequest:
					return &tg.BoolTrue{}
				case *tg.MessagesSendMediaRequest:
					return &tg.Updates{Updates: []tg.UpdateClass{&tg.UpdateMessageID{ID: 77}}}
				case *tg.MessagesTranscribeAudioRequest:
					return transcription
				case *tg.MessagesDeleteMessagesRequest:
					if !flooded {
						flooded = true
						return rpcFailure{tgerr.New(420, "FLOOD_WAIT_0")}
					}
					return &tg.MessagesAffectedMessages{}
				}
				return nil
			})
			text, err := transcribeVoice(ctx, deps, path, 90*time.Second)
			if name == "success" && (text != "hello" || err != nil) {
				t.Errorf("transcribeVoice() = %q, %v", text, err)
			}
			if name == "failure" && err == nil {
				t.Error("the failure was not reported")
			}

			sent := requestOf[tg.MessagesSendMediaRequest](t, fake)
			if _, ok := sent.Peer.(*tg.InputPeerSelf); !ok || !sent.Silent {
				t.Errorf("sent to %T (silent: %v), want a silent message in Saved Messages", sent.Peer, sent.Silent)
			}
			deleted, ok := fake.requests[len(fake.requests)-1].(*tg.MessagesDeleteMessagesRequest)
			if !ok || !slices.Equal(deleted.ID, []int{77}) || strings.Contains(fmt.Sprint(err), "still in Saved Messages") {
				t.Errorf("last request = %+v, err = %v, want message 77 deleted", fake.requests[len(fake.requests)-1], err)
			}
		})
	}
}

func TestCheckSavedMessages(t *testing.T) {
	respond := func(bin.Encoder) bin.Encoder {
		return &tg.UserClassVector{Elems: []tg.UserClass{&tg.User{ID: 100, Self: true}}}
	}
	deps, _ := newFakeDeps(t, respond, config.PermRead, config.PermSend)
	if err := checkSavedMessages(ctx, deps); err == nil || !strings.Contains(err.Error(), "'delete' permission") {
		t.Errorf("err = %v, want the missing permission", err)
	}
	deps, _ = newFakeDeps(t, respond, config.PermSend, config.PermDelete)
	if err := checkSavedMessages(ctx, deps); err != nil {
		t.Error(err)
	}
}

func TestParsePages(t *testing.T) {
	for _, tt := range []struct {
		pages       string
		first, last int
	}{{"", 1, 20}, {"3", 3, 3}, {"5-12", 5, 12}, {" 28 - 99 ", 28, 30}, {"0", 0, 0}, {"5-2", 0, 0}, {"31", 0, 0}, {"a", 0, 0}} {
		first, last, err := parsePages(tt.pages, 30)
		if first != tt.first || last != tt.last || (err != nil) != (tt.first == 0) {
			t.Errorf("parsePages(%q) = %d, %d, %v, want %d, %d", tt.pages, first, last, err, tt.first, tt.last)
		}
	}
}

func TestTimeWindow(t *testing.T) {
	const duration = 25 * time.Minute
	for _, tt := range []struct {
		start, end         int
		wantStart, wantEnd time.Duration
	}{
		{0, 0, 0, 10 * time.Minute},
		{1200, 0, 20 * time.Minute, duration},
		{60, 90, time.Minute, 90 * time.Second},
		{0, 1500, 0, 10 * time.Minute},
	} {
		start, end, err := timeWindow(tt.start, tt.end, duration)
		if err != nil || start != tt.wantStart || end != tt.wantEnd {
			t.Errorf("timeWindow(%d, %d) = %s, %s, %v, want %s, %s", tt.start, tt.end, start, end, err, tt.wantStart, tt.wantEnd)
		}
	}
	for _, invalid := range [][2]int{{-1, 0}, {60, 60}, {1500, 0}} {
		if _, _, err := timeWindow(invalid[0], invalid[1], duration); err == nil {
			t.Errorf("timeWindow(%v) should be rejected", invalid)
		}
	}
}

func TestSplitSpeech(t *testing.T) {
	for length, want := range map[time.Duration][]time.Duration{
		8 * time.Second:   {8 * time.Second},
		150 * time.Second: {150 * time.Second},
		5 * time.Minute:   {2 * time.Minute, 2 * time.Minute, time.Minute},
		245 * time.Second: {2 * time.Minute, 125 * time.Second},
	} {
		if got := splitSpeech(length); !slices.Equal(got, want) {
			t.Errorf("splitSpeech(%s) = %v, want %v", length, got, want)
		}
	}
}

func TestDescribeDocument(t *testing.T) {
	name := &tg.DocumentAttributeFilename{FileName: "in\nvoice.pdf"}
	for want, doc := range map[string]*tg.Document{
		"document: invoice.pdf, 1.5 MB":      {Size: 3 << 19, Attributes: []tg.DocumentAttributeClass{name}},
		"video: 1:01:05, 10 B":               {Size: 10, Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{Duration: 3665.4}}},
		"audio: Artist - Song, 3:20, 2.0 KB": {Size: 2048, Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{Duration: 200, Title: "Song", Performer: "Artist"}, name}},
		"gif":                                {Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeAnimated{}}},
	} {
		if got := describeDocument(doc); got != want {
			t.Errorf("describeDocument() = %q, want %q", got, want)
		}
	}
}
