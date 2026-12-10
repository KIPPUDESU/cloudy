package lyrics

import (
	"math"
	"reflect"
	"slices"
	"testing"
	"time"
	"unsafe"
)

// The native plan preserves complete display lines, including original bytes and the timing of every word.
func TestRustDisplayLines(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.displayLines == nil {
		t.Fatal("missing native display operation")
	}
	counted := *lib
	calls := make(map[uintptr]int)
	counted.displayLines = func(rows *alignRow, target, base, annotation, mode uintptr, out *displayRow) uint8 {
		calls[mode]++
		return lib.displayLines(rows, target, base, annotation, mode, out)
	}
	for _, tc := range []struct{ name, lrc, trans, yrc, roman string }{
		{"ties and reach", "[00:02]第一句\n[00:04]second line\n[00:04]third line\n[00:10]last", "[00:03]equal distance\n[00:04]earlier tie\n[00:08.500]out of reach", "", "[00:04]first\n[00:04]occupied"},
		{"through line-timed words", "[00:00]Verse one\n[00:03]Verse two\n[00:09]last", "[00:00]recovered\n[00:03]already used\n[00:09.1]ending", "[3000,400](3000,180,0)Verse (3200,200,0)one\n[6000,500](6000,500,0)Verse two\n[12000,800](12020,710,0)last", "[00:05.25]verse two"},
		{"shifted translation", "[00:01]A\n[00:05]Ｂ!", "[00:01]甲\n[00:05]乙", "[9000,300](9000,200,0)A\n[13000,700](13000,650,0)b", "[00:09]ēi"},
		{"empty timestamps and bytes", "[00:01]A\xff\n[00:02]  \n[00:03]B", "[00:01]T\xfe", "[40,50](40,50,0) ", "[00:03]R\xfd"},
		{"overflow", "[9223372036854775808:99999999999999999999.123]A\n[00:02]B", "[00:02]译", "malformed", "[00:02]拼"},
		{"no usable lines", "[00:02]   ", "[00:02]empty", "[17,0]", "[00:02]r"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			build := func() []Line { return AddRoman(Build(tc.lrc, tc.trans, tc.yrc), tc.roman) }
			nativeLyrics.Store(nil)
			want := build()
			nativeLyrics.Store(&counted)
			if got := build(); !reflect.DeepEqual(got, want) {
				t.Fatalf("native %+v, fallback %+v", got, want)
			}
		})
	}
	if calls[buildPlain] == 0 || calls[buildTimed] == 0 || calls[buildRoman] == 0 {
		t.Fatalf("missing native display mode: %v", calls)
	}
}

