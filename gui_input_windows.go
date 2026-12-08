//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lxn/walk"
)

// ---------------------------------------------------------------------------
// Hit-testing input
// ---------------------------------------------------------------------------

func (u *natUI) hit(x, y int) (spot, bool) {
	for i := len(u.sp) - 1; i >= 0; i-- {
		s := u.sp[i]
		if x >= s.r.X && x < s.r.X+s.r.Width && y >= s.r.Y && y < s.r.Y+s.r.Height {
			return s, true
		}
	}
	return spot{}, false
}

func (u *natUI) onDown(x, y int) {
	u.clickDebug(x, y)
	// The caption band belongs to the window, not to a page: the three buttons
	// act immediately, and empty space there moves the window.
	if u.inCaption(x, y) {
		if s, ok := u.hit(x, y); ok && s.enabled && strings.HasPrefix(s.id, "cap:") {
			if u.windowAction(s.id) {
				return
			}
		}
		u.startWindowDrag()
		return
	}
	// An open dropdown swallows the click: selecting one of its items lands on
	// the item's own spot, the header spot toggles it closed, and anywhere
	// else just dismisses the popup without activating what is underneath.
	if u.m.dropOpen != "" {
		if s, ok := u.hit(x, y); ok && s.enabled && u.dropSpotOpen(s.id) {
			u.action(s.id)
			return
		}
		u.m.dropOpen = ""
		u.invalidate()
		return
	}
	if s, ok := u.hit(x, y); ok && s.enabled {
		if s.id == "set:scrollbar" {
			u.beginScrollDrag(y)
			return
		}
		if s.id == "log:scrollbar" {
			u.beginLogDrag(y)
			return
		}
		u.action(s.id)
	}
}

// clickDebug appends every press and its hit to %TEMP%\xh-click-debug.log when
// WARP_UI_DEBUG is set — a temporary aid for the visual harness.
func (u *natUI) clickDebug(x, y int) {
	if os.Getenv("WARP_UI_DEBUG") == "" {
		return
	}
	s, ok := u.hit(x, y)
	id := "<none>"
	if ok {
		id = s.id
	}
	u.debugLogf(fmt.Sprintf("down %d,%d -> %s (k=%.3f dw=%.1f dh=%.1f spots=%d)", x, y, id, u.k, u.dw, u.dh, len(u.sp)))
	// Dump the toolbar/manager regions so a harness click that lands on
	// "<none>" can be matched against the rect the painter actually published.
	for _, sp := range u.sp {
		if strings.HasPrefix(sp.id, "drop:") || strings.HasPrefix(sp.id, "sub") ||
			strings.HasPrefix(sp.id, "rescan") || strings.HasPrefix(sp.id, "nodesearch") {
			u.debugLogf(fmt.Sprintf("  %s rect=(%d,%d %dx%d)", sp.id, sp.r.X, sp.r.Y, sp.r.Width, sp.r.Height))
		}
	}
}

