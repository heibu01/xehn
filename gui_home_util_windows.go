//go:build windows

package main

import (
	"fmt"
	"strings"
	"time"
)

// Home is the poster layout: a quiet canvas, the orbital connect key with its
// uptime underneath, the wide node/protocol selector, a passive hint band, the
// three circular-badge info cards (exit IP / country / latency), and the traffic
// panel filling whatever height is left.
//
// The vertical budget is spent TOP-DOWN: the hero (disc + uptime + selector +
// hints) and the info row take FIXED, comfortable heights, and the traffic panel
// only ever receives the remainder. That is the whole answer to "the traffic
// share must not crowd the connect button / exit-IP row" — those rows can never
// be squeezed, because the share lives inside the traffic remainder and hides
// itself (donut first, then the whole share band) when that remainder is small.
//
// Every coordinate is derived from the live logical window (u.dw/u.dh) through
// the breakpoint table, so the page re-layouts instead of letterboxing. Business
// logic (connect orchestration, node picking, protocol switching) is reused
// unchanged; only the painting and geometry live here.

// homeGeo is one frame's resolved home layout, in design units.

func protoDisplayName(p string) string {
	switch p {
	case protoWG:
		return "WireGuard"
	case protoAWG:
		return "AWG"
	case protoMASQUE:
		return "MASQUE H3"
	case protoMASQUEH2:
		return "MASQUE H2"
	case protoWWarp:
		return "GOOL"
	case protoMASQUEMASQUE:
		return "MASQUE in MASQUE"
	default:
		return strings.ToUpper(p)
	}
}

// ---------------------------------------------------------------------------
// Shared helpers
// ---------------------------------------------------------------------------

// textW estimates a string's rendered width in design units for a given font
// size in points. MeasureTextPixels answers in device pixels and a canvas is
// not always at hand at layout time, so the estimate is character-class based,
// same as chipWidth.
func (u *natUI) textW(s string, pt float64) float64 {
	w := 0.0
	for _, r := range s {
		switch {
		case r > 0x2E80: // CJK and fullwidth forms
			w += pt * 1.0
		case r >= 'A' && r <= 'Z':
			w += pt * 0.62
		case r >= '0' && r <= '9':
			w += pt * 0.58
		default:
			w += pt * 0.52
		}
	}
	return w
}

// sessionUptime is how long the recorded session has been up, from the state
// file's start stamp.
func sessionUptime(st clientState) time.Duration {
	if !st.Connected || st.StartedAt == "" {
		return 0
	}
	t, err := time.Parse(time.RFC3339, st.StartedAt)
	if err != nil {
		return 0
	}
	return time.Since(t)
}

func clockText(d time.Duration) string {
	if d <= 0 {
		return "00:00:00"
	}
	s := int64(d.Seconds())
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, (s/60)%60, s%60)
}

func lastOf(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	return v[len(v)-1]
}

// splitRate separates "12.4 KB/s" into the number and its unit, so the card can
// draw the number large and the unit a size smaller (the mock's treatment).
func splitRate(s string) (string, string) {
	if i := strings.LastIndexByte(s, ' '); i > 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// probeFailReason turns a probe outcome into the three words a row can show.
// The stage is the most useful part: it tells the user whether the relay was
// dead on arrival (端口不可达), never linked (握手超时) or linked but could not
// carry bytes (下载中断) — the difference between "this node is dead" and
// "this node is slow", which a bare 失败 cannot express.
func probeFailReason(o ProbeOutcome) string {
	msg := ""
	if o.Err != nil {
		msg = o.Err.Error()
	}
	switch o.Stage {
	case "start":
		if strings.Contains(msg, "不可达") {
			return tr("端口不可达")
		}
		return tr("启动失败")
	case "handshake":
		if strings.Contains(msg, "deadline") || strings.Contains(msg, "超时") {
			return tr("握手超时")
		}
		return tr("握手失败")
	case "download":
		if strings.Contains(msg, "deadline") || strings.Contains(msg, "超时") {
			return tr("下载超时")
		}
		return tr("下载中断")
	}
	return tr("失败")
}
