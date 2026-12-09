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

// A zero-word line needs a complete, nonempty span in the enhanced LRC source.
func TestTimedResultRejectsInvalidPlainLine(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		end    uint32
		size   int
	}{
		{"past the source", "x", 2, 8},
		{"truncated span", "x", 1, 7},
		{"YRC has no source span", "", 0, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := binary.LittleEndian.AppendUint32(nil, 1)
			data = append(data, make([]byte, timedHeaderSize)...)
			var span [8]byte
			binary.LittleEndian.PutUint32(span[4:], tc.end)
			data = append(data, span[:tc.size]...)
			if _, ok := readTimedResult(tc.source, data); ok {
				t.Fatal("accepted invalid plain line")
			}
		})
	}
}

// Enhanced LRC keeps the Go parser's text, word boundaries and ordering for mixed lyric files.
func TestRustWordLRC(t *testing.T) {
	lib := useTestRustLyrics(t)
	for name, input := range map[string]string{
		"mixed timing":         "[00:01]未标时间的词 go now\r\n[00:05]Wait <00:05.50>for <00:06>me<00:06:25>\n[00:07]下一行",
		"repeated line stamps": "[00:09][00:03]开场<00:10>副歌\n[00:03]同刻\n[00:02]<00:01>更早",
		"zero and empty marks": "[00:00]<00:00>one<00:00><00:01><00:02>　<00:03>two<00:04>\n[00:05]<00:05> <00:06>",
		"open final words":     "[00:01]<00:02>唱<00:12>晚\n[00:03]提前结束前句\n[00:15]<00:16>末尾",
		"overflowing clock":    "[999999999999999999999:01.12345678901]<00:999999999999999999999>🌙",
		"malformed tags":       "[ar:歌手]\n[00:01:2]　<00:02>é\x00<坏>!\r\n[00:03]<00:04>\n[０:０]忽略",
		"no lyrics":            "[00:01]<00:02>　<00:03>\n[00:04] ",
	} {
		t.Run(name, func(t *testing.T) {
			want := parseWordLRCGo(input)
			got, ok := lib.parseWordLRC(input)
			if !ok || !reflect.DeepEqual(got, want) {
				t.Fatalf("Rust returned (%#v, %v), Go returned %#v", got, ok, want)
			}
		})
	}
}

// The file entry point uses one native call for the song and falls back for non-UTF-8 bytes.
func TestRustWordLRCFromText(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.decodeWordLRC == nil {
		t.Fatal("missing enhanced LRC parser")
	}
	counted := *lib
	calls := 0
	counted.decodeWordLRC = func(data *byte, size uintptr, resultSize *uintptr) *byte {
		calls++
		return lib.decodeWordLRC(data, size, resultSize)
	}
	nativeLyrics.Store(&counted)

	const input = "[00:01]窗<00:02>边<00:03>\r\n[00:05]普通歌词"
	lines := FromText(input)
	if calls != 1 || len(lines) != 2 || !lines[0].Timed || lines[1].Timed || len(lines[1].Words) != 4 {
		t.Fatalf("got %d native calls and lines %+v", calls, lines)
	}
	word, fraction := SungAt(lines[0].Words, 2500*time.Millisecond)
	if word != 1 || lines[0].Words[word].Text != "边" || fraction != 0.5 {
		t.Errorf("at 2.5 s: word %d, fraction %f, words %+v", word, fraction, lines[0].Words)
	}

	const bad = "[00:01]<00:01>边\xff<00:03>"
	if _, ok := lib.parseWordLRC(bad); ok {
		t.Fatal("native parser accepted invalid UTF-8")
	}
	if got := FromText(bad); !reflect.DeepEqual(got, parseWordLRCGo(bad)) {
		t.Fatalf("invalid UTF-8 changed on fallback: %+v", got)
	}
}

// Measure parsing an entire enhanced LRC song, including the native call and result conversion.
func BenchmarkWordLRCParsers(b *testing.B) {
	lib := useTestRustLyrics(b)
	if lib.decodeWordLRC == nil {
		b.Fatal("missing enhanced LRC parser")
	}
	var song strings.Builder
	for i := range 80 {
		at := 3 * i
		fmt.Fprintf(&song, "[%02d:%02d]", at/60, at%60)
		for j, word := range []rune("春风吹过窗边月明") {
			ms := at*1000 + j*300
			fmt.Fprintf(&song, "<%02d:%02d.%03d>%c", ms/60000, ms/1000%60, ms%1000, word)
		}
		song.WriteByte('\n')
	}
	input := song.String()
	for _, parser := range []struct {
		name string
		run  func(string) []Line
	}{{"Go", parseWordLRCGo}, {"Rust", parseWordLRC}} {
		b.Run(parser.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if len(parser.run(input)) != 80 {
					b.Fatal("lost a lyric line")
				}
			}
		})
	}
}