// debugLogf appends one line to the harness debug log (env-gated).
func (u *natUI) debugLogf(line string) {
	if os.Getenv("WARP_UI_DEBUG") == "" {
		return
	}
	f, err := os.OpenFile(filepath.Join(os.TempDir(), "xh-click-debug.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		_, _ = f.WriteString(time.Now().Format("15:04:05.000") + " " + line + "\r\n")
		_ = f.Close()
	}
}

// dropSpotOpen says whether a spot belongs to the currently open dropdown (its
// header or one of its items), so a click on it is handled rather than
// dismissing the popup.
func (u *natUI) dropSpotOpen(id string) bool {
	switch u.m.dropOpen {
	case "region":
		return id == "drop:region" || strings.HasPrefix(id, "pickregion:")
	case "vpnregion":
		return id == "drop:vpnregion" || strings.HasPrefix(id, "pickvpnregion:") ||
			strings.HasPrefix(id, "vpncountry:") || strings.HasPrefix(id, "pickvpnnode:") ||
			id == "vpnrefresh" || id == "vpnprobe"
	case "proto":
		return id == "drop:proto" || strings.HasPrefix(id, "proto:")
	case "homenode":
		return id == "drop:homenode" || strings.HasPrefix(id, "subpick:") ||
			id == "subauto" || id == "subnodes"
	case "family":
		return id == "drop:family" || strings.HasPrefix(id, "pickfamily:")
	case "preset":
		return id == "drop:preset" || strings.HasPrefix(id, "pickpreset:")
	case "capture":
		return id == "drop:capture" || strings.HasPrefix(id, "pickcapture:")
	case "connmode":
		return id == "drop:connmode" || strings.HasPrefix(id, "connmode:")
	case "addmenu":
		return id == "drop:addmenu" || id == "suburl" || id == "subsingle" ||
			id == "subclip" || id == "subfile" || id == "subqr" || id == "subrefresh"
	case "submgr":
		return id == "drop:submgr" || id == "submgr:import" ||
			strings.HasPrefix(id, "subswitch:") ||
			strings.HasPrefix(id, "subedit:") ||
			strings.HasPrefix(id, "subdel:")
	}
	return false
}

func (u *natUI) onMove(x, y int, b walk.MouseButton) {
	// Dragging a scrollbar owns the pointer until the button is released: walk
	// reports the held button on every move, so no MouseUp hook is needed.
	if u.logDrag {
		if b == 0 {
			u.logDrag = false
		} else {
			u.dragLogTo(y)
			return
		}
	}
	if u.scrollDrag {
		if b == 0 {
			u.scrollDrag = false
		} else {
			u.dragScrollTo(y)
			return
		}
	}
	if s, ok := u.hit(x, y); ok {
		if u.m.hover != s.id {
			u.m.hover = s.id
			u.invalidate()
		}
		return
	}
	if u.m.hover != "" {
		u.m.hover = ""
		u.invalidate()
	}
}

// onWheel scrolls the active page: the settings column, or the node list. The
// row count is whatever the last paint managed to fit, so the wheel can never
// scroll past the end; it only acts below the header band.
func (u *natUI) onWheel(x, y int, b walk.MouseButton) {
	delta := walk.MouseWheelEventDelta(b)
	if delta == 0 || y < u.sy(shellBodyY) {
		return
	}
	// An open VPN Gate country popup scrolls its own list: the pool can expose
	// dozens of countries, more than fit between the field and the frame.
	if u.m.dropOpen == "vpnregion" {
		max := len(u.vpnPopupRows()) - vpnRegionPopupRows
		if max < 0 {
			max = 0
		}
		u.m.vpnScroll -= delta / 40
		if u.m.vpnScroll < 0 {
			u.m.vpnScroll = 0
		}
		if u.m.vpnScroll > max {
			u.m.vpnScroll = max
		}
		u.invalidate()
		return
	}
	// The Psiphon region popup scrolls its own list: the live egress set can
	// expose far more countries than fit between the field and the frame.
	if u.m.dropOpen == "region" {
		max := 1 + len(currentPsiphonRegions()) - regionPopupRows
		if max < 0 {
			max = 0
		}
		u.m.regionScroll -= delta / 40
		if u.m.regionScroll < 0 {
			u.m.regionScroll = 0
		}
		if u.m.regionScroll > max {
			u.m.regionScroll = max
		}
		u.invalidate()
		return
	}
	// The home node dropdown scrolls its own latency-sorted list when it is
	// taller than the rows that fit between the pill and the frame.
	if u.m.dropOpen == "homenode" {
		max := len(u.homeNodeRows()) - u.homeNodeVisible()
		if max < 0 {
			max = 0
		}
		u.m.homeNodeScroll -= delta / 40
		if u.m.homeNodeScroll < 0 {
			u.m.homeNodeScroll = 0
		}
		if u.m.homeNodeScroll > max {
			u.m.homeNodeScroll = max
		}
		u.invalidate()
		return
	}
	// The subscription manager scrolls its own source list when there are more
	// sources than the fixed-height popup can show.
	if u.m.dropOpen == "submgr" {
		max := len(u.m.set.SubSources) - subMgrMaxRows
		if max < 0 {
			max = 0
		}
		u.m.subMgrScroll -= delta / 40
		if u.m.subMgrScroll < 0 {
			u.m.subMgrScroll = 0
		}
		if u.m.subMgrScroll > max {
			u.m.subMgrScroll = max
		}
		u.invalidate()
		return
	}
	if u.m.page == pageLogs && u.m.logTab == "run" {
		rows := u.m.logVisibleRows
		if rows < 1 {
			rows = 1
		}
		max := len(u.m.logs) - rows
		if max < 0 {
			max = 0
		}
		// logScroll counts UP from the newest line (0 = follow the live bottom),
		// the opposite of the top-down offsets the other pages use, so the wheel
		// sign is flipped here: wheel down heads toward the newest, wheel up
		// toward older history.
		u.m.logScroll += delta / 40
		if u.m.logScroll < 0 {
			u.m.logScroll = 0
		}
		if u.m.logScroll > max {
			u.m.logScroll = max
		}
		u.invalidate()
		return
	}
	if u.m.page == pageSettings {
		u.m.setScroll -= delta / 2
		u.clampSetScroll()
		u.invalidate()
		return
	}
	if u.m.page != pageNodes || y < u.sy(shellBodyY) {
		return
	}
	// Both modes now render one row table; paintModeTable publishes the visible
	// row count and the largest scroll offset for whichever mode is active.
	if u.m.subVisibleRows == 0 {
		return
	}
	u.m.scroll -= delta / 40
	if u.m.scroll < 0 {
		u.m.scroll = 0
	}
	if u.m.scroll > u.m.subMaxScroll {
		u.m.scroll = u.m.subMaxScroll
	}
	u.invalidate()
}
