//go:build darwin

package lyrics

import (
	"reflect"
	"strings"
	"testing"
)

const ttmlSong = `<?xml version="1.0" encoding="UTF-8"?>
<tt xmlns="http://www.w3.org/ns/ttml" xmlns:ttm="http://www.w3.org/ns/ttml#metadata">
<head><metadata><ttm:agent xml:id="v1" type="person"/></metadata></head>
<body><div><p ttm:agent="v1" begin="01:05.25" end="01:08.2">
<span begin="65.25s" end="66s">山&amp;海</span> <span begin="66" end="01:08.5">🌙</span>
<span ttm:role="x-translation" xml:lang="en"> mountains &amp; sea </span>
<span ttm:role="x-bg"><span begin="66" end="67">背景</span></span></p>
<p><span begin="1:02:03.5" end="1:02:05">天明</span><span ttm:role="x-roman">tiānmíng</span></p>
</div></body></tt>`

// The AMLL entry point dispatches one document to Rust and preserves timing, roles and spacing.
func TestRustTTML(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.decodeTTML == nil {
		t.Fatal("TTML parser missing")
	}
	counted, calls := *lib, 0
	counted.decodeTTML = func(data *byte, size uintptr, length *uintptr) *byte {
		calls++
		return lib.decodeTTML(data, size, length)
	}
	nativeLyrics.Store(&counted)
	for _, doc := range []string{
		ttmlSong,
		`<tt><p><span begin="1" end="2">甲<span>内</span> 后</span>
<span role="x-bg"><span role="x-translation">译<span>不入译</span>文</span></span>
<span role="x-translation">二</span><span role="x-roman">拼音</span></p></tt>`,
		"<tt><p><span begin='2' end='3'>a\r\nb&#xD;<![CDATA[c&d]]></span>  <!--gap-->x<?z test?>　\r<span begin='3' end='4'/>!</p></tt>",
		`<x:tt xmlns:x="urn:tt" xmlns:t="urn:other"><x:p><x:span t:begin="1.2" begin="4" end="+2e1">词</x:span></x:p></x:tt>`,
		`<tt><p>没有逐字时间</p><p><span begin="0" end="1">　</span></p></tt>`,
	} {
		doc := []byte(doc)
		want := parseTTMLGo(doc)
		before := calls
		if got := ParseTTML(doc); calls != before+1 || !reflect.DeepEqual(got, want) {
			t.Fatalf("public parser made %d native calls and returned %#v; want %#v", calls-before, got, want)
		}
		if got, ok := parseNativeTTML(doc); !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("native parser returned (%#v, %v); want %#v for %s", got, ok, want, doc)
		}
	}
}

// Partial XML and the Go decoder's lenient clock and entity syntax survive a native rejection.
func TestRustTTMLFallback(t *testing.T) {
	useTestRustLyrics(t)
	for _, doc := range []string{
		strings.Replace(ttmlSong, "</div>", "</broken>", 1),
		strings.Replace(ttmlSong, "65.25s", "0x1p+5", 1),
		strings.Replace(ttmlSong, "65.25s", "NaN", 1),
		// Go fuses the multiply/add on arm64; these fields differ by one nanosecond on Intel.
		strings.Replace(ttmlSong, "65.25s", "9113.778358680467:18.573787496967643", 1),
		strings.Replace(ttmlSong, "<body>", "<body xmlns:🌙='urn:moon'>", 1),
		strings.Replace(ttmlSong, "山&amp;海", "山&unknown;海", 1),
		strings.Replace(ttmlSong, "UTF-8", "ISO-8859-1", 1),
		strings.Replace(ttmlSong, "山&amp;海", "bad\xff", 1),
		`<!DOCTYPE tt [<!ENTITY local "value">]><tt><p><span begin="1" end="2">&local;</span></p></tt>`,
		`<p xmlns:begin="9" end="10"><span begin="2" end="3">歌</span></p>`,
	} {
		doc := []byte(doc)
		if _, ok := parseNativeTTML(doc); ok {
			t.Fatalf("expected fallback for %s", doc)
		}
		if got, want := ParseTTML(doc), parseTTMLGo(doc); !reflect.DeepEqual(got, want) {
			t.Fatalf("fallback returned %#v; want %#v for %s", got, want, doc)
		}
	}
	// Earlier versions of the library did not export a TTML entry point.
	nativeLyrics.Store(&lyricsLibrary{})
	if got, want := ParseTTML([]byte(ttmlSong)), parseTTMLGo([]byte(ttmlSong)); !reflect.DeepEqual(got, want) {
		t.Fatalf("without TTML symbol: %#v; want %#v", got, want)
	}
}
