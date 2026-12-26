package tools

import (
	"mime"
	"path/filepath"
	"strings"

	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/tg"
)

// uploadedMedia wraps an uploaded file into the media type Telegram expects for
// its extension.
func uploadedMedia(file tg.InputFileClass, path string) tg.InputMediaClass {
	ext := strings.ToLower(filepath.Ext(path))
	filename := &tg.DocumentAttributeFilename{FileName: filepath.Base(path)}

	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp":
		return &tg.InputMediaUploadedPhoto{File: file}
	case ".gif":
		// Sent as a photo, a GIF would lose its animation.
		return &tg.InputMediaUploadedDocument{
			File:       file,
			MimeType:   message.DefaultGifMIME,
			Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeAnimated{}, filename},
		}
	case ".mp4", ".m4v", ".mov":
		if info, ok := probeMP4(path); ok {
			return &tg.InputMediaUploadedDocument{
				File:     file,
				MimeType: videoMIME(ext),
				Attributes: []tg.DocumentAttributeClass{
					&tg.DocumentAttributeVideo{
						SupportsStreaming: true,
						Duration:          info.Duration,
						W:                 info.Width,
						H:                 info.Height,
					},
					filename,
				},
			}
		}
	}

	return &tg.InputMediaUploadedDocument{
		File:       file,
		MimeType:   documentMIME(ext),
		Attributes: []tg.DocumentAttributeClass{filename},
	}
}

func videoMIME(ext string) string {
	if ext == ".mov" {
		return "video/quicktime"
	}
	return message.DefaultVideoMIME
}

func documentMIME(ext string) string {
	if byExtension := mime.TypeByExtension(ext); byExtension != "" {
		return byExtension
	}
	return "application/octet-stream"
}
