package app

import (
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
