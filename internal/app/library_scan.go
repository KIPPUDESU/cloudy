package app

import (
	"os"
	"path/filepath"
	"slices"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/local"
)

const (
	libraryScanNew       = -1
	libraryScanDuplicate = -2
	libraryScanMinPaths  = 256
	libraryScanBatchSize = 16 // the scan's progress interval
)

// planLibraryScan keeps the first spelling found in the folders and pairs it
// with the last matching row in the saved index. A negative source is new.
func planLibraryScan(indexed []download.Item, paths []string) ([]string, []int) {
	if len(paths) == 0 {
		return paths, nil
	}
	keys := make([]string, 0, len(indexed)+len(paths))
	for i := range indexed {
		keys = append(keys, downloadPathKey(indexed[i].Path))
	}
	for _, path := range paths {
		keys = append(keys, downloadPathKey(path))
	}
	sources := make([]int, len(paths))
	if len(paths) < libraryScanMinPaths || !tryNativeLibraryScanPaths(keys, len(indexed), sources) {
		byPath := make(map[string]int, max(len(indexed), len(paths)))
		for i, key := range keys[:len(indexed)] {
			byPath[key] = i
		}
		for i, key := range keys[len(indexed):] {
			src, ok := byPath[key]
			if !ok {
				src = libraryScanNew
			}
			sources[i] = src
			byPath[key] = libraryScanDuplicate
		}
	}
	kept := 0
	for i, src := range sources {
		if src != libraryScanDuplicate {
			paths[kept], sources[kept] = paths[i], src
			kept++
		}
	}
	return paths[:kept], sources[:kept]
}

// scanLibrary reads the songs in dirs and below them. The first folder that
// cannot be read is reported; the others are read all the same.
func scanLibrary(dirs []string, indexed []download.Item, artDir string, progress func(done, all int)) ([]download.Item, error) {
	result := readLibraryFolders(dirs, indexed, artDir, progress)
	return result.items, result.err
}

type libraryScanResult struct {
	items, offline []download.Item
	err            error
}

// A failed root may be an unplugged drive. Keep its last metadata for the
// next scan; only files found on this scan enter the playable catalog.
func readLibraryFolders(dirs []string, indexed []download.Item, artDir string, progress func(done, all int)) libraryScanResult {
	var result libraryScanResult
	var paths, unavailable, scanned []string
	for _, dir := range dirs {
		found, err := local.Paths(dir)
		if err != nil {
			unavailable = append(unavailable, downloadPathKey(dir))
			if result.err == nil {
				result.err = err
			}
			continue
		}
		scanned = append(scanned, dir)
		paths = append(paths, found...)
	}
	bulk := len(paths) >= libraryScanMinPaths
	paths, sources := planLibraryScan(indexed, paths)
	out := make([]download.Item, 0, len(paths))
	var batch libraryScanBatch
	for start := 0; start < len(paths); start += libraryScanBatchSize {
		if progress != nil {
			progress(start, len(paths))
		}
		end := min(start+libraryScanBatchSize, len(paths))
		out = batch.read(out, paths[start:end], indexed, sources[start:end], artDir, bulk)
	}
	if progress != nil {
		progress(len(paths), len(paths))
	}
	// A drive can disappear after traversal but before the final batch's stat.
	for _, dir := range scanned {
		if _, err := os.Stat(dir); err != nil {
			unavailable = append(unavailable, downloadPathKey(dir))
			if result.err == nil {
				result.err = err
			}
		}
	}
	result.items = out
	if len(unavailable) != 0 {
		// A reachable overlapping root can still have supplied a valid row.
		seen := make(map[string]bool, len(out))
		result.items = out[:0]
		for _, item := range out {
			key := downloadPathKey(item.Path)
			seen[key] = true
			if libraryContains(unavailable, key) {
				if _, err := os.Stat(item.Path); err != nil {
					result.offline = append(result.offline, item)
					continue
				}
			}
			result.items = append(result.items, item)
		}
		// Old index snapshots can repeat a path. As on an ordinary scan,
		// keep the last cached row for a key.
		retained := len(result.offline)
		for _, it := range slices.Backward(indexed) {
			key := downloadPathKey(it.Path)
			if !seen[key] && libraryContains(unavailable, key) {
				seen[key] = true
				result.offline = append(result.offline, it)
			}
		}
		slices.Reverse(result.offline[retained:])
	}
	return result
}

// libraryContains compares canonical paths using the host's directory rules.
func libraryContains(roots []string, path string) bool {
	if !filepath.IsAbs(path) {
		path = downloadPathKey(path)
	}
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			root = downloadPathKey(root)
		}
		if pathWithin(root, path) {
			return true
		}
	}
	return false
}

type libraryScanBatch struct {
	stamps libraryScanStamps
	reuse  [libraryScanBatchSize]byte
	info   [libraryScanBatchSize]os.FileInfo
}

// Inspect one progress interval at a time so later files are checked when the
// scanner reaches them. Keep the native buffers across intervals.
func (b *libraryScanBatch) read(out []download.Item, paths []string, indexed []download.Item, sources []int, artDir string, bulk bool) []download.Item {
	for i, path := range paths {
		b.info[i], _ = os.Stat(path)
	}
	native := bulk && b.stamps.tryReuse(indexed, sources, b.info[:len(paths)], b.reuse[:len(paths)])
	for i, path := range paths {
		info := b.info[i]
		if info == nil {
			continue
		}
		if src := sources[i]; src >= 0 {
			it := &indexed[src]
			reuse := b.reuse[i] == 1
			if !native {
				reuse = it.Numbered && it.Keyed && it.Grouped && it.Size == info.Size() && it.At.Equal(info.ModTime())
			}
			if reuse {
				item := *it
				item.Path = path
				out = append(out, item)
				continue
			}
		}
		s, err := local.Read(path)
		if err == nil {
			out = append(out, download.Item{Track: downloadFileTrack(*s, artDir), Path: path, Size: info.Size(), At: info.ModTime(), Numbered: true, Keyed: true, Grouped: true})
		}
	}
	return out
}
