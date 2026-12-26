// Package mediafile extracts text, images and speech from PDF, audio and video
// files with poppler and ffmpeg.
//
// The files come from other people, so the programs run without the server's
// environment, and ffmpeg may only use formats that cannot reference other
// files: a playlist disguised as a video could otherwise read the Telegram
// session.
package mediafile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	commandTimeout = 2 * time.Minute
	formats        = "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,mpegts,mpeg,flv,mp3,ogg,wav,flac,aac,amr,aiff,caf,asf,gif"
)

// Info describes an audio or video file.
type Info struct {
	Duration time.Duration
	HasAudio bool
	HasVideo bool
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	program, err := exec.LookPath(name)
	if err != nil {
		return nil, fmt.Errorf("%s is not installed on the server", name)
	}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.TempDir()}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %w", name, ctx.Err())
		}
		lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
		return nil, fmt.Errorf("%s: %w: %s", name, err, lines[len(lines)-1])
	}
	return stdout.Bytes(), nil
}

var pdfPages = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)

// PDFPages returns the number of pages of a PDF.
func PDFPages(ctx context.Context, path string) (int, error) {
	out, err := run(ctx, "pdfinfo", path)
	if err != nil {
		if strings.Contains(err.Error(), "Incorrect password") {
			return 0, errors.New("the PDF is protected with a password")
		}
		return 0, err
	}
	match := pdfPages.FindSubmatch(out)
	if match == nil {
		return 0, errors.New("the PDF has no pages")
	}
	return strconv.Atoi(string(match[1]))
}

// PDFText returns the text of one page, which is empty for scanned pages.
func PDFText(ctx context.Context, path string, page int) (string, error) {
	n := strconv.Itoa(page)
	out, err := run(ctx, "pdftotext", "-f", n, "-l", n, "-layout", "-nopgbrk", "-enc", "UTF-8", path, "-")
	return strings.TrimSpace(string(out)), err
}

// PDFImage renders one page as a JPEG whose longest side is maxSide.
func PDFImage(ctx context.Context, path string, page, maxSide int) ([]byte, error) {
	n := strconv.Itoa(page)
	return run(ctx, "pdftoppm", "-f", n, "-l", n, "-singlefile", "-jpeg", "-scale-to", strconv.Itoa(maxSide), path)
}

// Probe reads the duration and the streams of an audio or video file.
func Probe(ctx context.Context, path string) (Info, error) {
	out, err := run(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", formats,
		"-show_entries", "format=duration:stream=codec_type:stream_disposition=attached_pic", "-of", "json", path)
	if err != nil {
		return Info{}, err
	}
	var probed struct {
		Streams []struct {
			Type        string `json:"codec_type"`
			Disposition struct {
				Cover int `json:"attached_pic"`
			} `json:"disposition"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &probed); err != nil {
		return Info{}, fmt.Errorf("read ffprobe output: %w", err)
	}

	var info Info
	if seconds, err := strconv.ParseFloat(probed.Format.Duration, 64); err == nil {
		info.Duration = time.Duration(seconds * float64(time.Second))
	}
	for _, stream := range probed.Streams {
		switch {
		case stream.Type == "audio":
			info.HasAudio = true
		case stream.Type == "video" && stream.Disposition.Cover == 0:
			info.HasVideo = true
		}
	}
	return info, nil
}

func ffmpeg(ctx context.Context, path string, at time.Duration, output ...string) ([]byte, error) {
	args := []string{"-v", "error", "-nostdin", "-threads", "2", "-protocol_whitelist", "file,pipe", "-format_whitelist", formats,
		"-ss", seconds(at), "-i", path}
	return run(ctx, "ffmpeg", append(args, output...)...)
}

// Frame returns the picture at a moment of a video as a JPEG of at most maxSide
// pixels per side.
func Frame(ctx context.Context, path string, at time.Duration, maxSide int) ([]byte, error) {
	scale := fmt.Sprintf("scale=w='min(%[1]d,iw)':h='min(%[1]d,ih)':force_original_aspect_ratio=decrease", maxSide)
	frame, err := ffmpeg(ctx, path, at, "-frames:v", "1", "-an", "-vf", scale, "-q:v", "5", "-pix_fmt", "yuvj420p", "-f", "mjpeg", "pipe:1")
	if err == nil && len(frame) == 0 {
		err = errors.New("no picture at this position")
	}
	return frame, err
}

// Voice converts a part of the sound to the format of Telegram voice notes and
// returns the path of the new file, next to the original.
func Voice(ctx context.Context, path string, at, length time.Duration) (string, error) {
	voice := filepath.Join(filepath.Dir(path), fmt.Sprintf("voice_%d.ogg", at.Milliseconds()))
	_, err := ffmpeg(ctx, path, at, "-t", seconds(length), "-vn", "-map", "0:a:0", "-map_metadata", "-1",
		"-ac", "1", "-ar", "48000", "-c:a", "libopus", "-b:a", "32k", "-f", "ogg", "file:"+voice)
	return voice, err
}

func seconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
}
