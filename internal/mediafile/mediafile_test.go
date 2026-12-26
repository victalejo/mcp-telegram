package mediafile

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func need(t *testing.T, programs ...string) {
	t.Helper()
	for _, program := range programs {
		if _, err := exec.LookPath(program); err != nil {
			t.Skipf("%s is not installed", program)
		}
	}
}

// writePDF creates a PDF with one page per text; an empty text gives a page
// with a drawing only, like a scan.
func writePDF(t *testing.T, texts ...string) string {
	t.Helper()
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	var offsets []int
	object := func(content string) {
		offsets = append(offsets, pdf.Len())
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", len(offsets), content)
	}
	var kids []string
	for i := range texts {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+2*i))
	}
	object("<< /Type /Catalog /Pages 2 0 R >>")
	object(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(texts), strings.Join(kids, " ")))
	object("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i, text := range texts {
		content := "100 100 200 200 re f"
		if text != "" {
			content = fmt.Sprintf("BT /F1 24 Tf 72 700 Td (%s) Tj ET", text)
		}
		object(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 3 0 R >> >> >>", 5+2*i))
		object(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)

	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, pdf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func isJPEG(data []byte) bool { return bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) }

func TestPDF(t *testing.T) {
	need(t, "pdfinfo", "pdftotext", "pdftoppm")
	path := writePDF(t, "Contract", "")

	if pages, err := PDFPages(t.Context(), path); err != nil || pages != 2 {
		t.Fatalf("PDFPages() = %d, %v, want 2", pages, err)
	}
	for page, want := range map[int]string{1: "Contract", 2: ""} {
		if text, err := PDFText(t.Context(), path, page); err != nil || text != want {
			t.Errorf("PDFText(%d) = %q, %v, want %q", page, text, err, want)
		}
	}
	if image, err := PDFImage(t.Context(), path, 2, 800); err != nil || !isJPEG(image) {
		t.Errorf("PDFImage() = %d bytes, %v, want a JPEG", len(image), err)
	}
}

func TestVideo(t *testing.T) {
	need(t, "ffmpeg", "ffprobe")
	path := filepath.Join(t.TempDir(), "file")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=1920x1080:d=3", "-f", "lavfi", "-i", "sine=d=3",
		"-c:v", "mpeg4", "-c:a", "aac", "-f", "mp4", path).CombinedOutput(); err != nil {
		t.Fatalf("create the video: %v: %s", err, out)
	}

	info, err := Probe(t.Context(), path)
	if err != nil || !info.HasAudio || !info.HasVideo || info.Duration.Round(time.Second) != 3*time.Second {
		t.Fatalf("Probe() = %+v, %v", info, err)
	}
	if frame, err := Frame(t.Context(), path, time.Second, 640); err != nil || !isJPEG(frame) {
		t.Errorf("Frame() = %d bytes, %v, want a JPEG", len(frame), err)
	}
	voice, err := Voice(t.Context(), path, time.Second, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := Probe(t.Context(), voice); err != nil || !info.HasAudio || info.HasVideo || info.Duration.Round(time.Second) != time.Second {
		t.Errorf("voice note = %+v, %v, want one second of sound", info, err)
	}
}

// A playlist can name any file of the server, so it must not be opened even if
// it claims to be a video.
func TestPlaylistsAreRejected(t *testing.T) {
	need(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret.wav")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=1", secret).CombinedOutput(); err != nil {
		t.Fatalf("create the sound: %v: %s", err, out)
	}
	for name, content := range map[string]string{
		"hls":    "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\n" + secret + "\n#EXT-X-ENDLIST\n",
		"concat": "ffconcat version 1.0\nfile '" + secret + "'\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if info, err := Probe(t.Context(), path); err == nil {
			t.Errorf("%s: Probe() = %+v, want an error", name, info)
		}
		if _, err := Voice(t.Context(), path, 0, time.Second); err == nil {
			t.Errorf("%s: Voice() opened the playlist", name)
		}
	}
}

func TestMissingProgram(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := PDFPages(t.Context(), "file"); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("err = %v, want it to say that the program is missing", err)
	}
}
