package lyrics

import (
	"encoding/binary"
	"strings"
)

func parsePlain(text string) []Line {
	// A short verse costs less to trim in Go than to pass over the ABI.
	if len(text) < 512 || !strings.ContainsAny(text, "\r\n") {
		return parsePlainGo(text)
	}
	if lib := nativeLyrics.Load(); lib != nil {
		if lines, ok := lib.parse(text, lib.decodePlain, readPlainResult); ok {
			return lines
		}
	}
	return parsePlainGo(text)
}

func readPlainResult(text string, data []byte) ([]Line, bool) {
	if len(data) < 4 {
		return nil, false
	}
	n := int(binary.LittleEndian.Uint32(data))
	data = data[4:]
	if len(data) != 8*n {
		return nil, false
	}
	if n == 0 {
		return nil, true
	}
	lines := make([]Line, n)
	for i := range lines {
		body, ok := lrcTextRange(text, data[:8])
		if !ok {
			return nil, false
		}
		lines[i] = Line{At: Untimed, End: Untimed, Text: body}
		data = data[8:]
	}
	return lines, true
}
