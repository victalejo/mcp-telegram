package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Prgebish/mcp-telegram/internal/acl"
	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func TestHandleSend_EmptyInput(t *testing.T) {
	deps := newTestDeps(newAllowedResolver(), nil, config.PermSend)
	result := handleSend(context.Background(), deps, sendInput{Chat: "@testchat"})
	if !result.IsError {
		t.Fatal("expected error")
	}
	if text := resultText(result); !strings.Contains(text, "either text or file") {
		t.Errorf("error = %q, want 'either text or file'", text)
	}
}

func TestHandleSend_ResolveError(t *testing.T) {
	deps := newTestDeps(newErrorResolver("peer not found"), nil, config.PermSend)
	result := handleSend(context.Background(), deps, sendInput{Chat: "@unknown", Text: "hi"})
	if !result.IsError {
		t.Fatal("expected error")
	}
	if text := resultText(result); !strings.Contains(text, "peer not found") {
		t.Errorf("error = %q, want 'peer not found'", text)
	}
}

func TestHandleSend_ACLDenied(t *testing.T) {
	checker, err := acl.NewChecker(config.ACLConfig{
		Chats: []config.ChatRule{
			{Match: "@alice", Permissions: []config.Permission{config.PermRead}},
		},
	})
	if err != nil {
		t.Fatalf("NewChecker: %v", err)
	}

	peer := acl.PeerIdentity{Kind: acl.KindUser, ID: 1, Username: "alice"}

	if checker.Allowed(peer, config.PermSend) {
		t.Error("@alice should not have send permission (only read)")
	}
	if !checker.Allowed(peer, config.PermRead) {
		t.Error("@alice should have read permission")
	}
}

func TestHandleSend_ACLAllow(t *testing.T) {
	checker, err := acl.NewChecker(config.ACLConfig{
		Chats: []config.ChatRule{
			{Match: "@bob", Permissions: []config.Permission{config.PermRead, config.PermSend}},
		},
	})
	if err != nil {
		t.Fatalf("NewChecker: %v", err)
	}

	peer := acl.PeerIdentity{Kind: acl.KindUser, ID: 2, Username: "bob"}

	if !checker.Allowed(peer, config.PermSend) {
		t.Error("@bob should have send permission")
	}
}

func TestHandleSend_ACLDeniedHandler(t *testing.T) {
	deps := newTestDeps(newAllowedResolver(), nil, config.PermRead) // no send perm
	result := handleSend(context.Background(), deps, sendInput{Chat: "@testchat", Text: "hi"})
	if !result.IsError {
		t.Fatal("expected error")
	}
	if text := resultText(result); !strings.Contains(text, "access denied") {
		t.Errorf("error = %q, want 'access denied'", text)
	}
}

func TestHandleSend_FileNoAllowedDirs(t *testing.T) {
	deps := newTestDeps(newAllowedResolver(), nil, config.PermSend)
	result := handleSend(context.Background(), deps, sendInput{Chat: "@testchat", File: "/etc/passwd"})
	if !result.IsError {
		t.Fatal("expected error")
	}
	if text := resultText(result); !strings.Contains(text, "allowed_upload_dirs") {
		t.Errorf("error = %q, want mention of allowed_upload_dirs", text)
	}
}

func TestHandleSend_FileOutsideAllowedDirs(t *testing.T) {
	deps := newTestDeps(newAllowedResolver(), nil, config.PermSend)
	deps.Media.AllowedUploadDirs = []string{"/tmp/safe"}
	result := handleSend(context.Background(), deps, sendInput{Chat: "@testchat", File: "/etc/passwd"})
	if !result.IsError {
		t.Fatal("expected error")
	}
	if text := resultText(result); !strings.Contains(text, "not under any allowed") {
		t.Errorf("error = %q, want 'not under any allowed'", text)
	}
}

