package lyrics

import (
	"encoding/binary"
	"strings"
	"time"
)

func (lib *lyricsLibrary) parseYRC(text string) ([]Line, bool) {
	return lib.parse(text, lib.decodeYRC, func(_ string, data []byte) ([]Line, bool) {
		// One Go-owned copy backs every word after Rust releases the bytes.
		return readYRCResult(string(data))
	})
}

// The v1 result starts with a little-endian line count. Line and word
// headers have the same layout: two nanosecond timestamps and a count.
// A line counts word records; a word counts the UTF-8 bytes after it.
const yrcHeaderSize = 20

type yrcResult string

func (r *yrcResult) header() (time.Duration, time.Duration, int, bool) {
	if len(*r) < yrcHeaderSize {
		return 0, 0, 0, false
	}
	b := []byte((*r)[:yrcHeaderSize])
	*r = (*r)[yrcHeaderSize:]
	start := time.Duration(binary.LittleEndian.Uint64(b))
	end := time.Duration(binary.LittleEndian.Uint64(b[8:]))
	return start, end, int(binary.LittleEndian.Uint32(b[16:])), true
}

func readYRCResult(data string) ([]Line, bool) {
	if len(data) < 4 {
		return nil, false
	}
	n := int(binary.LittleEndian.Uint32([]byte(data[:4])))
	r := yrcResult(data[4:])
	if n == 0 {
		return nil, len(r) == 0
	}
	if n > len(r)/yrcHeaderSize {
		return nil, false
	}
	lines := make([]Line, n)
	for i := range lines {
		start, end, count, ok := r.header()
		if !ok || count == 0 || count > len(r)/yrcHeaderSize {
			return nil, false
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
