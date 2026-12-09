package lyrics

import (
	"encoding/binary"
	"math"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

func nativeSpread(lines []Line) bool {
	lib := nativeLyrics.Load()
	return lib != nil && lib.spread(lines)
}

const spreadWordSize = 24

// Send all ordinary lines together. Their original strings still own the text
// used by the returned words; Rust only writes times, offsets and lengths.
func (lib *lyricsLibrary) spread(lines []Line) bool {
	if lib.spreadWords == nil || unicode.Version != "17.0.0" {
		return false
	}
	var rows []int
	inputSize := 4
	for i := range lines {
		l := &lines[i]
		if !l.needsWordTimes() {
			continue
		}
		if len(l.Text) > math.MaxInt32 || len(rows) >= math.MaxUint32 ||
			inputSize > math.MaxInt-len(l.Text)-20 || !utf8.ValidString(l.Text) {
			return false
		}
		rows = append(rows, i)
		inputSize += 20 + len(l.Text)
	}
	if len(rows) == 0 {
		return true
	}
	// At most one word per input byte, with a word count before each row.
	headerSize := 4 + 4*len(rows)
	textSize := inputSize - 4 - 20*len(rows)
	if textSize > (math.MaxInt-headerSize)/spreadWordSize {
		return false
	}
	input := make([]byte, 0, inputSize)
	input = binary.LittleEndian.AppendUint32(input, uint32(len(rows)))
	for _, i := range rows {
		l := &lines[i]
		input = binary.LittleEndian.AppendUint64(input, uint64(l.At))
		input = binary.LittleEndian.AppendUint64(input, uint64(l.End))
		input = binary.LittleEndian.AppendUint32(input, uint32(len(l.Text)))
		input = append(input, l.Text...)
	}
	var size uintptr
	buf := lib.spreadWords(unsafe.SliceData(input), uintptr(len(input)), &size)
	runtime.KeepAlive(input)
	if buf == nil {
		return false
	}
	defer lib.free(buf, size)
	if size < uintptr(headerSize) || size > uintptr(headerSize+textSize*spreadWordSize) {
		return false
	}
	return readSpreadResult(lines, rows, unsafe.Slice(buf, size))
}

// Build the complete set of slices before giving any of them to the caller.
func readSpreadResult(lines []Line, rows []int, data []byte) bool {
	le := binary.LittleEndian
	headers := 4 + 4*len(rows)
	if len(data) < headers || int(le.Uint32(data)) != len(rows) || (len(data)-headers)%spreadWordSize != 0 {
		return false
	}
	words := make([]Word, (len(data)-headers)/spreadWordSize)
	result := make([][]Word, len(rows))
	data = data[4:]
	for k, i := range rows {
		if len(data) < 4 {
			return false
		}
		count := int(le.Uint32(data))
		data = data[4:]
		if count > len(words) || count > len(data)/spreadWordSize {
			return false
		}
		text := lines[i].Text
		if count > 0 {
			result[k], words = words[:count:count], words[count:]
		}
		previousEnd := 0
		at := lines[i].At
		for j := range result[k] {
			start := time.Duration(le.Uint64(data))
			end := time.Duration(le.Uint64(data[8:]))
			offset := int(le.Uint32(data[16:]))
			packed := le.Uint32(data[20:])
			length := int(packed & math.MaxInt32)
			stop := offset + length
			if start != at || length == 0 || offset < previousEnd || stop > len(text) ||
				!utf8.RuneStart(text[offset]) || (stop < len(text) && !utf8.RuneStart(text[stop])) ||
				strings.TrimSpace(text[previousEnd:offset]) != "" {
				return false
			}
			word := text[offset:stop]
			if packed>>31 != 0 {
				if stop < len(text) && text[stop] == ' ' {
					word = text[offset : stop+1]
				} else if r, _ := utf8.DecodeRuneInString(text[stop:]); unicode.IsSpace(r) {
					word += " "
				} else {
					return false
				}
			}
			result[k][j] = Word{Text: word, Start: start, End: end}
			at = end
			previousEnd = stop
			data = data[spreadWordSize:]
		}
		if strings.TrimSpace(text[previousEnd:]) != "" {
			return false
		}
	}
	if len(data) != 0 || len(words) != 0 {
		return false
	}
	for k, i := range rows {
		lines[i].Words = result[k]
	}
	return true
}