func TestHandleSend_InvalidReplyTo(t *testing.T) {
	api := mockTgClient(func(_ context.Context, _ bin.Encoder, _ bin.Decoder) error {
		return nil
	})
	deps := newTestDeps(newAllowedResolver(), api, config.PermSend)
	result := handleSend(context.Background(), deps, sendInput{Chat: "@testchat", Text: "hi", ReplyTo: "abc"})
	if !result.IsError {
		t.Fatal("expected error")
	}
	if text := resultText(result); !strings.Contains(text, "invalid reply_to") {
		t.Errorf("error = %q, want 'invalid reply_to'", text)
	}
}

func TestHandleSend_APIError(t *testing.T) {
	deps := newTestDeps(newAllowedResolver(), errorTgClient("flood wait"), config.PermSend)
	result := handleSend(context.Background(), deps, sendInput{Chat: "@testchat", Text: "hi"})
	if !result.IsError {
		t.Fatal("expected error")
	}
	if text := resultText(result); !strings.Contains(text, "flood wait") {
		t.Errorf("error = %q, want 'flood wait'", text)
	}
}

func TestHandleSend_Success(t *testing.T) {
	var sentMsg string
	api := mockTgClient(func(_ context.Context, input bin.Encoder, output bin.Decoder) error {
		if req, ok := input.(*tg.MessagesSendMessageRequest); ok {
			sentMsg = req.Message
		}
		if v, ok := output.(*tg.UpdatesBox); ok {
			v.Updates = &tg.Updates{}
		}
		return nil
	})
	deps := newTestDeps(newAllowedResolver(), api, config.PermSend)
	result := handleSend(context.Background(), deps, sendInput{Chat: "@testchat", Text: "hello world"})
	if result.IsError {
		t.Fatalf("unexpected error: %s", resultText(result))
	}
	if sentMsg != "hello world" {
		t.Errorf("sent message = %q, want %q", sentMsg, "hello world")
	}
	if text := resultText(result); !strings.Contains(text, "Message sent to @testchat") {
		t.Errorf("result = %q, want 'Message sent to @testchat'", text)
	}
}

func TestHandleSend_SuccessWithReply(t *testing.T) {
	var replyID int
	api := mockTgClient(func(_ context.Context, input bin.Encoder, output bin.Decoder) error {
		if req, ok := input.(*tg.MessagesSendMessageRequest); ok {
			if reply, ok := req.ReplyTo.(*tg.InputReplyToMessage); ok {
				replyID = reply.ReplyToMsgID
			}
		}
		if v, ok := output.(*tg.UpdatesBox); ok {
			v.Updates = &tg.Updates{}
		}
		return nil
	})
	deps := newTestDeps(newAllowedResolver(), api, config.PermSend)
	result := handleSend(context.Background(), deps, sendInput{Chat: "@testchat", Text: "reply", ReplyTo: "42"})
	if result.IsError {
		t.Fatalf("unexpected error: %s", resultText(result))
	}
	if replyID != 42 {
		t.Errorf("reply_to = %d, want 42", replyID)
	}
	text := resultText(result)
	if !strings.Contains(text, "reply to 42") {
		t.Errorf("result = %q, want 'reply to 42'", text)
	}
}

func TestReplyTarget(t *testing.T) {
	tests := []struct {
		name    string
		replyTo string
		topic   int
		want    *tg.InputReplyToMessage
	}{
		{"none", "", 0, nil},
		{"reply", "42", 0, &tg.InputReplyToMessage{ReplyToMsgID: 42}},
		{"topic", "", 7, &tg.InputReplyToMessage{ReplyToMsgID: 7}},
		{"reply in topic", "42", 7, &tg.InputReplyToMessage{ReplyToMsgID: 42, TopMsgID: 7}},
		{"general topic", "", 1, nil},
		{"reply in general topic", "42", 1, &tg.InputReplyToMessage{ReplyToMsgID: 42}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := replyTarget(tt.replyTo, tt.topic)
			if err != nil {
				t.Fatal(err)
			}
			if tt.want == nil {
				if got != nil {
					t.Fatalf("replyTarget() = %+v, want nil", got)
				}
				return
			}
			reply := got.(*tg.InputReplyToMessage)
			if reply.ReplyToMsgID != tt.want.ReplyToMsgID || reply.TopMsgID != tt.want.TopMsgID {
				t.Errorf("replyTarget() = %+v, want %+v", reply, tt.want)
			}
		})
	}
}

