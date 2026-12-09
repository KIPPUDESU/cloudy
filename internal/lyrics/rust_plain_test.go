//go:build darwin

package lyrics

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// Rust and Go keep the same trimmed lyric lines and stanza breaks, including older Mac line endings.
func TestRustPlain(t *testing.T) {
	lib := useTestRustLyrics(t)
	for _, song := range []string{
		"", " \t　\r\n\n\r ", " 春风 🌙 ",
		"\u0085一\u00a0\r\n 二\x00! \r三\n四",
		"\r\n\r\n一\r\n　 　 \r\n\r\n二\r\r三\n　\n四\r\n",
		"\u2028\ufeffno-break\u200b\u2029\n\v e\u0301 \f",
	} {
		got, ok := lib.parse(song, lib.decodePlain, readPlainResult)
		if want := parsePlainGo(song); !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("input %q: native (%+v, %v), Go %+v", song, got, ok, want)
		}
	}
}

// Local plain files reach Rust once per song; a missing parser or invalid UTF-8 preserves the original bytes in Go.
func TestRustPlainFromText(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.decodePlain == nil {
		t.Fatal("missing plain lyric parser")
	}
	counted := *lib
	calls := 0
	counted.decodePlain = func(data *byte, size uintptr, resultSize *uintptr) *byte {
		calls++
		return lib.decodePlain(data, size, resultSize)
	}
	nativeLyrics.Store(&counted)
	if got := FromText(" 一\r\n二 "); calls != 0 || !reflect.DeepEqual(got, parsePlainGo(" 一\r\n二 ")) {
		t.Fatalf("short verse: native calls %d, lines %+v", calls, got)
	}
	song := strings.Repeat("[Chorus]　 风中有首歌　\r\n\r\n　\r\n一\r二\n", 80)
	want := parsePlainGo(song)
	if got := FromText(song); calls != 1 || !reflect.DeepEqual(got, want) {
		t.Fatalf("native calls %d, got %d lines, want %d", calls, len(got), len(want))
	}
	bad := song + "坏\xff"
	if got, want := FromText(bad), parsePlainGo(bad); calls != 2 || !reflect.DeepEqual(got, want) {
		t.Fatalf("invalid UTF-8: calls %d, got %d lines, want %d", calls, len(got), len(want))
	}
	counted.decodePlain = nil
	if got := FromText(song); !reflect.DeepEqual(got, want) {
		t.Fatalf("older library: got %d lines, want %d", len(got), len(want))
	}
}

// Measure both the per-song native call and trimming whole stanzas with CRLF and Unicode space.
func BenchmarkPlainParsers(b *testing.B) {
	lib := useTestRustLyrics(b)
	for _, count := range []int{1, 4, 16, 80} {
		song := strings.Repeat("　春风吹过 月明明天再见　\r\n", count)
		b.Run(strconv.Itoa(count)+"/Go", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if len(parsePlainGo(song)) != count {
					b.Fatal("lost a lyric line")
				}
			}
		})
		b.Run(strconv.Itoa(count)+"/Rust", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if lines, ok := lib.parse(song, lib.decodePlain, readPlainResult); !ok || len(lines) != count {
					b.Fatal("lost a lyric line")
				}
			}
		})
	}
}
