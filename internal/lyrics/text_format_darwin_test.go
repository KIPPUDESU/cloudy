package lyrics

import (
	"reflect"
	"strings"
	"testing"
)

// The local file reader recognizes all timed grammars, preserves plain input
// and falls back for old libraries and invalid bytes without losing text.
func TestRustFromTextFormat(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.detectFormat == nil {
		t.Fatal("missing lyric format classifier")
	}
	for _, tc := range []struct {
		text   string
		format textFormat
	}{
		{"[Chorus] 夜色\r\n\r\n　晚风", formatPlain},
		{"[０:０５]全角数字 <0:01>不是行", formatPlain},
		{"[00:01.]错 [02:40.12 损坏", formatPlain},
		{"\u0085[0:1:007]原词\r\n[0:1]\r\n", formatLRC},
		{"[0:01]普通\n<0:00.3>在另一个物理行", formatWordLRC},
		{"[0:01]<0:00:03>风 <1:59>\n[0:03]停", formatWordLRC},
		{"[45,30]\r\n(45,6,0)x\n[0:1]LRC", formatLRC},
		{"[0:01]<0:02>先\r\n　[45,30](45,6,0)x", formatYRC},
		{"x[45,30](45,6,0)x\n[0:1]LRC", formatLRC},
		{"[3,1](3,0,0)", formatYRC},
		{"[0:0." + strings.Repeat("9", 100) + "]x", formatLRC},
		{"[0,1]\x00(0,1,40000)~", formatYRC},
	} {
		if got := nativeTextFormat(tc.text); got != tc.format {
			t.Fatalf("%q: native format %d, want %d", tc.text, got, tc.format)
		}
		if got := detectTextFormatGo(tc.text); got != tc.format {
			t.Fatalf("%q: fallback format %d, want %d", tc.text, got, tc.format)
		}
		nativeLyrics.Store(nil)
		want := FromText(tc.text)
		nativeLyrics.Store(lib)
		if got := FromText(tc.text); !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: native rows %+v, want %+v", tc.text, got, want)
		}
	}
	bad := "[0:0]a\xff\x00"
	if got := nativeTextFormat(bad); got != 0 {
		t.Fatalf("invalid UTF-8: classifier returned %d", got)
	}
	for _, classifier := range []func(*byte, uintptr) uint32{lib.detectFormat, nil, func(*byte, uintptr) uint32 { return 99 }} {
		stub := *lib
		stub.detectFormat = classifier
		nativeLyrics.Store(&stub)
		if got := FromText(bad); len(got) != 1 || got[0].Text != "a\xff\x00" {
			t.Fatalf("lost invalid bytes in fallback: %+v", got)
		}
	}
}
