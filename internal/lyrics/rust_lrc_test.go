//go:build darwin

package lyrics

import (
	"encoding/binary"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func useTestRustLRC(t testing.TB) *lyricsLibrary {
	t.Helper()
	lib := useTestRustLyrics(t)
	if lib.decodeLRC == nil {
		t.Fatal("the loaded library has no LRC parser")
	}
	return lib
}

// Rust preserves the times, text and stable ordering used by Go, including empty timed lines.
func TestRustLRC(t *testing.T) {
	lib := useTestRustLRC(t)
	for name, text := range map[string]string{
		"shared text and ties": "[01:00][00:03.1]　雨🌙　\r\n[00:03:10] é\x00!",
		"empty lines":          "[00:01]\n[00:02]　\n[00:03]词",
		"mixed tags":           "intro[1:70]discarded[0:01] kept [0:x]\n[１２:０３]skip",
		"overflowing clocks":   "[9223372036854775808:99999999999999999999.123456789012345678901]text",
		"repeated chorus":      strings.Repeat("[00:12.50]", 128) + strings.Repeat("春风", 256),
		"metadata only":        "[ar:歌手]\n[bad]",
		"empty":                "",
	} {
		t.Run(name, func(t *testing.T) {
			want := parseLRCGo(text)
			if got, ok := lib.parseLRC(text); !ok || !reflect.DeepEqual(got, want) {
				t.Fatalf("Rust and Go returned different lines (Rust success %v, lines %d vs %d)", ok, len(got), len(want))
			}
		})
	}
}

// Local files, online translations and romanizations go through the native parser and keep their timing.
func TestRustLRCPlaybackInputs(t *testing.T) {
	lib := useTestRustLRC(t)
	counted := *lib
	calls := 0
	counted.decodeLRC = func(data *byte, size uintptr, resultSize *uintptr) *byte {
		if size > 0 {
			calls++
		}
		return lib.decodeLRC(data, size, resultSize)
	}
	nativeLyrics.Store(&counted)
	const song = "[00:01]春风\n[00:03]月光"
	local := FromText(song)
	if calls != 1 || len(local) != 2 || len(local[0].Words) != 2 || local[0].Words[1].Text != "风" || local[0].End != 3*time.Second {
		t.Fatalf("local lyrics (%d native calls): %+v", calls, local)
	}
	calls = 0
	lines := Build(song, "[00:01.05]spring breeze", "")
	if calls != 2 || len(lines) != 2 || lines[0].Translation != "spring breeze" {
		t.Fatalf("online lyrics (%d native calls): %+v", calls, lines)
	}
	calls = 0
	lines = AddRoman(lines, "[00:02.99]yuè guāng")
	if calls != 1 || lines[1].Roman != "yuè guāng" {
		t.Fatalf("romanization (%d native calls): %+v", calls, lines)
	}
	const bad = "[00:01]A\xff"
	if _, ok := lib.parseLRC(bad); ok {
		t.Fatal("native parser accepted invalid UTF-8")
	}
	if got := FromText(bad); len(got) != 1 || got[0].Text != "A\xff" {
		t.Fatalf("local lyrics with invalid UTF-8: %+v", got)
	}
}

// A truncated record or out-of-range text span is rejected before slicing the original song.
func TestLRCResultRejectsInvalidRanges(t *testing.T) {
	const song = "歌词"
	for _, tc := range []struct {
		name       string
		start, end uint32
		length     int
	}{
		{"truncated", 0, 6, 19},
		{"reversed", 6, 3, 20},
		{"past input", 0, 7, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var record [20]byte
			binary.LittleEndian.PutUint32(record[:4], 1)
			binary.LittleEndian.PutUint32(record[12:16], tc.start)
			binary.LittleEndian.PutUint32(record[16:], tc.end)
			if _, ok := readLRCResult(song, record[:tc.length]); ok {
				t.Fatal("accepted an invalid text record")
			}
		})
	}
}

// Measure a whole song through both parsers, including the Go/Rust boundary.
func BenchmarkLRCParsers(b *testing.B) {
	useTestRustLRC(b)
	var song strings.Builder
	for i := range 80 {
		at := i * 3
		fmt.Fprintf(&song, "[%02d:%02d.125]春风吹过窗边月明明天再见\n", at/60, at%60)
	}
	text := song.String()
	for _, parser := range []struct {
		name string
		run  func(string) []Line
	}{{"Go", parseLRCGo}, {"Rust", parseLRC}} {
		b.Run(parser.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if len(parser.run(text)) != 80 {
					b.Fatal("lost a lyric line")
				}
			}
		})
	}
}
