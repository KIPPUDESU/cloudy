package lyrics

import (
	"time"
	"unsafe"
)

// The Go and Rust sides share this pointer-free record. Equal nonzero keys
// name equal textKey strings within the song. Zero denotes a line with no words.
type alignRow struct {
	at  time.Duration
	key uintptr
}

type nativeAlign func(rows *alignRow, to, from uintptr, out *int) uint8

func align(to, from []Line) ([]int, int, int) {
	if len(from) == 0 {
		return []int{}, 0, 0
	}
	if lib := nativeLyrics.Load(); lib != nil && lib.alignLines != nil {
		if pair, matched, worded, ok := lib.align(to, from); ok {
			return pair, matched, worded
		}
	}
	return alignGo(to, from)
}

func (lib *lyricsLibrary) align(to, from []Line) ([]int, int, int, bool) {
	keys := make(map[string]uintptr, len(to))
	rows := make([]alignRow, 0, len(to)+len(from))
	rows = appendAlignRows(rows, to, keys)
	rows = appendAlignRows(rows, from, keys)

	// Rust writes both match counts and the index of each source line's partner.
	out := make([]int, 2+len(from))
	if lib.alignLines(unsafe.SliceData(rows), uintptr(len(to)), uintptr(len(from)), &out[0]) == 0 {
		return nil, 0, 0, false
	}
	matched, worded, pair := out[0], out[1], out[2:]
	if matched < 0 || matched > worded || worded > len(from) {
		return nil, 0, 0, false
	}
	for _, j := range pair {
		if j < -1 || j >= len(to) {
			return nil, 0, 0, false
		}
	}
	return pair, matched, worded, true
}

// The same numeric key identifies the same Go-normalized text in every source.
func appendAlignRows(rows []alignRow, lines []Line, keys map[string]uintptr) []alignRow {
	for _, line := range lines {
		key := textKey(line.Text)
		id := keys[key]
		if key != "" && id == 0 {
			id = uintptr(len(keys)) + 1
			keys[key] = id
		}
		rows = append(rows, alignRow{line.At, id})
	}
	return rows
}
