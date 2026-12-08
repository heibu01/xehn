//go:build windows

package main

import (
	"fmt"

	"github.com/lxn/walk"
)

// ---------------------------------------------------------------------------
// Painting
// ---------------------------------------------------------------------------

// paintPanics counts recovered paint panics: a broken frame must not flood the
// log at sixteen repaints a second.
var paintPanics int

func (u *natUI) paint(c *walk.Canvas, _ walk.Rectangle) (err error) {
	// Hit regions are rebuilt every frame. Publishing a half-built map was
	// fatal: the old code cleared u.sp first, so any panic or early return left
	// a black window with ZERO clickable spots — "全黑后怎么点都没反应" was
	// permanent. Build into a scratch slice and publish only a complete frame.
	prevSpots := u.sp
	u.sp = make([]spot, 0, len(prevSpots))
	frameOK := false
	defer func() {
		if rec := recover(); rec != nil {
			paintPanics++
			if paintPanics <= 3 {
				u.appendLog(fmt.Sprintf("界面绘制异常（已跳过该帧）: %v", rec), 2, false, false)
			}
			err = nil
		}
		if !frameOK {
			u.sp = prevSpots
			// Ask for one more frame, but never spin forever on a permanent bug.
			if paintPanics <= 12 {
				u.sync(func() { u.invalidate() })
			}
		}
	}()
	b := u.mw.ClientBoundsPixels()
	pxW := b.Width
	if pxW < 10 {
		pxW = 1080
	}
	// The design grid is 1080 wide and (700 + caption) tall; the display scales
	// it, and every widget converts through u.r/u.s.
	pxH := b.Height
	if pxH < 10 {
		pxH = 700 + capH
	}
	// Adaptive engine: k is the display DPI alone, so a logical pixel is a
	// physical pixel at 100% and twice that at 200%. dw/dh are the logical
	// client size the breakpoints lay out against; nothing letterboxes.
	dpi := c.DPI()
	if dpi <= 0 {
		dpi = 96
	}
	baseK := float64(dpi) / 96.0
	u.ox = 0
	u.oy = 0
	// The page-transition offset is transient: clear it before the wallpaper and
	// sidebar paint so only paintShell's page body ever moves.
	u.ax, u.ay = 0, 0
	u.winW = float64(pxW) / baseK
	// Every page is authored on a fixed 700-tall grid. When the window is
	// shorter than that, shrink the whole page to fit instead of clipping.
	// The factor stays in u.k after paint, so hit-testing matches the frame the
	// user sees. Home shares the same factor: its sidebar, type and content
	// must stay the same size as the other pages at the same window size.
	u.k, u.dh = fitVertical(float64(pxH), float64(dpi), capH, 700)
	u.dw = float64(pxW) / u.k
	// Type follows the window, not the display, with a readability floor: the
	// page may shrink to ~75% on an 880x560 window, but the type ramp must not
	// follow it all the way down (see fontZoomFor).
	u.scaleFonts(fontZoomFor(u.k, float64(dpi)))

	// One background brush per frame, always disposed. The old code passed
	// u.brush() straight into FillRectanglePixels: that handle was never freed
	// (measured leak ≈ 3.3 GDI objects/second), and any failure returned early
	// BEFORE wallpaper/shell were drawn. On Windows 11 26H2 a transient GDI or
	// DPI condition therefore produced a permanently black, unclickable window.
	// Use the sanitised size too: a 0x0 client bounds rectangle can be valid
	// during a DPI/resize transition and must not abort the whole frame.
	if bg := u.brush(th.window); bg != nil {
		if ferr := c.FillRectanglePixels(bg, walk.Rectangle{X: 0, Y: 0, Width: pxW, Height: pxH}); ferr != nil && paintPanics == 0 {
			u.appendLog("背景绘制失败（已继续绘制界面）: "+ferr.Error(), 2, false, false)
		}
		bg.Dispose()
	}
	u.paintWallpaper(c, pxW, pxH)
	u.paintShell(c)
	frameOK = true
	return nil
}

func (u *natUI) measure(c *walk.Canvas, s string, f *walk.Font) int {
	// TextCalcRect (DT_CALCRECT) is required: walk's MeasureTextPixels draws into
	// a metafile without it, so DrawTextEx leaves the rect at the proposed width
	// (10000) instead of shrinking it to the text. Without the flag every
	// measured width came back 10000, throwing centred brand text off-screen.
	b, _, _ := c.MeasureTextPixels(s, f, walk.Rectangle{X: 0, Y: 0, Width: 10000, Height: 200}, walk.TextSingleLine|walk.TextNoPrefix|walk.TextCalcRect)
	return b.Width
}

// speedText formats a bytes/sec rate for the traffic card.
