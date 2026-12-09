//go:build !darwin

package lyrics

// Only the macOS builds currently ship a native parser.
func LoadYRCParser(string) error { return nil }

func parseYRC(text string) []Line { return parseYRCGo(text) }
