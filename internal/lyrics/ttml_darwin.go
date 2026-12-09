package lyrics

import "encoding/binary"

func parseNativeTTML(data []byte) ([]Line, bool) {
	lib := nativeLyrics.Load()
	if lib == nil || lib.decodeTTML == nil {
		return nil, false
	}
	return lib.parse(string(data), lib.decodeTTML, readTTMLResult)
}

// TTML uses the same word records as YRC, followed by the translations in line order.
func readTTMLResult(_ string, data []byte) ([]Line, bool) {
	if len(data) < 8 {
		return nil, false
	}
	offset := int(binary.LittleEndian.Uint32(data))
	if offset < 8 || offset > len(data) {
		return nil, false
	}
	lines, ok := readTimedResult("", data[4:offset])
	if !ok {
		return nil, false
	}
	data = data[offset:]
	for i := range lines {
		if len(data) < 4 {
			return nil, false
		}
		n := int(binary.LittleEndian.Uint32(data))
		data = data[4:]
		if n > len(data) {
			return nil, false
		}
		lines[i].Translation = string(data[:n])
		data = data[n:]
	}
	return lines, len(data) == 0
}
