package app

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/netease"
)

// mostOf is the color showing most of all in the box.
func mostOf(img *image.RGBA, box ui.Rect) color.RGBA {
	counts := map[color.RGBA]int{}
	for y := int(box.Y); y < int(box.Y+box.H); y += 2 {
		for x := int(box.X); x < int(box.X+box.W); x += 2 {
			counts[img.RGBAAt(x, y)]++
		}
	}
	var best color.RGBA
	most := 0
	for c, n := range counts {
		if n > most {
			best, most = c, n
		}
	}
	return best
}

// near reports whether the pixel is c, give or take a step of rounding.
func near(px color.RGBA, c ui.Color) bool {
	d := func(a, b uint8) bool { return int(a)-int(b) <= 1 && int(b)-int(a) <= 1 }
	return d(px.R, c.R) && d(px.G, c.G) && d(px.B, c.B)
}

// The panes with no glass take the color chosen, as the window and the
// sidebar do: the comments' drawer kept its own grey whatever the color.
func TestPlainPanesTakeTheChosenColor(t *testing.T) {
	for _, dark := range []bool{true, false} {
		th := ui.LightTheme()
		if dark {
			th = ui.DarkTheme()
		}
		grey := paletteFor(th).pane
		blue := themeAccent(paletteFor(th), "#3D7BD9").pane
		if blue == grey || int(blue.B)-int(blue.R) < int(grey.B)-int(grey.R)+8 {
			t.Errorf("dark %v: with the blue chosen the pane is %v, from %v", dark, blue, grey)
		}
	}
}

// The comments' drawer, glass off, is painted in the palette's pane: what
// TestPlainPanesTakeTheChosenColor colors is what shows.
func TestTheCommentsDrawerIsThePane(t *testing.T) {
	a, tt, _ := coverApp(t)
	a.settings.GlassPanels, a.settings.LiquidGlass = false, false
	a.settings.SidebarGlass, a.settings.MainGlass = false, false
	a.comments = commentState{track: 2, loaded: true, total: 3}
	a.npComments, a.npPane = true, paneLyrics
	box := ui.Rect{X: 600, Y: 90, W: 230, H: 420} // in the drawer, past its head
	tt.SetDark(true)
	for _, accent := range []string{"", "#3D7BD9", "#E0A526"} {
		a.settings.Accent = accent
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		if c := mostOf(tt.Image(), box); !near(c, a.pal.pane) {
			t.Errorf("accent %q: the drawer is %v, the pane %v", accent, c, a.pal.pane)
		}
	}
}

// Following the cover, the buttons take its color, with ink chosen for it,
// and the window and the panes keep the color chosen: they changed with
// every song once, which was taken back (54fd5fa).
func TestFollowingTheCoverLeavesTheSurfaces(t *testing.T) {
	a, tt, _ := coverApp(t)
	url := "http://cover/2.jpg"
	a.pl.Cue([]netease.Track{
		{ID: 1, Name: "一"},
		{ID: 2, Name: "二", Album: netease.Album{PicURL: url}},
	})
	a.pl.Next()
	warm := ui.Hex("#E0A526")
	a.art.add(netease.Sized(url, 600)+"#backdrop", &artwork{tint: warm})
	a.settings.Accent, a.settings.AccentCover = "#3D7BD9", true
	tt.SetDark(true)
	tt.Advance(400 * time.Millisecond)
	tt.Frame()

	chosen := themeAccent(paletteFor(ui.DarkTheme()), "#3D7BD9")
	cover, ok := a.coverAccent()
	if !ok || a.pal.accent != cover || a.pal.onAccent != inkOnAccent(cover) {
		t.Errorf("following the cover: accent %v on %v, want %v on %v", a.pal.accent, a.pal.onAccent, cover, inkOnAccent(cover))
	}
	if a.pal.bg != chosen.bg || a.pal.sidebar != chosen.sidebar || a.pal.pane != chosen.pane {
		t.Errorf("following the cover, the surfaces changed: bg %v sidebar %v pane %v, want %v %v %v",
			a.pal.bg, a.pal.sidebar, a.pal.pane, chosen.bg, chosen.sidebar, chosen.pane)
	}
}
