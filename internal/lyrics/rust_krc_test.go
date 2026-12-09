//go:build darwin

package lyrics

import (
	"encoding/base64"
	"reflect"
	"testing"
)

// Native KRC keeps unsung rows in the translation index and the file's original order.
func TestRustKRC(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.decodeKRC == nil {
		t.Fatal("missing native KRC parser")
	}
	lang := base64.StdEncoding.EncodeToString([]byte(`{"content":[{"type":1,"lyricContent":[[" 略 "],["　风","起 "],["月"]]}]}`))
	song := "[language:old]\n[0,20]no words\r\n[8000,20]<0,3,0>風<3,6,0>　<10,1,0>起\n[0,20]<0,3,0>🌙\n　[language:" + lang + "]extra"
	for name, input := range map[string]string{
		"translated mixed rows": song,
		"source without lyrics": "[language:" + lang + "]",
		"only silent rows":      "[0,40]<0,3,0>　<3,4,0>\n[0,2]bad",
		"bad last translation":  song + "\n[language:%]",
		"oversized timestamps":  "[99999999999999999999999999,5]<2,9223372036854775807,0>雪",
		"malformed word tags":   "[3,4]<bad<2,3,0><1,2,0>é\x00<bad>尾\n[２,３]<0,1,0>skip",
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := nativeKRC(input)
			if want := parseKRCGo(input); !ok || !reflect.DeepEqual(got, want) {
				t.Fatalf("native (%#v, %t), Go %#v", got, ok, want)
			}
		})
	}
	calls := 0
	counted := *lib
	counted.decodeKRC = func(data *byte, length uintptr, size *uintptr) *byte {
		calls++
		return lib.decodeKRC(data, length, size)
	}
	nativeLyrics.Store(&counted)
	got := ParseKRC(song)
	if calls != 1 || len(got) != 2 || got[0].Translation != "风起" || got[1].Translation != "月" {
		t.Fatalf("public parser made %d native calls, lines %+v", calls, got)
	}
	bad := "[0,50]<0,40,0>\xff"
	if got, want := ParseKRC(bad), parseKRCGo(bad); !reflect.DeepEqual(got, want) {
		t.Fatalf("invalid UTF-8: got %#v, want %#v", got, want)
	}
}

// A loaded library without the optional KRC entry point still reads downloaded lyrics.
func TestKRCWithoutNativeSymbol(t *testing.T) {
	previous := nativeLyrics.Swap(&lyricsLibrary{})
	t.Cleanup(func() { nativeLyrics.Store(previous) })
	const input = "[30,100]<5,10,0>雨"
	if got, want := ParseKRC(input), parseKRCGo(input); !reflect.DeepEqual(got, want) {
		t.Fatalf("old library: got %#v, want %#v", got, want)
	}
}
