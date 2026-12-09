//go:build darwin

package lyrics

import (
	"encoding/binary"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

func useTestRustLyrics(t testing.TB) *lyricsLibrary {
	t.Helper()
	resources := os.Getenv("CLOUDY_TEST_LYRICS_RESOURCES")
	if resources == "" {
		t.Skip("set CLOUDY_TEST_LYRICS_RESOURCES to the staged or bundled resources")
	}
	previous := nativeLyrics.Swap(nil)
	t.Cleanup(func() { nativeLyrics.Store(previous) })
	if err := LoadNativeParser(resources); err != nil {
		t.Fatal(err)
	}
	lib := nativeLyrics.Load()
	if lib == nil {
		t.Fatal("Rust parser was not installed")
	}
	return lib
}

// The Rust library preserves the Go parser's text, word times and order, including empty results.
func TestRustYRC(t *testing.T) {
	lib := useTestRustLyrics(t)
	const song = `{"t":0,"c":[{"tx":"作词"}]}
[2000,1200](2100,450,0)君(2550,0,0)　(2550,500,0)と🌙
[1000,900](1000,100,0) (1100,300,0)A(1400,500,0)B
[1000,200](1000,100,0)é(1100,100,0)!`
	for name, input := range map[string]string{
		"overlapping multilingual lines": song,
		"broken and valid word tags":     "[8,20](bad)(8,2,0)ok(10,3,0)\x00!",
		"outside duration range":         "[999999999999999999999,20](1,999999999999999999999,0)x",
		"no sung words":                  "[0,50](0,10,0)　\n[0,20](bad)",
		"empty":                          "",
	} {
		t.Run(name, func(t *testing.T) {
			want := parseYRCGo(input)
			got, ok := lib.parseYRC(input)
			if !ok || !reflect.DeepEqual(got, want) {
				t.Errorf("Rust returned (%#v, %v), Go returned %#v", got, ok, want)
			}
		})
	}

	// Count calls to the real Rust library so a silent switch back to Go at
	// either production entry point fails even when the lyrics look identical.
	counted := *lib
	calls := 0
	counted.decodeYRC = func(data *byte, length uintptr, size *uintptr) *byte {
		calls++
		return lib.decodeYRC(data, length, size)
	}
	nativeLyrics.Store(&counted)
	want := parseYRCGo(song)
	if got := FromText(song); !reflect.DeepEqual(got, want) {
		t.Errorf("local YRC: got %#v, want %#v", got, want)
	}
	want[0].Translation = "翻译"
	if got := Build("", "[00:01.00]翻译", song); !reflect.DeepEqual(got, want) {
		t.Errorf("online YRC with translation: got %#v, want %#v", got, want)
	}
	if calls != 2 {
		t.Errorf("local and online lyrics made %d Rust calls, want one each", calls)
	}

	badUTF8 := "[0,100](0,100,0)\xff"
	if got, want := FromText(badUTF8), parseYRCGo(badUTF8); !reflect.DeepEqual(got, want) {
		t.Errorf("local YRC with invalid UTF-8: got %#v, want %#v", got, want)
	}
}

// Measure one complete song, including the cost of bringing the words back to Go.
func BenchmarkYRCParsers(b *testing.B) {
	useTestRustLyrics(b)
	var song strings.Builder
	for i := range 80 {
		at := i * 3200
		fmt.Fprintf(&song, "[%d,3200]", at)
		for j, word := range []rune("春风吹过窗边月明明天再见") {
			fmt.Fprintf(&song, "(%d,220,0)%c", at+j*250, word)
		}
		song.WriteByte('\n')
	}
	text := song.String()
	for _, parser := range []struct {
		name string
		run  func(string) []Line
	}{{"Go", parseYRCGo}, {"Rust", parseYRC}} {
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

// A native word whose text was cut short is rejected before its bytes are read.
func TestYRCResultRejectsTruncatedWord(t *testing.T) {
	var b []byte
	b = binary.LittleEndian.AppendUint32(b, 1) // one line
	b = append(b, make([]byte, 16)...)
	b = binary.LittleEndian.AppendUint32(b, 1) // one word
	b = append(b, make([]byte, 16)...)
	b = binary.LittleEndian.AppendUint32(b, 3) // missing the UTF-8 text
	if _, ok := readYRCResult(string(b)); ok {
		t.Fatal("accepted a word whose text was missing")
	}
}
