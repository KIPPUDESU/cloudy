package local

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"

	"github.com/ebitengine/purego"
	"netease-music-mygo/internal/native"
)

// Native extraction and source matching preserve Go's path bytes, encodings and SYLT line grouping.
func TestLibraryLyricSources(t *testing.T) {
	dir := os.Getenv("CLOUDY_TEST_LIBRARY_RESOURCES")
	if dir == "" {
		t.Skip("set CLOUDY_TEST_LIBRARY_RESOURCES to the Rust library resources")
	}
	h, err := native.OpenLibrary(dir, "libcloudy_library.dylib")
	if err != nil {
		t.Fatal(err)
	}
	prevPlan, prevFrame := lyricPlanFn.Load(), id3LyricsFn.Load()
	defer func() { lyricPlanFn.Store(prevPlan); id3LyricsFn.Store(prevFrame); purego.Dlclose(h) }()
	if !RegisterNativeLyricSources(h) || lyricPlanFn.Load() == 0 || id3LyricsFn.Load() == 0 {
		t.Fatal("bundled library is missing the lyric operations")
	}
	for _, tc := range []struct {
		path    string
		id      int64
		order   [3]LyricSource
		sidecar string
	}{
		{"", -1, [3]LyricSource{}, ""},
		{"", 1, [3]LyricSource{OnlineLyrics}, ""},
		{"/dots.dir/song", 1, [3]LyricSource{OnlineLyrics, SidecarLyrics, EmbeddedLyrics}, "/dots.dir/song.lrc"},
		{"/a/.音楽", -1, [3]LyricSource{SidecarLyrics, EmbeddedLyrics}, "/a/.lrc"},
		{"/a/曲\xff live.x.flac", 0, [3]LyricSource{SidecarLyrics, EmbeddedLyrics}, "/a/曲\xff live.x.lrc"},
	} {
		if _, ok := nativeLyricPlan(tc.path, tc.id); !ok {
			t.Fatalf("native path plan declined %q", tc.path)
		}
		order, side := LyricSources(tc.path, tc.id)
		if order != tc.order || side != tc.sidecar {
			t.Fatalf("%q, id %d => %v %q", tc.path, tc.id, order, side)
		}
	}
	plain := [][]byte{
		{3, 'e', 'n', 'g', 0, ' ', 0xc3, 0xa9, ' ', 0},
		{0, 'd', 'e', 'u', 0, 0xff, ' ', 0},
		{1, 'z', 'h', 'o', 0, 0, 0xfe, 0xff, 0x4e, 0x2d, 0x65, 0x87, 0},
		{2, 'e', 'n', 'g', 0, 0, 0x2d, 0x4e, 0, 0},
		{1, 'e', 'n', 'g', 0, 0, 0xff, 0xfe, 0x00, 0xd8},
		{3, 'e', 'n', 'g', 'b', 'a', 'd'},
	}
	for _, frame := range plain {
		got, ok := nativeID3Lyrics(frame, false)
		if want := readUSLTGo(frame); !ok || got != want {
			t.Fatalf("USLT %x: %q, accepted %t, want %q", frame, got, ok, want)
		}
	}
	var synced bytes.Buffer
	synced.Write([]byte{3, 'z', 'h', 'o', 2, 1, 0})
	for i, txt := range []string{"夜", "曲", "\r\n第", "二\n行", "\n", "再见"} {
		synced.WriteString(txt)
		synced.WriteByte(0)
		binary.Write(&synced, binary.BigEndian, uint32(i*321))
	}
	synced.WriteString("truncated")
	got, ok := nativeID3Lyrics(synced.Bytes(), true)
	if want := readSYLTGo(synced.Bytes()); !ok || got != want {
		t.Fatalf("SYLT %q (accepted %t), want %q", got, ok, want)
	}
	// A raw frame with invalid UTF-8 must retain the bytes of the old Go decoder.
	raw := []byte{3, 'e', 'n', 'g', 0, 0xff}
	if got := readUSLT(raw); got != "\xff" {
		t.Fatalf("invalid UTF-8 frame changed: %q", got)
	}
}
