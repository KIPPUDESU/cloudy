package player

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/netease"
)

// Playback and export try each usable source in order and retain the network error only when none has lyrics.
func TestLibraryLyricSourcePriority(t *testing.T) {
	checkLibraryLyricSourcePriority(t)
}

func checkLibraryLyricSourcePriority(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	// A small ID3v2.3 tag carrying exactly one USLT frame.
	body := append([]byte{3, 'e', 'n', 'g', 0}, []byte("[00:00.10]embedded")...)
	frame := append([]byte{'U', 'S', 'L', 'T', 0, 0, 0, byte(len(body)), 0, 0}, body...)
	music := append([]byte{'I', 'D', '3', 3, 0, 0, 0, 0, 0, byte(len(frame))}, frame...)
	audio := make([]byte, 417)
	copy(audio, []byte{0xff, 0xfb, 0x90, 0x00})
	music = append(music, audio...)
	path := filepath.Join(dir, "song.album.mp3")
	if err := os.WriteFile(path, music, 0600); err != nil {
		t.Fatal(err)
	}
	side := filepath.Join(dir, "song.album.lrc")
	if err := os.WriteFile(side, []byte("[00:00.10]sidecar"), 0600); err != nil {
		t.Fatal(err)
	}
	previous := OwnLyrics
	t.Cleanup(func() { OwnLyrics = previous })
	tr := netease.Track{ID: 10, LocalPath: path}
	apiErr := errors.New("offline")
	useOwn, online := true, true
	calls := 0
	OwnLyrics = func(netease.Track) []lyrics.Line {
		if useOwn {
			return []lyrics.Line{{Text: "chosen"}}
		}
		return nil
	}
	api := func(int64) (netease.LyricTexts, error) {
		calls++
		if online {
			return netease.LyricTexts{LRC: "[00:00.10]online"}, nil
		}
		return netease.LyricTexts{}, apiErr
	}
	check := func(want string, wantCalls int) {
		t.Helper()
		ls, err := FetchLyrics(tr, api)
		if err != nil || len(ls) == 0 || ls[0].Text != want || calls != wantCalls {
			t.Fatalf("got %+v, %v, %d requests; want %q, %d", ls, err, calls, want, wantCalls)
		}
	}
	check("chosen", 0)
	useOwn = false
	check("online", 1)
	online = false
	check("sidecar", 2)
	tr.ID = -10
	check("sidecar", 2)
	if err := os.WriteFile(side, []byte("   \r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check("embedded", 2)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	tr.ID = 10
	ls, err := FetchLyrics(tr, api)
	if len(ls) != 0 || !errors.Is(err, apiErr) {
		t.Fatalf("empty sources lost the API failure: %v, %v", ls, err)
	}
}
