package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Hidden to the tray, the window lets go of what it drew: the gallery's
// previews, the record's canvases, Now Playing's backdrop and a theme
// change's old window, which held hundreds of megabytes for hours.
// Minimized, it keeps them, being often back soon.
func TestReleaseViewsDropsWhatTheWindowDrew(t *testing.T) {
	a := newTestApp()
	a.pageGallery.thumbs = map[string]*pageThumb{"/pictures/a": {w: 480, h: 270}}
	a.an.labels[0].canvas = &ui.Canvas{}
	a.an.gram[0], a.an.gram[1] = &ui.Canvas{}, &ui.Canvas{}
	a.an.front, a.an.gramAt = 1, time.Now()
	a.backdropCache.canvas = &ui.Canvas{}
	a.releaseHidden(false)
	if len(a.pageGallery.thumbs) != 1 || a.backdropCache.canvas == nil || a.an.gram[0] == nil {
		t.Fatal("minimized: what the window drew went")
	}

	a.releaseHidden(true)
	if len(a.pageGallery.thumbs) != 0 {
		t.Errorf("hidden: %d previews kept", len(a.pageGallery.thumbs))
	}
	if a.pageGallery.thumbs == nil {
		t.Error("hidden: the previews' map went, which a preview loading writes to")
	}
	if a.backdropCache.canvas != nil {
		t.Error("hidden: the backdrop Now Playing paints was kept")
	}
	if a.an.labels[0].canvas != nil || a.an.gram[0] != nil || a.an.gram[1] != nil || a.an.front != 0 || !a.an.gramAt.IsZero() {
		t.Error("hidden: the record's canvases were kept")
	}
}

// A theme change applied already ends with the window out of sight; one
// not yet applied stays, or the theme would never change.
func TestReleaseViewsEndsOnlyAnAppliedReveal(t *testing.T) {
	a := newTestApp()
	a.reveal = &themeReveal{a: a, old: &ui.Canvas{}, applied: time.Now()}
	a.releaseHidden(true)
	if a.reveal != nil {
		t.Fatal("hidden: the applied reveal and its old window were kept")
	}
	pending := &themeReveal{a: a}
	a.reveal = pending
	a.releaseHidden(true)
	if a.reveal != pending {
		t.Fatal("hidden: the reveal not yet applied went, and its theme with it")
	}
	a.reveal = nil
}

// Closed, the gallery keeps the previews asked for last up to its bound;
// open, it keeps them all, as it asks for each one every time it builds.
func TestPageThumbsBoundedOnceClosed(t *testing.T) {
	a := newTestApp()
	g := &a.pageGallery
	g.thumbs, g.thumbSeen = map[string]*pageThumb{}, map[string]time.Time{}
	now := time.Now()
	path := func(i int) string { return fmt.Sprintf("/pictures/%d", i) }
	for i := range maxPageThumbs + 10 {
		g.thumbs[path(i)] = &pageThumb{w: 480, h: 270}
		g.thumbSeen[path(i)] = now.Add(time.Duration(i) * time.Second)
	}
	g.open = true
	a.trimPageCaches()
	if len(g.thumbs) != maxPageThumbs+10 {
		t.Fatalf("open: kept %d previews, want all %d", len(g.thumbs), maxPageThumbs+10)
	}
	g.open = false
	a.trimPageCaches()
	if len(g.thumbs) != maxPageThumbs || len(g.thumbSeen) != maxPageThumbs {
		t.Fatalf("closed: kept %d previews and %d ages, want %d", len(g.thumbs), len(g.thumbSeen), maxPageThumbs)
	}
	if g.thumbs[path(0)] != nil || g.thumbs[path(maxPageThumbs+9)] == nil {
		t.Fatal("closed: kept the previews asked for first, not last")
	}
}
