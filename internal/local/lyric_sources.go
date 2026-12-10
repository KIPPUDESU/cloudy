package local

import "path/filepath"

// LyricSource is a place to look after trying the listener's own lyrics.
type LyricSource uint8

const (
	OnlineLyrics LyricSource = iota + 1
	SidecarLyrics
	EmbeddedLyrics
)

type lyricPlan struct {
	stemLen uintptr
	order   [3]LyricSource
}

// LyricSources supplies the playback and export order and the neighboring
// .lrc filename. A source is opened only if earlier ones had no lines.
func LyricSources(path string, id int64) ([3]LyricSource, string) {
	p, ok := nativeLyricPlan(path, id)
	if !ok {
		start := 0
		if id > 0 {
			p.order[0] = OnlineLyrics
			start++
		}
		if path != "" {
			p.order[start], p.order[start+1] = SidecarLyrics, EmbeddedLyrics
			p.stemLen = uintptr(len(path) - len(filepath.Ext(path)))
		}
	}
	if path == "" {
		return p.order, ""
	}
	return p.order, path[:p.stemLen] + ".lrc"
}
