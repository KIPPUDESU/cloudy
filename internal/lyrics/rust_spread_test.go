//go:build darwin

package lyrics

import (
	"encoding/binary"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// Probe both sides of the script boundaries in the Go Unicode tables, including holes within a range.
func spreadScriptEdges() string {
	var text strings.Builder
	write := func(lo, hi, stride int64) {
		for _, r := range []int64{lo - 1, lo, lo + 1, lo + stride, hi - 1, hi, hi + 1} {
			if utf8.ValidRune(rune(r)) {
				text.WriteByte('a')
				text.WriteRune(rune(r))
				text.WriteString("b ")
			}
		}
	}
	for _, script := range []*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul} {
		for _, r := range script.R16 {
			write(int64(r.Lo), int64(r.Hi), int64(r.Stride))
		}
		for _, r := range script.R32 {
			write(int64(r.Lo), int64(r.Hi), int64(r.Stride))
		}
	}
	return text.String()
}

// Estimated words match Go across script boundaries, whitespace, reversed times and duration overflow.
func TestRustSpreadWords(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.spreadWords == nil {
		t.Fatal("missing native word estimator")
	}
	input := []Line{
		{Text: spreadScriptEdges(), End: 5*time.Second + 7},
		{Text: "", End: 2 * time.Second},
		{Text: "\u0085　\t\r\n", End: 55},
		{Text: " あA中文ともカナ・ー ㄱ한글é 🌙!?𠮷🧑‍🎤 \x00。", At: 999, End: 333},
		{Text: "wait\u00a0\u202fnow\u2028again　和\t　歌", At: -1, End: 333},
		{Text: "one two三", At: 29, End: 29},
		{Text: "a bb CCCC 星 x", At: math.MinInt64, End: math.MaxInt64},
		{Text: "aa bbbb ccccc", At: 0, End: math.MaxInt64},
	}
	got := slices.Clone(input)
	if !lib.spread(got) {
		t.Fatal("native estimator rejected a UTF-8 song")
	}
	for i, l := range input {
		if want := SpreadWords(l.Text, l.At, l.End); !reflect.DeepEqual(got[i].Words, want) {
			t.Fatalf("row %d: got %+v, want %+v", i, got[i].Words, want)
		}
	}
}

// Online and local songs estimate all ordinary lines in one call and keep existing word marks and translations.
func TestRustSpreadSong(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.spreadWords == nil {
		t.Fatal("missing native word estimator")
	}
	counted := *lib
	calls := 0
	counted.spreadWords = func(input *byte, n uintptr, size *uintptr) *byte {
		calls++
		return lib.spreadWords(input, n, size)
	}
	const lrc = "[0:0]风起\n[0:1][0:1]a\u2003b\n[0:2] \n[0:4]日、한"
	const mixed = "[0:0]风起\n[0:1]<0:1>独<0:1.5>唱<0:3>\n[0:4]a\u2003b\n[0:4]日、한"
	const timed = "[0:1]<0:1>独<0:2>唱<0:3>"
	for _, tc := range []struct {
		name      string
		read      func() []Line
		wantCalls int
	}{
		{"plain LRC", func() []Line { return Build(lrc, "[0:0]wind rises", "") }, 1},
		{"mixed enhanced LRC", func() []Line { return FromText(mixed) }, 1},
		{"all words timed", func() []Line { return FromText(timed) }, 0},
		{"no lines", func() []Line { return Build("[0:2] ", "", "") }, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nativeLyrics.Store(nil)
			want := tc.read()
			nativeLyrics.Store(&counted)
			calls = 0
			if got := tc.read(); !reflect.DeepEqual(got, want) || calls != tc.wantCalls {
				t.Fatalf("made %d estimate calls (want %d), lines %+v, want %+v", calls, tc.wantCalls, got, want)
			}
		})
	}
}

// Missing symbols, malformed native results and non-UTF-8 text all preserve the original Go estimates.
func TestRustSpreadFallback(t *testing.T) {
	lib := useTestRustLyrics(t)
	// The first line looks complete, but the second word extends past its
	// source. Falling back must replace both lines, including the first.
	corrupt := binary.LittleEndian.AppendUint32(nil, 2)
	for i, length := range []uint32{3, 500} {
		corrupt = binary.LittleEndian.AppendUint32(corrupt, 1)
		start := time.Duration(i) * 3 * time.Second
		corrupt = binary.LittleEndian.AppendUint64(corrupt, uint64(start))
		corrupt = binary.LittleEndian.AppendUint64(corrupt, uint64(start+2550*time.Millisecond))
		corrupt = binary.LittleEndian.AppendUint32(corrupt, 0)
		corrupt = binary.LittleEndian.AppendUint32(corrupt, length)
	}
	broken := *lib
	broken.spreadWords = func(_ *byte, _ uintptr, size *uintptr) *byte {
		*size = uintptr(len(corrupt))
		return &corrupt[0]
	}
	broken.free = func(p *byte, size uintptr) {
		if p != &corrupt[0] {
			lib.free(p, size)
		}
	}
	rows := []Line{{Text: "abc", End: 3 * time.Second}, {Text: "日文", At: 3 * time.Second, End: 6 * time.Second}}
	if broken.spread(rows) || rows[0].Words != nil || rows[1].Words != nil {
		t.Fatal("applied a partial native result")
	}
	old := *lib
	old.spreadWords = nil
	for _, tc := range []struct {
		name string
		lib  *lyricsLibrary
		text string
	}{
		{"old library", &old, "[0:1]中 English\n[0:3]日文"},
		{"malformed result", &broken, "[0:0]abc\n[0:3]日文"},
		{"invalid UTF-8", lib, "[0:1]中\xff文\n[0:3]é"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nativeLyrics.Store(nil)
			want := Build(tc.text, "", "")
			nativeLyrics.Store(tc.lib)
			if got := Build(tc.text, "", ""); !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

// Measure the song-level estimator with Go and with one call to the native library.
func BenchmarkLyricSpread(b *testing.B) {
	lib := useTestRustLyrics(b)
	if lib.spreadWords == nil {
		b.Fatal("missing native word estimator")
	}
	input := make([]Line, 80)
	for i := range input {
		start := time.Duration(i) * 3 * time.Second
		input[i] = Line{At: start, End: start + 3*time.Second, Text: "春风拂过窗前 say hello よ、한글"}
	}
	for _, tc := range []struct {
		name string
		lib  *lyricsLibrary
	}{{"Go", nil}, {"Rust", lib}} {
		b.Run(tc.name, func(b *testing.B) {
			nativeLyrics.Store(tc.lib)
			b.ReportAllocs()
			for b.Loop() {
				lines := slices.Clone(input)
				spreadLines(lines)
				if len(lines[len(lines)-1].Words) == 0 {
					b.Fatal("missing last line's words")
				}
			}
		})
	}
}
