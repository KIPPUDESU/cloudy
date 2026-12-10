package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/netease"
)

// A rescan keeps cached metadata, rereads stale files and reports progress once per unique path.
func TestLibraryScanIncremental(t *testing.T) {
	libraryRescanFixture(t, 37)(t)
}

func libraryRescanFixture(t *testing.T, n int) func(*testing.T) {
	t.Helper()
	music, err := os.ReadFile(filepath.Join("..", "local", "testdata", "tagged.m4a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("album", 0o755); err != nil {
		t.Fatal(err)
	}
	art := t.TempDir()
	// "album" discovers the relative spelling first. The overlapping absolute
	// root finds the same files again. Only the first missing root is reported.
	dirs := []string{"missing-first", "album", root, "missing-last"}
	var indexed []download.Item
	want := make([]download.Item, n)
	for i := range want {
		path := filepath.Join("album", fmt.Sprintf("song-%04d.m4a", i))
		if err := os.WriteFile(path, music, 0o600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		it := download.Item{
			Path: path, At: info.ModTime().UTC(), Size: info.Size(),
			Numbered: true, Keyed: true, Grouped: true, Matched: true, Level: "lossless",
			Track: netease.Track{ID: int64(i + 1), Name: fmt.Sprintf("cached %d", i), Alias: []string{"from the index"}},
		}
		want[i] = it
		it.Path = filepath.Join(root, path)
		switch i {
		case 0:
			earlier := it
			earlier.Path = path
			earlier.Track.Name = "superseded"
			indexed = append(indexed, earlier)
		case 1:
			// Even an incomplete later row supersedes an earlier complete row.
			indexed = append(indexed, it)
			it.Numbered = false
		case 2:
			it.Keyed = false
		case 3:
			it.Grouped = false
		case 4:
			it.Size++
		case 5:
			it.At = it.At.Add(time.Nanosecond)
		case 6:
			continue // newly discovered song
		}
		indexed = append(indexed, it)
	}
	removed := want[0]
	removed.Path = filepath.Join(root, "gone.m4a")
	indexed = append(indexed, removed)
	return func(t *testing.T) {
		t.Helper()
		var progress []int
		got, err := scanLibrary(dirs, indexed, art, func(done, total int) {
			if total != n {
				t.Fatalf("progress total %d, want %d unique songs", total, n)
			}
			progress = append(progress, done)
		})
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) || pathErr.Path != dirs[0] {
			t.Fatalf("first unreadable directory: %v", err)
		}
		var checkpoints []int
		for done := 0; done < n; done += 16 {
			checkpoints = append(checkpoints, done)
		}
		if !slices.Equal(progress, append(checkpoints, n)) {
			t.Fatalf("progress checkpoints: %v", progress)
		}
		if len(got) != n {
			t.Fatalf("got %d songs, want %d", len(got), n)
		}
		for i, row := range got {
			if i < 1 || i > 6 {
				if !reflect.DeepEqual(row, want[i]) {
					t.Fatalf("reused song %d: got %+v, want %+v", i, row, want[i])
				}
				continue
			}
			if row.Path != want[i].Path || row.Size != want[i].Size || !row.At.Equal(want[i].At) ||
				!row.Numbered || !row.Keyed || !row.Grouped || row.Track.Name != "雨夜" ||
				row.Track.Album.Name != "测试专辑" || row.Matched {
				t.Fatalf("song %d should have been read from disk: %+v", i, row)
			}
		}
	}
}
