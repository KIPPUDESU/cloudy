package app

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"testing"
	"time"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/netease"
)

func librarySortFixture(n int) []download.Item {
	paths := []string{"/音楽/a.flac", "/a", "/a\x00b", "/A", "/a\xff", "/音楽/A.flac", ""}
	zone := time.FixedZone("UTC+9", 9*3600)
	items := make([]download.Item, n)
	for i := range items {
		at := time.Unix(int64(i%3)-1, int64(i/3%2)).UTC()
		if i%2 != 0 {
			at = at.In(zone)
		}
		items[i] = download.Item{
			Path: paths[(i*5)%len(paths)], At: at, Size: int64(i * 17), Tagged: i%5 == 0,
			Track: netease.Track{ID: int64(i + 1), Name: fmt.Sprintf("track %d", i), Artists: []netease.Artist{{ID: int64(i + 9)}}},
		}
	}
	return items
}

func stableLibraryOrder(input []download.Item) []download.Item {
	want := slices.Clone(input)
	sort.SliceStable(want, func(i, j int) bool {
		if c := want[i].At.Compare(want[j].At); c != 0 {
			return c > 0
		}
		return want[i].Path < want[j].Path
	})
	return want
}

func checkLibraryRows(t *testing.T, got, want []download.Item) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d", len(got), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("index %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

// Sorting a catalog preserves complete rows and the order of duplicates, even for dates outside UnixNano's range.
func TestLibrarySortKeepsRows(t *testing.T) {
	items := librarySortFixture(1043)
	items[16].At = time.Date(1200, 1, 1, 0, 0, 0, 0, time.UTC)
	items[98].At = time.Date(2800, 1, 1, 0, 0, 0, 0, time.UTC)
	items[27].At = time.Unix(math.MaxInt64, 123)
	items[28].At = time.Unix(math.MinInt64, 123)
	want := stableLibraryOrder(items)
	sortDownloads(items)
	checkLibraryRows(t, items, want)
}

// Three sorted batches can interleave, including equal keys on either side of both joins.
func TestLibrarySortMergesIndexBatches(t *testing.T) {
	seconds := []int64{7, 5, 5, 2, 8, 5, 3, 1, 9, 5, 4}
	items := librarySortFixture(len(seconds))
	for i, second := range seconds {
		items[i].At = time.Unix(second, 0)
		items[i].Path = "/music/shared.flac"
	}
	want := stableLibraryOrder(items)
	sortDownloads(items)
	checkLibraryRows(t, items, want)
}
