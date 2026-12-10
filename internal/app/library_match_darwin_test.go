package app

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"testing"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/netease"
)

func matchTrack(id, duration int64, title, artist string) netease.Track {
	return netease.Track{ID: id, Duration: duration, Name: title, Artists: []netease.Artist{{Name: artist}}}
}

// Both versions of the index must resolve the same file when tracks collide by ID, folded name or duration.
func TestLibraryMatchFiles(t *testing.T) {
	restoreLibrarySymbolsAfterTest(t)
	for _, mode := range []string{"Go", "Rust"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "Rust" {
				dir := os.Getenv("CLOUDY_TEST_LIBRARY_RESOURCES")
				if dir == "" {
					t.Skip("set CLOUDY_TEST_LIBRARY_RESOURCES to the bundled library")
				}
				if err := loadNativeLibrary(dir); err != nil {
					t.Fatal(err)
				}
			} else if err := loadNativeLibrary(t.TempDir()); err == nil {
				t.Fatal("unexpected library in empty directory")
			}
			a := &app{}
			file := func(path string, id, ms int64, title, artist string) download.Item {
				return download.Item{Path: path, Track: matchTrack(id, ms, title, artist)}
			}
			a.lib.items = []download.Item{
				file("", 15, 0, "", ""), file("id-first", 15, 10, "Ｘ", "A"),
				file("id-later", 15, 10, "X", "A"),
				file("outside", -2, 12001, "云Ｓ ＯＮｇ", "İ乐"),
				file("first-fit", -3, 12000, "云 S O n g", "İ乐"),
				file("exact-fit", -4, 10000, "云Song", "i乐"),
				file("unknown", -5, 10000, "K", "未 知　歌手"),
				file("unknown-duration", -6, 0, "No duration", "A"),
				file("old-bytes", -7, 10000, "\xff A", "B"),
				file("embedded-nul", -8, 10000, "x\x00y", "z"),
			}
			a.dl.items = []download.Item{
				file("download-tie", -9, 10000, "云Song", "i乐"), file("download-name", -10, 8000, "Only downloaded", "artist"),
			}
			for i := range 300 {
				a.lib.items = append(a.lib.items, file(fmt.Sprintf("other%d", i), int64(200+i), 1234, "", ""))
			}
			a.dl.files.Store(map[int64]string{16: "download-id"})
			a.settings.PreferLocal = true
			a.noteLocalFiles()
			idx := a.localFiles.Load().(*localIndex)
			if (idx.native != nil) != (mode == "Rust") {
				t.Fatalf("unexpected %s index implementation", mode)
			}
			// The published snapshot owns its paths and survives replacement of its source rows.
			a.lib.items[1].Path = "later ID"
			a.lib.items[4].Path = "later name"
			for _, tc := range []struct {
				track netease.Track
				want  string
			}{
				{matchTrack(16, 10000, "云Song", "İ乐"), "download-id"},
				{matchTrack(15, 10000, "云Song", "İ乐"), "id-first"},
				{matchTrack(7, 10000, "云ＳＯＮＧ", "I 乐"), "first-fit"},
				{matchTrack(7, 7999, "云Song", "i乐"), ""},
				{matchTrack(7, 10000, "K", "未知歌手"), ""},
				{matchTrack(7, 1, "No duration", "A"), ""},
				{matchTrack(7, 0, "云Song", "i乐"), ""},
				{matchTrack(7, 10000, "\uFFFDA", "B"), "old-bytes"},
				{matchTrack(7, 10000, "x", "y\x00z"), "embedded-nul"},
				{matchTrack(7, 10000, "only downloaded", "artist"), "download-name"},
				{matchTrack(7, 10, "X", "A"), ""},
			} {
				if got := a.localFileFor(tc.track); got != tc.want {
					t.Fatalf("track %d %q %q (%d ms): got %q, want %q", tc.track.ID, tc.track.Name, tc.track.Artists[0].Name, tc.track.Duration, got, tc.want)
				}
			}
			a.settings.PreferLocal = false
			a.noteLocalFiles()
			if got := a.localFileFor(matchTrack(7, 10000, "云Song", "i乐")); got != "" {
				t.Fatalf("name lookup with preference off returned %q", got)
			}
			if got := a.localFileFor(matchTrack(15, 0, "", "")); got != "later ID" {
				t.Fatalf("rebuilt ID index returned %q", got)
			}
		})
	}
}

// Playback workers can keep querying while scans publish replacement indexes and the GC retires old snapshots.
func TestLibraryMatchConcurrentRebuild(t *testing.T) {
	dir := os.Getenv("CLOUDY_TEST_LIBRARY_RESOURCES")
	if dir == "" {
		t.Skip("set CLOUDY_TEST_LIBRARY_RESOURCES to the bundled library")
	}
	restoreLibrarySymbolsAfterTest(t)
	if err := loadNativeLibrary(dir); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.settings.PreferLocal = true
	a.lib.items = make([]download.Item, 300)
	for i := range a.lib.items {
		a.lib.items[i] = download.Item{Track: matchTrack(-1, 32000, fmt.Sprintf("song%d", i), "artist"), Path: "A"}
	}
	a.noteLocalFiles()
	if idx := a.localFiles.Load().(*localIndex); idx.native == nil {
		t.Fatal("native lookup missing")
	}
	query := matchTrack(88, 32000, "SONG0", "Artist")
	stop := make(chan struct{})
	var started, readers sync.WaitGroup
	for range 3 {
		started.Add(1)
		readers.Go(func() {
			first := true
			for {
				got := a.localFileFor(query)
				if first {
					started.Done()
					first = false
				}
				if got != "A" && got != "B" {
					t.Errorf("concurrent lookup returned %q", got)
					return
				}
				select {
				case <-stop:
					return
				default:
				}
			}
		})
	}
	started.Wait()
	for i := range 24 {
		a.lib.items[0].Path = []string{"A", "B"}[i%2]
		a.noteLocalFiles()
		if i%6 == 0 {
			runtime.GC()
		}
	}
	close(stop)
	readers.Wait()
}
