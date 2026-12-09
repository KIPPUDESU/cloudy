//go:build darwin

package lyrics

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// Downloaded files keep their bytes and strip one BOM before the lyric parser reads them.
func TestRustKRCContainer(t *testing.T) {
	lib := useTestRustLyrics(t)
	if lib.unpackKRC == nil {
		t.Fatal("missing KRC container decoder")
	}
	const body = "[900,1000]<0,300,0>雨<300,700,0>后\r\n"
	for _, text := range []string{body, "\ufeff" + body, "\ufeff\ufeffx", "\ufeff", "ab\x00\xffcd", strings.Repeat("x", krcTextLimit-1)} {
		content := "　" + encodeKRC(text) + "\n"
		got, ok := nativeKRCText(content)
		if !ok || got != strings.TrimPrefix(text, "\ufeff") {
			t.Fatalf("decoded %d bytes, native=%t", len(text), ok)
		}
	}
	counted := *lib
	calls := 0
	counted.unpackKRC = func(p *byte, n uintptr, size *uintptr) *byte { calls++; return lib.unpackKRC(p, n, size) }
	nativeLyrics.Store(&counted)
	got, err := DecodeKRC(encodeKRC("\ufeff" + body))
	if err != nil || got != body || calls != 1 {
		t.Fatalf("calls=%d, text=%q, err=%v", calls, got, err)
	}
}

// Empty or oversized files, a broken stream and older libraries keep Go's size limit and errors.
func TestRustKRCContainerFallback(t *testing.T) {
	lib := useTestRustLyrics(t)
	content := encodeKRC("[100,200]<0,100,0>雪")
	damaged, _ := base64.StdEncoding.DecodeString(content)
	damaged[len(damaged)-1] ^= 1
	for _, c := range []string{
		"???", "a3JjMQ==", encodeKRC(""), encodeKRC(strings.Repeat("界a", krcTextLimit/4+1)),
		content[:8] + "\r\n" + content[8:], base64.StdEncoding.EncodeToString(damaged),
		base64.StdEncoding.EncodeToString(damaged[:len(damaged)-4]),
	} {
		if _, ok := nativeKRCText(c); ok {
			t.Fatal("unexpected native acceptance of fallback fixture")
		}
		got, err := DecodeKRC(c)
		want, werr := decodeKRCGo(c)
		if got != want || !sameKRCError(err, werr) {
			t.Fatalf("returned %d bytes (%v), want %d (%v)", len(got), err, len(want), werr)
		}
	}
	older := *lib
	older.unpackKRC = nil
	nativeLyrics.Store(&older)
	if got, err := DecodeKRC(content); err != nil || got != "[100,200]<0,100,0>雪" {
		t.Fatalf("old library returned %q, %v", got, err)
	}
}

func sameKRCError(got, want error) bool {
	if got == nil || want == nil {
		return got == want
	}
	return errors.Is(got, want) || got.Error() == want.Error()
}