// Adding romanization mutates the nearest line in place even with unsorted rows and ties.
func TestRustAddRomanInPlace(t *testing.T) {
	lib := useTestRustLyrics(t)
	lines := []Line{
		{At: 4 * time.Second, End: 5 * time.Second, Text: "sing", Timed: true, Words: []Word{{"sing", 4 * time.Second, 4700 * time.Millisecond}}},
		{At: 2 * time.Second, Text: "second", Roman: "existing"},
		{At: 8 * time.Second, Text: "edge", Translation: "翻译"},
		{At: math.MinInt64, Text: "unusual clock"},
	}
	const roman = "[00:03]tie\n[00:04]occupied\n[00:02]replace\n[00:09.5]boundary\n[00:00]wrap"
	nativeLyrics.Store(nil)
	originalWord := &lines[0].Words[0]
	baseline := slices.Clone(lines)
	baseline[0].Words = slices.Clone(baseline[0].Words)
	want := AddRoman(baseline, roman)
	nativeLyrics.Store(lib)
	got := AddRoman(lines, roman)
	if &got[0] != &lines[0] || &got[0].Words[0] != originalWord || !reflect.DeepEqual(got, want) ||
		got[0].Roman != "tie" || got[1].Roman != "existing" || got[2].Roman != "" || got[3].Roman != "wrap" {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// Transferring foreign annotations preserves row order and word timing, including when the slices overlap.
func TestRustKeepDisplayText(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.keepText == nil {
		t.Fatal("missing native annotation transfer")
	}
	counted := *lib
	var calls [2]int
	counted.keepText = func(rows *alignRow, flags *byte, target, from uintptr, translations uint8, out *annotationSources) uint8 {
		calls[translations]++
		return lib.keepText(rows, flags, target, from, translations, out)
	}
	base := []Line{
		{At: time.Second, Text: "a", Translation: "old", Roman: "kept", Timed: true, Words: []Word{{"a", time.Second, 2 * time.Second}}},
		{At: 4 * time.Second, Text: "b", Translation: "old b"},
		{At: 12 * time.Second, Text: "absent", Translation: "unmatched", Roman: "local"},
	}
	source := []Line{{At: 7 * time.Second, Text: "b", Roman: "bee"}, {At: 4 * time.Second, Text: "a", Translation: "译", Roman: "ay"}}
	for _, tc := range []struct {
		name         string
		run          func([]Line, []Line) []Line
		source       []Line
		wantT, wantR []string
	}{
		{"replace translations", KeepTranslations, source, []string{"译", "", ""}, []string{"kept", "bee", "local"}},
		{"only roman", KeepRoman, source, []string{"old", "old b", "unmatched"}, []string{"kept", "bee", "local"}},
		{"no incoming translations", KeepTranslations, source[:1], []string{"old", "old b", "unmatched"}, []string{"kept", "bee", "local"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := slices.Clone(base)
			before := slices.Clone(tc.source)
			nativeLyrics.Store(nil)
			want := tc.run(slices.Clone(base), tc.source)
			nativeLyrics.Store(&counted)
			got := tc.run(input, tc.source)
			if &got[0] != &input[0] || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(tc.source, before) {
				t.Fatalf("got %+v, want %+v, source %+v", got, want, tc.source)
			}
			for i := range got {
				if got[i].Translation != tc.wantT[i] || got[i].Roman != tc.wantR[i] {
					t.Fatalf("unexpected annotations on row %d: %+v", i, got[i])
				}
			}
			if got := tc.run(nil, tc.source); got != nil {
				t.Fatalf("nil target changed: %+v", got)
			}
		})
	}
	if calls[0] == 0 || calls[1] == 0 {
		t.Fatalf("missing annotation transfer mode: %v", calls)
	}
	for _, transfer := range []func([]Line, []Line) []Line{KeepTranslations, KeepRoman} {
		for _, shift := range []int{-1, 0, 1} {
			run := func(engine *lyricsLibrary) []Line {
				nativeLyrics.Store(engine)
				lines := slices.Clone(base)
				i, j := max(shift, 0), max(-shift, 0)
				transfer(lines[i:i+2], lines[j:j+2])
				return lines
			}
			want := run(nil)
			if got := run(&counted); !reflect.DeepEqual(got, want) {
				t.Fatalf("overlap %d: got %+v, want %+v", shift, got, want)
			}
		}
	}
}

// A bad later source index or an attempt to replace existing romanization leaves earlier rows untouched.
func TestRustDisplayPlanRejectsPartialWrites(t *testing.T) {
	lib := useTestRustLyrics(t)
	input := []Line{{Text: "A", Translation: "old A"}, {At: time.Second, Text: "B", Translation: "old B", Roman: "existing"}}
	source := []Line{{Text: "A", Translation: "译甲", Roman: "a"}, {At: time.Second, Text: "B", Roman: "b"}}
	for _, invalid := range []annotationSources{{translation: 2, roman: -1}, {translation: 1, roman: -1}, {translation: -2, roman: 1}} {
		bad := *lib
		bad.keepText = func(_ *alignRow, _ *byte, to, _ uintptr, _ uint8, out *annotationSources) uint8 {
			plan := unsafe.Slice(out, to)
			plan[0] = annotationSources{translation: 0, roman: 0}
			plan[1] = invalid
			return 1
		}
		nativeLyrics.Store(&bad)
		lines := slices.Clone(input)
		if nativeKeepText(lines, source, true) || !reflect.DeepEqual(lines, input) {
			t.Fatalf("accepted or partly applied keep plan ending in %+v: %+v", invalid, lines)
		}
		got := KeepTranslations(lines, source)
		if got[0].Translation != "译甲" || got[1].Translation != "" || got[0].Roman != "a" || got[1].Roman != "existing" {
			t.Fatalf("fallback: %+v", got)
		}
	}
	bad := *lib
	bad.displayLines = func(_ *alignRow, target, _, _, _ uintptr, out *displayRow) uint8 {
		plan := unsafe.Slice(out, target)
		plan[0] = displayRow{end: 4 * time.Second, note: 0}
		plan[1] = displayRow{end: 7 * time.Second, note: 2}
		return 1
	}
	nativeLyrics.Store(&bad)
	lines := slices.Clone(input)
	if nativeDisplayPlan(lines, nil, source, buildPlain) || !reflect.DeepEqual(lines, input) {
		t.Fatalf("accepted or partly applied invalid display plan: %+v", lines)
	}
}
