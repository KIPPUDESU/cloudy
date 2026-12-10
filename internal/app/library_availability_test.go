package app

import (
	"os"
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/netease"
)

// Unplugged roots retain their metadata across launches without offering missing files for playback.
func TestLibraryScanOfflineRestore(t *testing.T) {
	dir := t.TempDir()
	drive, away := filepath.Join(dir, "mount"), filepath.Join(dir, "unmounted")
	if err := os.Mkdir(drive, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(drive, "from disk.wav")
	if err := os.WriteFile(path, []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	start := func() *app {
		a := &app{}
		a.lib.index = filepath.Join(dir, "local-music.json")
		a.lib.artDir = dir
		a.settings.LocalFolders = []string{drive}
		a.loadLibrary(false)
		return a
	}
	move := func(from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	a := start()
	if len(a.lib.items) != 1 {
		t.Fatal("initial song missing")
	}
	a.lib.items[0].Track.Name, a.lib.items[0].Track.ID = "cached title", 2531
	a.setLibrary(a.lib.items)
	if err := a.saveLibrary(); err != nil {
		t.Fatal(err)
	}
	move(drive, away)
	a.loadLibrary(true)
	a = start()
	query := netease.Track{ID: 2531}
	if a.lib.err == "" || len(a.lib.items) != 0 || len(a.lib.tracks) != 0 || a.localFileFor(query) != "" {
		t.Fatalf("offline catalog offered an unavailable song, err %q", a.lib.err)
	}
	move(away, drive)
	a.loadLibrary(true)
	if len(a.lib.items) != 1 || a.lib.items[0].Track.Name != "cached title" || a.localFileFor(query) != path {
		t.Fatalf("reconnected index: %+v", a.lib.items)
	}
	newPath := filepath.Join(drive, "moved.wav")
	move(path, newPath)
	a.loadLibrary(true)
	if len(a.lib.items) != 1 || a.lib.items[0].Path != newPath || len(a.lib.offline) > 0 || a.localFileFor(query) != "" {
		t.Fatalf("moved song left a stale entry: %+v, offline %+v", a.lib.items, a.lib.offline)
	}
	move(drive, away)
	a.loadLibrary(true)
	a.settings.LocalFolders = nil
	a.loadLibrary(true)
	saved, err := a.libraryStore().Load()
	if err != nil || len(saved) != 0 {
		t.Fatalf("removed offline folder still persisted: %+v, %v", saved, err)
	}
}

// A root that disappears after enumeration cannot publish a partial or empty index over its saved metadata.
func TestLibraryScanUnplugDuringRead(t *testing.T) {
	base := t.TempDir()
	drive := filepath.Join(base, "music")
	if err := os.Mkdir(drive, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(drive, "music.wav")
	if err := os.WriteFile(path, []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	cached := download.Item{Track: netease.Track{Name: "cached", ID: 35}, Path: path}
	scanned := readLibraryFolders([]string{drive}, []download.Item{cached}, base, func(done, total int) {
		if done == 0 {
			if err := os.Rename(drive, filepath.Join(base, "disconnected")); err != nil {
				t.Fatal(err)
			}
		}
	})
	if scanned.err == nil || len(scanned.items) != 0 || len(scanned.offline) != 1 || scanned.offline[0].Track.ID != 35 {
		t.Fatalf("published after disconnect: %+v", scanned)
	}
}

// A download completing after its library folder was enumerated appears after the pending scan finishes.
func TestLibraryScanDownloadDuringRead(t *testing.T) {
	a := testDownloadApp(t)
	root := a.settings.DownloadFolder
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.LocalFolders = []string{root}
	a.lib.index = filepath.Join(t.TempDir(), "local-music.json")
	a.lib.artDir = t.TempDir()
	a.loadLibrary(false)
	a.lib.scanGen++
	a.lib.scanning = a.lib.scanGen
	beforeDownload := readLibraryFolders(a.settings.LocalFolders, nil, a.lib.artDir, nil)
	path := filepath.Join(root, "song.wav")
	if err := os.WriteFile(path, []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.finishDownload(download.Item{Track: netease.Track{ID: 25, Name: "download"}, Path: path}, nil)
	a.finishLibraryScan(a.lib.scanGen, beforeDownload)
	rows, err := a.libraryStore().Load()
	if err != nil || len(rows) != 1 || rows[0].Path != path || len(a.lib.tracks) != 1 || a.lib.tracks[0].LocalPath != path {
		t.Fatalf("download missing after old scan completed: %+v (%v)", rows, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	a.loadLibrary(true)
	rows, err = a.libraryStore().Load()
	if err != nil || len(rows) != 0 || len(a.lib.tracks) != 0 {
		t.Fatalf("deleted song remained in the library: %+v (%v)", rows, err)
	}
}
