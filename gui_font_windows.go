//go:build windows

package main

import (
	"fmt"
	"math"

	"golang.org/x/sys/windows"

	"github.com/lxn/walk"
)

// fonts is the whole type ramp plus a monospace face for the log console. The
// palettes live in gui_theme_windows.go.
//
// The numbers in the token names are the ramp's *steps*, not point sizes: the
// real size of every face is fontSpecs' pt value times the window scale, so a
// maximised window enlarges type with the cards instead of leaving 9pt text
// swimming in a 1.5x layout. Steps are spaced by role (caption 9 / label 10 /
// body 11 / value 17 / title 15), which is what keeps the cards looking
// related instead of hand-sized.
type fonts struct {
	f8, f9, f10, f10b, f11b, f12b, f12, f13, f13b, f15, f15b, f16b, f17b, f18b, f22b, f25b, f30b *walk.Font
	fmono, fmonoL                                                                                *walk.Font
}

// fontSpec is one face of the ramp: where to store it, its family and its size
// at window scale 1.0 (the 1080x700 design grid).
type fontSpec struct {
	dst   **walk.Font
	name  string
	pt    int
	style walk.FontStyle
}

// uiFont is the typeface: the Windows UI variant of YaHei is the closest thing
// to the macOS system look that ships with every Chinese Windows install — it
// is lighter and better hinted than plain "Microsoft YaHei".
const uiFont = "Microsoft YaHei UI"
const uiFontFallback = "Microsoft YaHei"

func (u *natUI) disposeFonts() {
	for _, spec := range u.fonts {
		if f := *spec.dst; f != nil {
			f.Dispose()
			*spec.dst = nil
		}
	}
}

// rebuildFonts recreates the whole type ramp at the given zoom: every face is
// its design size times zoom, so at 1.5x the text is 1.5x too and the layout
// keeps the proportions it was designed with. Painted text is the only part of
// this window that is not scaled by the geometry helpers, and without this the
// cards grow while the words inside them stay 9pt.
//
// zoom is not u.k: k also contains the display's DPI (a 200% screen gives
// k = 2 for the default window), and GDI already renders a point size at that
// DPI. Dividing it out leaves the pure "the user made the window bigger"
// factor — the one thing the fonts have to follow.
//
// It is called from paint (the GUI thread) and only when the scale actually
// moved, so a drag-resize rebuilds at most a few dozen times.
func (u *natUI) rebuildFonts(zoom float64) error {
	if zoom <= 0 {
		zoom = 1
	}
	u.fontK = zoom
	for _, spec := range u.fonts {
		// The floor must stay low: at 200% DPI a 1:1 window needs zoom 0.5,
		// where a 6pt clamp would inflate every small face by a third.
		pt := int(math.Round(float64(spec.pt) * zoom))
		if pt < 3 {
			pt = 3
		}
		f, err := walk.NewFont(spec.name, pt, spec.style)
		if err != nil && spec.name != uiFontFallback {
			// The UI variant is missing on very old installs: fall back once.
			f, err = walk.NewFont(uiFontFallback, pt, spec.style)
		}
		if err != nil {
			return fmt.Errorf("font: %w", err)
		}
		if old := *spec.dst; old != nil {
			old.Dispose()
		}
		*spec.dst = f
	}
	return nil
}

// scaleFonts keeps the ramp in step with the window: a one-percent change is
// invisible, so it is not worth recreating eighteen faces for it.
func (u *natUI) scaleFonts(zoom float64) {
	if u.fontK > 0 && math.Abs(zoom-u.fontK) < 0.02 {
		return
	}
	if err := u.rebuildFonts(zoom); err != nil {
		u.fontK = zoom // do not retry every frame
	}
}

// ---------------------------------------------------------------------------
// DPI + dark title bar (lazy DLL, no CGO)
// ---------------------------------------------------------------------------

func enableDPIAwareness() {
	user32 := windows.NewLazySystemDLL("user32.dll")
	proc := user32.NewProc("SetProcessDpiAwarenessContext")
	for _, c := range []uintptr{^uintptr(3), ^uintptr(2)} { // -4, -3
		if r, _, _ := proc.Call(c); r != 0 {
			return
		}
	}
	user32.NewProc("SetProcessDPIAware").Call()
}
