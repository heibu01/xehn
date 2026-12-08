package main

// Layout scale maths lives here, without build tags, so the regression tests
// for it run on every platform instead of only on the Windows builder.

// minFontZoom is the readability floor for the type ramp. The page geometry may
// shrink to fit a short window, but text must not shrink with it indefinitely:
// at the 880x560 minimum the unclamped factor is ~0.75, which turns a 9pt
// caption into 7pt (9px at 100% DPI) — the "everything is too small to read"
// report. Geometry still scales as before; only the type is clamped.
const minFontZoom = 0.9

// fitVertical reproduces the paint-time vertical fit:
//
//	k is the DPI scale, dh the logical page height once the caption band is
//	removed. Pages are authored on a designHeight-tall grid; a shorter window
//	shrinks the whole page by dh/designHeight so nothing is clipped.
//
// The returned k includes both the display DPI and that shrink factor, which
// is why callers must divide the DPI back out before scaling fonts.
func fitVertical(pxH, dpi, capHeight, designHeight float64) (k, dh float64) {
	if dpi <= 0 {
		dpi = 96
	}
	if designHeight <= 0 {
		designHeight = 700
	}
	k = dpi / 96
	dh = pxH/k - capHeight
	if dh < designHeight {
		k *= dh / designHeight
		dh = pxH/k - capHeight
	}
	return k, dh
}

// fontZoomFor is the pure "user made the window smaller" factor: k carries the
// display DPI, GDI already renders a point size at that DPI, so dividing it out
// leaves the window zoom. The floor keeps small faces readable at the minimum
// window size.
func fontZoomFor(k, dpi float64) float64 {
	if k <= 0 || dpi <= 0 {
		return 1
	}
	zoom := k * 96 / dpi
	if zoom < minFontZoom {
		return minFontZoom
	}
	return zoom
}
