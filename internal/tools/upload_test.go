package tools

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/gotd/td/tg"
)

func mp4Box(kind string, body []byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(body)+8))
	return append(append(out, kind...), body...)
}

func mp4Track(width, height uint32, rotated bool) []byte {
	tkhd := make([]byte, 84)
	if rotated {
		binary.BigEndian.PutUint32(tkhd[44:], 1<<16)
	} else {
		binary.BigEndian.PutUint32(tkhd[40:], 1<<16)
		binary.BigEndian.PutUint32(tkhd[56:], 1<<16)
	}
	binary.BigEndian.PutUint32(tkhd[76:], width<<16)
	binary.BigEndian.PutUint32(tkhd[80:], height<<16)
	return mp4Box("trak", mp4Box("tkhd", tkhd))
}

func writeMP4(t *testing.T, tracks ...[]byte) string {
	t.Helper()
	mvhd := make([]byte, 100)
	binary.BigEndian.PutUint32(mvhd[12:], 1000)
	binary.BigEndian.PutUint32(mvhd[16:], 2500)
	moov := mp4Box("mvhd", mvhd)
	for _, track := range tracks {
		moov = append(moov, track...)
	}

	data := mp4Box("ftyp", []byte("isom"))
	data = append(data, mp4Box("mdat", make([]byte, 32))...)
	data = append(data, mp4Box("moov", moov)...)
	path := filepath.Join(t.TempDir(), "clip.mp4")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProbeMP4(t *testing.T) {
	audio := mp4Track(0, 0, false)
	tests := []struct {
		name string
		path string
		want videoInfo
		ok   bool
	}{
		{"landscape", writeMP4(t, audio, mp4Track(1920, 1080, false)), videoInfo{1920, 1080, 2.5}, true},
		{"rotated", writeMP4(t, mp4Track(1920, 1080, true)), videoInfo{1080, 1920, 2.5}, true},
		{"audio only", writeMP4(t, audio), videoInfo{Duration: 2.5}, false},
		{"missing file", "/nonexistent.mp4", videoInfo{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := probeMP4(tt.path)
			if got != tt.want || ok != tt.ok {
				t.Errorf("probeMP4() = %+v, %v; want %+v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestProbeMP4_Malformed(t *testing.T) {
	for name, data := range map[string][]byte{
		"empty":          nil,
		"zero size box":  {0, 0, 0, 0, 'm', 'o', 'o', 'v'},
		"truncated moov": {0, 0, 1, 0, 'm', 'o', 'o', 'v', 1, 2},
		"huge box":       {0, 0, 0, 1, 'm', 'o', 'o', 'v', 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.mp4")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, ok := probeMP4(path); ok {
				t.Error("probeMP4() accepted a malformed file")
			}
		})
	}
}

func TestUploadedMedia(t *testing.T) {
	file := &tg.InputFile{}

	if _, ok := uploadedMedia(file, "a.PNG").(*tg.InputMediaUploadedPhoto); !ok {
		t.Error("PNG should be sent as a photo")
	}

	gif, ok := uploadedMedia(file, "a.gif").(*tg.InputMediaUploadedDocument)
	if !ok || gif.MimeType != "image/gif" {
		t.Fatalf("GIF should be sent as an image/gif document, got %+v", gif)
	}
	if _, ok := gif.Attributes[0].(*tg.DocumentAttributeAnimated); !ok {
		t.Error("GIF should be marked as animated")
	}

	video := uploadedMedia(file, writeMP4(t, mp4Track(640, 480, false))).(*tg.InputMediaUploadedDocument)
	attr, ok := video.Attributes[0].(*tg.DocumentAttributeVideo)
	if !ok || attr.W != 640 || attr.H != 480 || !attr.SupportsStreaming {
		t.Errorf("unexpected video attributes: %+v", video.Attributes)
	}

	unknown := uploadedMedia(file, "a.unknownext").(*tg.InputMediaUploadedDocument)
	if unknown.MimeType != "application/octet-stream" {
		t.Errorf("MimeType = %q, want application/octet-stream", unknown.MimeType)
	}
}
