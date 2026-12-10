//go:build darwin

package lyrics

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"
)

// Rust keeps the same destinations and match counts through ties, repeats, missing words and clock overflow.
func TestRustAlign(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.alignLines == nil {
		t.Fatal("missing Rust alignment function")
	}
	check := func(to, from []Line) {
		t.Helper()
		got, matched, worded, ok := lib.align(to, from)
		want, wantMatched, wantWorded := alignGo(to, from)
		if !ok || !reflect.DeepEqual(got, want) || matched != wantMatched || worded != wantWorded {
			t.Fatalf("to %+v, from %+v: got (%v, %d, %d, %t), want (%v, %d, %d)", to, from, got, matched, worded, ok, want, wantMatched, wantWorded)
		}
	}
	check(nil, nil)
	check(nil, song())
	check(song(), nil)
	check(elsewhere(song(), 2*time.Second), song())

	random := rand.New(rand.NewPCG(221, 51))
	words := []string{"", "副歌", " 副歌！", "Ａ１", "a1", "İ", "i", "🎵", "\xff", "あ", "Ⅴ", "只出现一次"}
	times := []time.Duration{math.MinInt64, -5 * time.Second, -1500 * time.Millisecond, 0, 1, 1500*time.Millisecond - 1, 1500 * time.Millisecond, 5 * time.Second, math.MaxInt64}
	sample := func() []Line {
		lines := make([]Line, random.IntN(20))
		for i := range lines {
			lines[i] = Line{At: times[random.IntN(len(times))], Text: words[random.IntN(len(words))]}
		}
		return lines
	}
	for i := 0; i < 256; i++ {
		check(sample(), sample())
	}
}

// Both annotations use the same native pairing; old libraries and failed native calls use Go.
func TestRustAlignAnnotations(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.alignLines == nil {
		t.Fatal("missing Rust alignment function")
	}
	from := song()
	for i := range from {
		from[i].Roman = fmt.Sprintf("roman %d", i)
	}
	input := func() []Line {
		lines := elsewhere(from, 3*time.Second)
		lines[2].Roman = "existing"
		return lines
	}

	old := *lib
	old.alignLines, old.keepText = nil, nil
	nativeLyrics.Store(&old)
	want := KeepTranslations(input(), from)
	if want[2].Roman != "existing" || want[1].Roman != from[1].Roman || want[20].Translation != from[20].Translation {
		t.Fatal("annotations did not follow the shifted lyrics")
	}

	counted := *lib
	counted.keepText = nil // Earlier bundles can align rows and leave text transfer to Go.
	calls := 0
	counted.alignLines = func(rows *alignRow, to, from uintptr, out *int) uint8 {
		calls++
		return lib.alignLines(rows, to, from, out)
	}
	nativeLyrics.Store(&counted)
	if got := KeepTranslations(input(), from); !reflect.DeepEqual(got, want) || calls != 1 {
		t.Fatalf("annotations changed or needed %d Rust calls", calls)
	}
	if !Agrees(input(), from) || calls != 2 {
		t.Fatal("agreement did not use the same alignment")
	}
	if got := KeepRoman(input(), from); got[1].Roman != from[1].Roman || got[1].Translation != "机器翻译" || calls != 3 {
		t.Fatal("romanization-only transfer")
	}

	failed := counted
	failed.alignLines = func(*alignRow, uintptr, uintptr, *int) uint8 { return 0 }
	nativeLyrics.Store(&failed)
	if got := KeepTranslations(input(), from); !reflect.DeepEqual(got, want) {
		t.Fatal("lost annotations on fallback")
	}
}

// Compare one full alignment, including Unicode normalization and the native boundary.
func BenchmarkLyricAlignment(b *testing.B) {
	lib := useTestRustLyrics(b)
	if lib.alignLines == nil {
		b.Fatal("missing Rust alignment function")
	}
	var from []Line
	for i := 0; i < 96; i++ {
		text := fmt.Sprintf("白云在窗边停留 第 %d 句", i)
		if i%6 == 0 {
			text = "这句副歌还会再唱"
		}
		from = append(from, Line{At: time.Duration(3*i) * time.Second, Text: text})
	}
	to := elsewhere(from, 2*time.Second)
	for i := 3; i < len(to); i += 11 {
		to[i].Text = "另一种写法"
	}
	for _, variant := range []struct {
		name string
		fn   func([]Line, []Line) ([]int, int, int)
	}{{"Go", alignGo}, {"Rust", align}} {
		b.Run(variant.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if pair, _, _ := variant.fn(to, from); len(pair) != len(from) {
					b.Fatal("missing source lines")
				}
			}
		})
	}
}
