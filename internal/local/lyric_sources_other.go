//go:build !darwin

package local

func nativeLyricPlan(string, int64) (lyricPlan, bool) { return lyricPlan{}, false }
func nativeID3Lyrics([]byte, bool) (string, bool)     { return "", false }
