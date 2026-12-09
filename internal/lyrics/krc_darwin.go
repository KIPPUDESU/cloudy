package lyrics

func nativeKRC(text string) ([]Line, bool) {
	if lib := nativeLyrics.Load(); lib != nil {
		return lib.parse(text, lib.decodeKRC, readKRCResult)
	}
	return nil, false
}

// The last eight bytes bound the base64 payload of the last language tag.
func readKRCResult(source string, data []byte) ([]Line, bool) {
	if len(data) < 8 {
		return nil, false
	}
	end := len(data) - 8
	language, ok := lrcTextRange(source, data[end:])
	if !ok {
		return nil, false
	}
	lines, ok := readTimedLines("", data[:end], true)
	if !ok {
		return nil, false
	}
	var translations []string
	if language != "" {
		translations = krcTranslations(language)
	}
	return finishKRC(lines, translations), true
}
