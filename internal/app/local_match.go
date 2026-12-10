package app

import (
	"iter"
	"os"
	"time"
	"unicode"
	"unicode/utf8"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/netease"
)

// localIndex is what the player looks a NetEase song up in, to play it from
// a file the listener has rather than from the network (#84): the local
// music folders' files that say which NetEase song they are, by its ID, and
// with PreferLocal, every file of theirs that does not, by its title and
// first artist. The downloads' own are a.dl.files.
type localIndex struct {
	native *nativeLocalMatch
	ids    map[int64]string
	byName map[string][]localCandidate
}

// localCandidate is a file a song might be, and how long it plays.
type localCandidate struct {
	path     string
	duration int64 // milliseconds
}

// localMatchSlack is how far apart a file and a song may run and still be
// taken for one another: a live take or a remix of the same name runs
// longer or shorter than that.
const localMatchSlack = 2000

// noteLocalFiles builds the index again, after the library, the downloads
// or the setting changed. On the main thread; the player reads it on its
// own.
func (a *app) noteLocalFiles() {
	entries := localMatchEntries(a.lib.items, a.dl.items, a.settings.PreferLocal)
	if native := buildNativeLocalMatch(entries); native != nil {
		a.localFiles.Store(&localIndex{native: native})
		return
	}
	idx := &localIndex{ids: map[int64]string{}}
	if a.settings.PreferLocal {
		idx.byName = map[string][]localCandidate{}
	}
	for tr, path := range entries {
		if tr.ID > 0 {
			if _, ok := idx.ids[tr.ID]; !ok {
				idx.ids[tr.ID] = path
			}
		} else if key := localMatchKey(*tr); key != "" {
			idx.byName[key] = append(idx.byName[key], localCandidate{path, tr.Duration})
		}
	}
	a.localFiles.Store(idx)
}

// Library ID matches are always eligible. Name matches visit the library before
// the downloads; a positive download ID already has its own playback index.
func localMatchEntries(library, downloads []download.Item, names bool) iter.Seq2[*netease.Track, string] {
	return func(yield func(*netease.Track, string) bool) {
		for source, items := range [2][]download.Item{library, downloads} {
			if source == 1 && !names {
				break
			}
			for i := range items {
				it := &items[i]
				if it.Path == "" || (it.Track.ID > 0 && source == 1) ||
					(it.Track.ID <= 0 && (!names || it.Track.Duration <= 0)) {
					continue
				}
				if !yield(&it.Track, it.Path) {
					return
				}
			}
		}
	}
}

// localFileFor is the file the song t plays from, or "" for the network: a
// download of it, a file of the local music folders that says it is the
// song, or, with PreferLocal, one by its title and first artist and as
// long. It is safe on any goroutine.
func (a *app) localFileFor(t netease.Track) string {
	if path := a.downloadedFile(t.ID); path != "" {
		return path
	}
	idx, _ := a.localFiles.Load().(*localIndex)
	if idx == nil {
		return ""
	}
	if idx.native != nil {
		return idx.native.fileFor(t)
	}
	if path := idx.ids[t.ID]; path != "" {
		return path
	}
	if idx.byName == nil || t.Duration <= 0 {
		return ""
	}
	for _, c := range idx.byName[localMatchKey(t)] {
		if c.duration > 0 && max(c.duration-t.Duration, t.Duration-c.duration) <= localMatchSlack {
			return c.path
		}
	}
	return ""
}

// localMatchKey is a song's title and first artist, as a file's tags and
// NetEase may each write them: in any case, full-width or not, spaced
// anyhow. "" without either.
func localMatchKey(t netease.Track) string {
	var buf [128]byte
	return string(appendLocalMatchKey(buf[:0], &t))
}

// Append directly to the bulk buffer. Keep Go's simple Unicode lowercase and
// its one replacement rune per invalid input byte identical on both backends.
func appendLocalMatchKey(buf []byte, t *netease.Track) []byte {
	if len(t.Artists) == 0 {
		return buf
	}
	start := len(buf)
	buf = appendLocalFold(buf, t.Name)
	if len(buf) == start {
		return buf
	}
	buf = append(buf, 0)
	artist := len(buf)
	buf = appendLocalFold(buf, t.Artists[0].Name)
	if len(buf) == artist || string(buf[artist:]) == "未知歌手" {
		return buf[:start]
	}
	return buf
}

func appendLocalFold(dst []byte, s string) []byte {
	for _, r := range s {
		switch {
		case r >= '！' && r <= '～':
			r -= 0xfee0
		case unicode.IsSpace(r):
			continue
		}
		dst = utf8.AppendRune(dst, unicode.ToLower(r))
	}
	return dst
}

// scanDownloadsSoon reads the download folder a while after the window
// opens, for the songs the listener put there since: they play from their
// files at once, the Downloads page not opened first (#84). Only a folder
// there already: none is made for it.
func (a *app) scanDownloadsSoon() {
	time.AfterFunc(6*time.Second, func() {
		a.post(func() {
			if a.dl.loaded {
				return
			}
			if info, err := os.Stat(a.downloadFolder()); err == nil && info.IsDir() {
				a.loadDownloads(true)
			}
		})
	})
}
