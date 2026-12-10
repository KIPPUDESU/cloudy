//go:build !darwin

package lyrics

// Only the macOS builds currently ship a native parser.
func LoadNativeParser(string) error { return nil }

func parseYRC(text string) []Line { return parseYRCGo(text) }

func parseLRC(text string) []Line { return parseLRCGo(text) }

func parsePlain(text string) []Line { return parsePlainGo(text) }

func parseWordLRC(text string) []Line { return parseWordLRCGo(text) }

func nativeKRC(string) ([]Line, bool) { return nil, false }

func parseNativeTTML([]byte) ([]Line, bool) { return nil, false }

func align(to, from []Line) ([]int, int, int) { return alignGo(to, from) }

func nativeSpread([]Line) bool { return false }

func nativeKRCText(string) (string, bool) { return "", false }

func nativeKeepText(more, from []Line, translations bool) bool   { return false }
func nativeDisplayPlan(lines, base, notes []Line, mode int) bool { return false }
func nativeTextFormat(string) textFormat                         { return 0 }
