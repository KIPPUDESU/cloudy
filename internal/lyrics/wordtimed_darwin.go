package lyrics

import (
	"encoding/binary"
	"strings"
	"time"
)

func (lib *lyricsLibrary) parseYRC(text string) ([]Line, bool) {
	return lib.parse(text, lib.decodeYRC, func(_ string, data []byte) ([]Line, bool) {
		return readTimedResult("", data)
	})
}

// The v1 result starts with a little-endian line count. Line and word
// headers have the same layout: two nanosecond timestamps and a count.
// A line counts word records; a word counts the UTF-8 bytes after it.
const timedHeaderSize = 20

type timedResult string

func (r *timedResult) header() (time.Duration, time.Duration, int, bool) {
	if len(*r) < timedHeaderSize {
		return 0, 0, 0, false
	}
	b := []byte((*r)[:timedHeaderSize])
	*r = (*r)[timedHeaderSize:]
	start := time.Duration(binary.LittleEndian.Uint64(b))
	end := time.Duration(binary.LittleEndian.Uint64(b[8:]))
	return start, end, int(binary.LittleEndian.Uint32(b[16:])), true
}

func readTimedResult(source string, data []byte) ([]Line, bool) {
	return readTimedLines(source, data, false)
}

func readTimedLines(source string, data []byte, keepEmpty bool) ([]Line, bool) {
	if len(data) < 4 {
		return nil, false
	}
	n := int(binary.LittleEndian.Uint32(data))
	// One Go-owned copy backs the word text after the Rust buffer is freed.
	r := timedResult(data[4:])
	if n == 0 {
		return nil, len(r) == 0
	}
	if n > len(r)/timedHeaderSize {
		return nil, false
	}
	lines := make([]Line, n)
	for i := range lines {
		start, end, count, ok := r.header()
		if !ok || count > len(r)/timedHeaderSize {
			return nil, false
		}
		if count == 0 {
			if keepEmpty {
				// Empty KRC rows take a translation slot before they are filtered.
				lines[i] = Line{At: start, End: end, Timed: true}
				continue
			}
			// Enhanced LRC can include ordinary lines. The two offsets
			// refer to the trimmed text in the caller's original string.
			if len(r) < 8 {
				return nil, false
			}
			plain, ok := lrcTextRange(source, []byte(r[:8]))
			if !ok || plain == "" {
				return nil, false
			}
			lines[i] = Line{At: start, End: end, Text: plain}
			r = r[8:]
			continue
		}
		l := Line{At: start, End: end, Timed: true, Words: make([]Word, count)}
		var text strings.Builder
		for j := range l.Words {
			start, end, size, ok := r.header()
			if !ok || size > len(r) {
				return nil, false
			}
			w := string(r[:size])
			r = r[size:]
			l.Words[j] = Word{Text: w, Start: start, End: end}
			text.WriteString(w)
		}
		l.Text = strings.TrimSpace(text.String())
		lines[i] = l
	}
	return lines, len(r) == 0
}

func parseYRC(text string) []Line {
	if lib := nativeLyrics.Load(); lib != nil {
		if lines, ok := lib.parseYRC(text); ok {
			return lines
		}
	}
	return parseYRCGo(text)
}

func (lib *lyricsLibrary) parseWordLRC(text string) ([]Line, bool) {
	lines, ok := lib.parse(text, lib.decodeWordLRC, readTimedResult)
	if ok {
		spreadLines(lines)
	}
	return lines, ok
}

func parseWordLRC(text string) []Line {
	if lib := nativeLyrics.Load(); lib != nil {
		if lines, ok := lib.parseWordLRC(text); ok {
			return lines
		}
	}
	return parseWordLRCGo(text)
}
