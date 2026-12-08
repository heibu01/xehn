package main

import (
	"math"
	"testing"
)

// At the 880x560 minimum window the page shrinks to ~75%. Reproducing that
// here pins the readability regression: before the floor, 9pt type was
// rendered at ~7pt (9px at 100% DPI).
func TestFontZoomKeepsTypeReadableAtMinimumWindow(t *testing.T) {
	const (
		pxH         = 560.0 // minH, the smallest client the pages support
		dpi         = 96.0
		capHeight   = 34.0
		designH     = 700.0
		smallestPt  = 9
		minReadable = 8
	)
	k, dh := fitVertical(pxH, dpi, capHeight, designH)
	if dh < designH-0.5 {
		t.Fatalf("fitted page height %.2f, want at least the %.0f design height", dh, designH)
	}
	unclamped := k * 96 / dpi
	if unclamped >= minFontZoom {
		t.Fatalf("test premise broken: unclamped zoom %.3f is not below the floor", unclamped)
	}
	zoom := fontZoomFor(k, dpi)
	if zoom != minFontZoom {
		t.Fatalf("font zoom = %.3f, want the %.2f floor", zoom, minFontZoom)
	}
	if got := int(math.Round(float64(smallestPt) * zoom)); got < minReadable {
		t.Fatalf("smallest face renders at %dpt, below the %dpt readability floor", got, minReadable)
	}
}

func TestFontZoomFollowsDpiWithoutShrinkingText(t *testing.T) {
	cases := []struct {
		name string
		pxH  float64
		dpi  float64
	}{
		{"100%", 860, 96},
		{"125%", 860 * 1.25, 120},
		{"150%", 860 * 1.5, 144},
		{"200%", 860 * 2, 192},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k, _ := fitVertical(c.pxH, c.dpi, 34, 700)
			if got := fontZoomFor(k, c.dpi); math.Abs(got-1) > 0.01 {
				t.Fatalf("font zoom at the preferred size = %.3f, want 1", got)
			}
		})
	}
}

func TestFontZoomNeverFallsBelowFloor(t *testing.T) {
	for _, dpi := range []float64{96, 120, 144, 168, 192, 240} {
		for _, pxH := range []float64{400, 480, 540, 560, 640, 700, 860, 1200} {
			k, _ := fitVertical(pxH, dpi, 34, 700)
			if got := fontZoomFor(k, dpi); got < minFontZoom {
				t.Fatalf("dpi %.0f pxH %.0f: font zoom %.3f below floor", dpi, pxH, got)
			}
		}
	}
}
