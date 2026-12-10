package lyrics

// textFormat is the format of a local lyric document, in the order of the
// native format ABI. Zero asks the host to use its own recognizer.
type textFormat uint32

const (
	formatPlain textFormat = iota + 1
	formatLRC
	formatWordLRC
	formatYRC
)

func detectTextFormatGo(text string) textFormat {
	if hasYRC(text) {
		return formatYRC
	}
	if lrcTime.MatchString(text) {
		if lrcWordTime.MatchString(text) {
			return formatWordLRC
		}
		return formatLRC
	}
	return formatPlain
}
