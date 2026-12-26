package tools

import (
	"testing"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestHandleMessage_ReturnsPhoto(t *testing.T) {
	var served bool
	deps, fake := newFakeDeps(t, func(request bin.Encoder) bin.Encoder {
		switch request.(type) {
		case *tg.MessagesGetMessagesRequest:
			result := messagesIn(userChat.peer, 5)
			result.Messages[0].(*tg.Message).Media = &tg.MessageMediaPhoto{Photo: &tg.Photo{ID: 9, Sizes: []tg.PhotoSizeClass{
				&tg.PhotoSize{Type: "m", W: 320, H: 240},
				&tg.PhotoSizeProgressive{Type: "y", W: 1280, H: 960},
				&tg.PhotoSize{Type: "w", W: 2560, H: 1920},
			}}}
			return result
		case *tg.UploadGetFileRequest:
			if served {
				return &tg.UploadFile{Type: &tg.StorageFileJpeg{}}
			}
			served = true
			return &tg.UploadFile{Type: &tg.StorageFileJpeg{}, Bytes: []byte("jpeg")}
		}
		return nil
	}, config.PermRead)

	result := handleMessage(ctx, deps, messageInput{Chat: userChat.ref, MessageID: 5})
	wantText(t, result, "text 5", "[photo]")
	if len(result.Content) != 2 {
		t.Fatalf("got %d content blocks, want the text and the photo", len(result.Content))
	}
	image, ok := result.Content[1].(*mcp.ImageContent)
	if !ok || string(image.Data) != "jpeg" || image.MIMEType != "image/jpeg" {
		t.Errorf("photo = %+v, want the JPEG data", result.Content[1])
	}
	for _, request := range fake.requests {
		if file, ok := request.(*tg.UploadGetFileRequest); ok {
			if size := file.Location.(*tg.InputPhotoFileLocation).ThumbSize; size != "y" {
				t.Errorf("size = %q, want the largest one within the limit, y", size)
			}
		}
	}
}

func TestHandleMessage_PhotoUnavailable(t *testing.T) {
	deps, _ := newFakeDeps(t, func(request bin.Encoder) bin.Encoder {
		if _, ok := request.(*tg.MessagesGetMessagesRequest); !ok {
			return failure("unexpected")
		}
		result := messagesIn(userChat.peer, 5)
		result.Messages[0].(*tg.Message).Media = &tg.MessageMediaPhoto{}
		return result
	}, config.PermRead)

	result := handleMessage(ctx, deps, messageInput{Chat: userChat.ref, MessageID: 5})
	wantText(t, result, "text 5")
	if note, ok := result.Content[1].(*mcp.TextContent); !ok || note.Text != "[the photo could not be loaded: empty photo]" {
		t.Errorf("note = %+v, want the reason", result.Content[1])
	}
}