func TestParseSchedule(t *testing.T) {
	now := time.Date(2026, 1, 2, 10, 0, 0, 0, time.Local)
	got, err := parseSchedule("2026-01-02 10:01", now)
	if err != nil || got != int(now.Add(time.Minute).Unix()) {
		t.Errorf("parseSchedule() = %d, %v", got, err)
	}
	for _, at := range []string{"2026-01-02 10:00:05", "2026-01-01", "tomorrow"} {
		if _, err := parseSchedule(at, now); err == nil {
			t.Errorf("parseSchedule(%q) should fail", at)
		}
	}
}

func TestHandleSend_Options(t *testing.T) {
	deps, fake := newFakeDeps(t, func(bin.Encoder) bin.Encoder {
		return &tg.Updates{Updates: []tg.UpdateClass{&tg.UpdateMessageID{ID: 77}}}
	}, config.PermSend)
	at := time.Now().Add(time.Hour).Format("2006-01-02 15:04")
	result := handleSend(ctx, deps, sendInput{Chat: channelChat.ref, Text: "<b>hi</b>", Format: "html", Topic: 7, ScheduleAt: at, Silent: true})
	wantText(t, result, "Message scheduled in channel:200 for "+at, "[message ID: 77]")
	req := requestOf[tg.MessagesSendMessageRequest](t, fake)
	if req.Message != "hi" || len(req.Entities) != 1 || !req.Silent || req.ScheduleDate == 0 || req.ReplyTo.(*tg.InputReplyToMessage).ReplyToMsgID != 7 {
		t.Errorf("unexpected request: %+v", req)
	}
	wantError(t, handleSend(ctx, deps, sendInput{Chat: channelChat.ref, Text: "x", Format: "bbcode"}), "unknown format")
}

func TestHandleSend_Album(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, name := range []string{"a.jpg", "b.pdf"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
	}

	deps, fake := newFakeDeps(t, func(request bin.Encoder) bin.Encoder {
		switch r := request.(type) {
		case *tg.UploadSaveFilePartRequest:
			return &tg.BoolTrue{}
		case *tg.MessagesUploadMediaRequest:
			if _, ok := r.Media.(*tg.InputMediaUploadedPhoto); ok {
				media := &tg.MessageMediaPhoto{}
				media.SetPhoto(&tg.Photo{ID: 1})
				return media
			}
			media := &tg.MessageMediaDocument{}
			media.SetDocument(&tg.Document{ID: 2})
			return media
		case *tg.MessagesSendMultiMediaRequest:
			return &tg.Updates{Updates: []tg.UpdateClass{&tg.UpdateMessageID{ID: 8}, &tg.UpdateMessageID{ID: 9}}}
		}
		return nil
	}, config.PermSend)
	deps.Media.AllowedUploadDirs = []string{dir}

	wantText(t, handleSend(ctx, deps, sendInput{Chat: userChat.ref, Text: "caption", Files: files}), "Album of 2 files sent", "with caption", "8, 9")
	album := requestOf[tg.MessagesSendMultiMediaRequest](t, fake).MultiMedia
	if len(album) != 2 || album[0].Message != "caption" || album[1].Message != "" || album[0].RandomID == album[1].RandomID {
		t.Errorf("unexpected album: %+v", album)
	}

	wantError(t, handleSend(ctx, deps, sendInput{Chat: userChat.ref, Files: append(files, "/etc/passwd")}), "not under any allowed")
	wantError(t, handleSend(ctx, deps, sendInput{Chat: userChat.ref, Files: make([]string, 11)}), "too many files")
}
