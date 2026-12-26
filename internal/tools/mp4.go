package tools

import (
	"encoding/binary"
	"io"
	"os"
)

// maxMoovSize bounds how much metadata is read from a video file.
const maxMoovSize = 64 << 20

type videoInfo struct {
	Width, Height int
	Duration      float64 // seconds
}

// probeMP4 reads the dimensions and duration of an MP4 or QuickTime file.
//
// Telegram does not derive them on upload: a video sent without them is shown
// with a wrong aspect ratio and no duration.
func probeMP4(path string) (videoInfo, bool) {
	f, err := os.Open(path)
	if err != nil {
		return videoInfo{}, false
	}
	defer f.Close()

	moov, ok := readMoov(f)
	if !ok {
		return videoInfo{}, false
	}

	var info videoInfo
	forEachBox(moov, func(kind string, body []byte) {
		switch kind {
		case "mvhd":
			info.Duration = parseMovieDuration(body)
		case "trak":
			forEachBox(body, func(kind string, body []byte) {
				if kind != "tkhd" || info.Width > 0 {
					return
				}
				// Audio tracks report a zero size.
				info.Width, info.Height = parseTrackSize(body)
			})
		}
	})
	return info, info.Width > 0 && info.Height > 0
}

// readMoov finds the top-level moov box, which may come before or after the
// media data.
func readMoov(r io.ReadSeeker) ([]byte, bool) {
	for {
		var header [16]byte
		if _, err := io.ReadFull(r, header[:8]); err != nil {
			return nil, false
		}
		size, headerSize := int64(binary.BigEndian.Uint32(header[:4])), int64(8)
		if size == 1 {
			if _, err := io.ReadFull(r, header[8:]); err != nil {
				return nil, false
			}
			size, headerSize = int64(binary.BigEndian.Uint64(header[8:])), 16
		}
		if size < headerSize {
			return nil, false // Malformed, or a last box that runs to the end of the file.
		}

		if string(header[4:8]) != "moov" {
			if _, err := r.Seek(size-headerSize, io.SeekCurrent); err != nil {
				return nil, false
			}
			continue
		}
		if size > maxMoovSize {
			return nil, false
		}
		body := make([]byte, size-headerSize)
		if _, err := io.ReadFull(r, body); err != nil {
			return nil, false
		}
		return body, true
	}
}

func forEachBox(data []byte, fn func(kind string, body []byte)) {
	for len(data) >= 8 {
		size := uint64(binary.BigEndian.Uint32(data[:4]))
		if size < 8 || size > uint64(len(data)) {
			return
		}
		fn(string(data[4:8]), data[8:size])
		data = data[size:]
	}
}

func parseMovieDuration(body []byte) float64 {
	var timescale, duration uint64
	switch {
	case len(body) >= 20 && body[0] == 0:
		timescale = uint64(binary.BigEndian.Uint32(body[12:]))
		duration = uint64(binary.BigEndian.Uint32(body[16:]))
	case len(body) >= 32 && body[0] == 1:
		timescale = uint64(binary.BigEndian.Uint32(body[20:]))
		duration = binary.BigEndian.Uint64(body[24:])
	}
	if timescale == 0 {
		return 0
	}
	return float64(duration) / float64(timescale)
}

func parseTrackSize(body []byte) (width, height int) {
	matrix := 40 // Offset of the transformation matrix in a version 0 box.
	if len(body) > 0 && body[0] == 1 {
		matrix = 52
	}
	if len(body) < matrix+44 {
		return 0, 0
	}
	// Both values are 16.16 fixed-point numbers.
	width = int(binary.BigEndian.Uint32(body[matrix+36:]) >> 16)
	height = int(binary.BigEndian.Uint32(body[matrix+40:]) >> 16)

	// Phones record portrait video as rotated landscape frames.
	a, d := binary.BigEndian.Uint32(body[matrix:]), binary.BigEndian.Uint32(body[matrix+16:])
	if a == 0 && d == 0 {
		width, height = height, width
	}
	return width, height
}
