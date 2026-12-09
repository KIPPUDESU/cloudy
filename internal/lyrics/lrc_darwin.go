package lyrics

import (
	"encoding/binary"
	"time"
)

func parseLRC(text string) []Line {
	if text == "" {
		return nil
	}
	if lib := nativeLyrics.Load(); lib != nil {
		if lines, ok := lib.parseLRC(text); ok {
			return lines
		}
	}
	return parseLRCGo(text)
}

func (lib *lyricsLibrary) parseLRC(text string) ([]Line, bool) {
	return lib.parse(text, lib.decodeLRC, readLRCResult)
}

// Each v1 record has a nanosecond time and two UTF-8 byte offsets into text.
// Multiple timestamps on the same lyric share the same original string.
func readLRCResult(text string, data []byte) ([]Line, bool) {
	const recordSize = 16
	if len(data) < 4 {
		return nil, false
	}
	n := int(binary.LittleEndian.Uint32(data))
	data = data[4:]
	if len(data) != n*recordSize {
		return nil, false
	}
	if n == 0 {
		return nil, true
	}
	lines := make([]Line, n)
	for i := range lines {
		at := time.Duration(binary.LittleEndian.Uint64(data))
		body, ok := lrcTextRange(text, data[8:16])
		if !ok {
			return nil, false
		}
		lines[i] = Line{At: at, Text: body}
		data = data[recordSize:]
	}
	return lines, true
}

// A span is two little-endian byte offsets into the original UTF-8 document.
func lrcTextRange(text string, span []byte) (string, bool) {
	start := int(binary.LittleEndian.Uint32(span))
	end := int(binary.LittleEndian.Uint32(span[4:]))
	if start > end || end > len(text) {
		return "", false
	}
	return text[start:end], true
}
