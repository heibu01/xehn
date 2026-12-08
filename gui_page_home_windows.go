//go:build windows

package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/lxn/walk"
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

type homeGeo struct {
	cx, x, w float64 // content centre, card-box left and width

	discR   float64
	discCY  float64
	uptimeY float64
	uptimeH float64

	ddX, ddY, ddW, ddH float64

	hintY    float64
	hintH    float64
	showHint bool
	wwarp    bool

	infoY, infoH float64
	badge        float64
	stackInfos   bool

	trafficY, trafficH float64

	// Traffic internals.
	pad, headH     float64
	bodyY, bodyH   float64
	statsW         float64
	statsRow       bool
	showShare      bool
	showDonut      bool
	shareY, shareH float64
	compactH       bool
	compactW       bool
}

// homeLayout resolves the breakpoint table against the live design grid. Home
// shares the 700-tall fit factor with the other pages, so widths read u.dw
// (the grid the content actually lays out on); heights read dh + caption.
func (u *natUI) homeLayout() homeGeo {
	g := homeGeo{}
	fullH := u.dh + capH
	g.compactW = u.dw <= 1280
	g.compactH = fullH <= 680
	shortH := fullH <= 820
	g.wwarp = u.m.proto == protoWWarp

	g.x = u.contentX()
	g.w = u.contentW()
	g.cx = g.x + g.w/2
	// The labelled sidebar keeps the content column wide enough for three info
	// tiles at the supported minimum width; stacking is only a safety net.
	g.stackInfos = g.w < 620

	switch {
	case g.compactH:
		g.discR = 48
	case shortH:
		g.discR = 70
	case g.compactW:
		g.discR = 75
	default:
		g.discR = 86
	}
	switch {
	case g.compactH:
		g.badge, g.infoH = 34, 54
	case shortH:
		g.badge, g.infoH = 40, 66
	default:
		g.badge, g.infoH = 46, 80
	}
	if g.stackInfos {
		g.badge, g.infoH = 40, 64
	}

	heroTop := 50.0
	switch {
	case g.compactH:
		heroTop = 44
	case shortH:
		heroTop = 48
	}
	g.discCY = heroTop + g.discR
	discBottom := g.discCY + g.discR

	g.uptimeH = 26
	g.uptimeY = discBottom + 8
	if g.compactH {
		g.uptimeY = discBottom + 6
	}
	upBottom := g.uptimeY + g.uptimeH

	g.ddH = 44
	switch {
	case g.compactH:
		g.ddH = 38
	case shortH:
		g.ddH = 42
	}
	g.ddW = 400
	if g.stackInfos {
		g.ddW = g.w
	}
	if g.ddW > g.w-24 {
		g.ddW = g.w - 24
	}
	g.ddX = g.cx - g.ddW/2
	g.ddY = upBottom + 16
	if g.compactH {
		g.ddY = upBottom + 10
	}
	ddBottom := g.ddY + g.ddH

	// The hint band is passive on most layouts, but WARP-in-WARP keeps its
	// interactive outer/inner chips here, so that band must survive even the
	// compact heights — those chips are the only place the chain is chosen.
	g.hintH = 26
	g.showHint = g.wwarp || (!shortH && !g.compactH && !g.stackInfos)
	g.hintY = ddBottom + 14
	hintBottom := ddBottom
	if g.showHint {
		hintBottom = g.hintY + g.hintH
	}

	g.infoY = hintBottom + 18
	if g.compactH {
		g.infoY = hintBottom + 12
	}
	infoBottom := g.infoY + g.infoH
	if g.stackInfos {
		infoBottom = g.infoY + g.infoH*3 + 20
	}

	g.trafficY = infoBottom + 18
	if g.compactH {
		g.trafficY = infoBottom + 14
	}
	g.trafficH = u.dh - 14 - g.trafficY
	if g.trafficH < 120 {
		g.trafficH = 120
	}

	// Traffic internals: head, then the chart/stats body, then the share band.
	g.pad = 16
	if g.compactH {
		g.pad = 12
	}
	g.headH = 30
	const gapHB = 10.0
	g.statsW = 264
	if g.compactW {
		g.statsW = 230
	}
	g.statsRow = g.compactH || g.stackInfos

	availH := g.trafficH - 2*g.pad - g.headH - gapHB
	bodyMin, shareNoDonut, shareDonut := 150.0, 124.0, 150.0
	if g.compactH {
		bodyMin, shareNoDonut = 132, 96
	}
	const shareGap = 10.0
	// Real data only: the share band exists solely when a live session has
	// classified bytes. Otherwise the chart body keeps the whole remainder.
	g.showShare = u.m.connected && u.m.shareTotal > 0 &&
		availH >= bodyMin+shareGap+shareNoDonut && g.trafficH >= 210
	g.showDonut = g.showShare && !g.statsRow && availH >= bodyMin+shareGap+shareDonut
	g.shareH = 0
	if g.showShare {
		g.shareH = shareNoDonut
		if g.showDonut {
			g.shareH = shareDonut
		}
		g.bodyH = availH - shareGap - g.shareH
	} else {
		g.bodyH = availH
	}
	if g.bodyH < 70 {
		g.bodyH = 70
	}
	g.bodyY = g.trafficY + g.pad + g.headH + gapHB
	g.shareY = g.bodyY + g.bodyH + shareGap
	return g
}

func (u *natUI) paintHome(c *walk.Canvas) {
	g := u.homeLayout()
	u.paintConnectButton(c, g.cx, g.discCY, g.discR)
	u.paintHomeUptime(c, g)
	u.paintHomeDropdown(c, g.ddX, g.ddY, g.ddW, g.ddH)
	if g.showHint {
		u.paintHomeHints(c, g)
	}
	u.paintInfoCard(c, g.x, g.infoY, g.w, g.infoH, g)
	u.paintTrafficCard(c, g.x, g.trafficY, g.w, g.trafficH, g)
	// Home has no page head, so the appearance pills live in its top-right.
	u.paintAppearancePills(c, 18)
}

// paintHomeUptime is the large mono session clock on its own line below the
// key. Connected reads the session uptime; connecting reads the attempt's
// elapsed time (mm:ss under an hour) so the wait is measurable; idle keeps the
// slot empty so the vertical rhythm does not jump between states.
func (u *natUI) paintHomeUptime(c *walk.Canvas, g homeGeo) {
	var d time.Duration
	switch {
	case u.m.connected:
		d = sessionUptime(u.m.status)
	case (u.m.connecting || u.m.working) && !u.m.connectAt.IsZero():
		d = time.Since(u.m.connectAt)
	default:
		return
	}
	txt := clockText(d)
	if !u.m.connected && d < time.Hour {
		s := int64(d.Seconds())
		txt = fmt.Sprintf("%02d:%02d", s/60, s%60)
	}
	u.textC(c, txt, u.f.fmonoL, th.dim,
		u.r(g.cx-120, g.uptimeY, 240, g.uptimeH))
}

// ---------------------------------------------------------------------------
// Connect key (v5 tech hexagon)
// ---------------------------------------------------------------------------

// paintConnectButton is the focal control: a rounded pointy-top hexagon with a
// vertical state gradient, an outer trace ring with vertex nodes, side bracket
// handles, an inner trace and a top gloss. The state word sits inside under the
// white mark. Motion never rotates: connecting expands two hexagon pulse rings
// and sweeps a scan band top-to-bottom while the brackets breathe; connected
// pulses once per 3.4s and drifts the gloss sideways; idle only breathes halo.
func (u *natUI) paintConnectButton(c *walk.Canvas, cx, cy, r float64) {
	connecting := u.m.connecting || u.m.working
	connected := u.m.connected && !connecting
	winding := connecting && (!u.m.connecting || u.m.cancelling)
	light := th.window.R() >= 128
	t := float64(time.Now().UnixNano()) / 1e9
	// Halo and trace colours blend from the wallpaper actually painted under
	// the key, so no dark disc rims the glow on the aurora/band backgrounds.
	base := u.wallpaperAt(cx, cy+capH)

	from, to, ring := th.hexFrom, th.hexTo, th.accent
	switch {
	case connected:
		from, to, ring = th.connectFrom, th.connectTo, th.ok
	case winding:
		from, to, ring = mix(th.warn, rx(255, 255, 255), 0.28), th.warn, th.warn
	}
	clickable := (!u.m.working || u.m.connecting) && !u.m.cancelling
	R := r
	if u.m.hover == "connect" && clickable {
		R = r * 1.02
	}

	// Halo behind the key, breathing on a state-dependent period.
	glowStr, period, amp := 0.10, 3.6, 0.02
	switch {
	case connected:
		glowStr, amp = 0.16, 0.03
	case winding:
		glowStr, period, amp = 0.12, 2.2, 0.04
	case connecting:
		glowStr, period, amp = 0.14, 2.2, 0.05
	}
	if !light {
		glowStr += 0.06
	}
	glowStr += amp * (0.5 + 0.5*math.Sin(2*math.Pi*t/period))
	u.glowAlpha(c, cx, cy, R+30, R+30, ring, glowStr, 0)

	// Expanding hexagon pulses: two staggered while connecting, one slow once
	// the tunnel is up. Scale + fade only, no rotation anywhere.
	if connecting {
		for _, off := range []float64{0, 1.2} {
			ph := math.Mod(t+off, 2.4) / 2.4
			u.hexStroke(c, mix(base, ring, 0.42*(1-ph)),
				u.hexPoints(cx, cy, R*1.045*(1+0.17*ph), R*0.2), 2)
		}
	} else if connected {
		ph := math.Mod(t, 3.4) / 3.4
		u.hexStroke(c, mix(base, ring, 0.30*(1-ph)),
			u.hexPoints(cx, cy, R*1.045*(1+0.12*ph), R*0.2), 2)
	}

	// Soft hexagon glow hugging the body, then the outer trace ring + nodes.
	u.glowAlpha(c, cx, cy+3, R+12, R+12, to, 0.16, R/(R+12))
	u.hexStroke(c, mix(base, ring, 0.35), u.hexPoints(cx, cy, R*1.15, R*0.22), 1.6)
	nodeA := 0.45
	if connecting {
		nodeA = 0.3 + 0.55*(0.5+0.5*math.Sin(2*math.Pi*t/1.6))
	} else if connected {
		nodeA = 0.6
	}
	for _, v := range hexVerts(cx, cy, R*1.15) {
		u.circleFill(c, mix(base, ring, nodeA), v[0], v[1], 2.4)
	}
	// Side brackets breathe while connecting, steady otherwise.
	brkA := 0.35
	if connecting {
		brkA = 0.35 + 0.6*(0.5+0.5*math.Sin(2*math.Pi*t/1.6))
	} else if connected {
		brkA = 0.6
	}
	brkCol := mix(base, ring, brkA)
	u.hexBracket(c, brkCol, cx, cy, R, -1, 4.5)
	u.hexBracket(c, brkCol, cx, cy, R, 1, 4.5)

	// Body: exact-width gradient rows inside the rounded hexagon.
	main := hexDesign(cx, cy, R, R*0.2)
	u.hexFillGrad(c, main, from, to, cy, R)
	// Top gloss; drifts sideways once connected.
	gx := cx
	if connected {
		gx = cx + 5*math.Sin(2*math.Pi*t/4.5)
	}
	u.softEllipse(c, mix(from, to, 0.28), rx(255, 255, 255), gx, cy-R*0.435, R*0.565, R*0.24, 0.32)
	// Scan band sweeping down while connecting (translation, not rotation).
	if connecting {
		ph := math.Mod(t, 2.2) / 2.2
		e := ph * ph * (3 - 2*ph)
		u.hexScan(c, main, from, to, cy, R, cy-R-30+e*(2*R+60), 30)
	}
	// Rim light + inner trace.
	mid := mix(from, to, 0.5)
	rimA := 0.16
	if light {
		rimA = 0.30
	}
	u.hexStroke(c, mix(mid, rx(255, 255, 255), rimA), u.hexPoints(cx, cy, R, R*0.2), 1.2)
	u.hexStroke(c, mix(mid, rx(255, 255, 255), 0.16), u.hexPoints(cx, cy, R*0.826, R*0.16), 1.2)

	// Mark: white power glyph, white check once the tunnel is up.
	gy := cy - R*0.16
	g := R * 0.56
	if connected {
		u.polylineW(c, rx(255, 255, 255), []walk.Point{
			u.p(cx-0.34*g, gy+0.02*g),
			u.p(cx-0.08*g, gy+0.28*g),
			u.p(cx+0.38*g, gy-0.24*g),
		}, 0.14*g)
	} else {
		u.powerGlyph(c, cx, gy, g, rx(255, 255, 255))
	}

	// State word inside the hexagon, beneath the mark.
	labelY := cy + R*0.30
	labelH := math.Min(20, math.Max(13, R*0.28))
	lf := u.f.f12b
	if r < 60 {
		lf = u.f.f9
	}
	label := tr("连接")
	switch {
	case connected && u.m.proxyLost:
		// The tunnel is up but the host proxy was taken over by another client,
		// so traffic is leaving directly. "已连接" here would be a lie about
		// where the user's packets go.
		label = tr("直连中")
	case connected:
		label = tr("已连接")
	case winding:
		label = tr("断开中")
		if u.m.cancelling {
			label = tr("正在取消")
		}
	case connecting:
		label = tr("连接中")
	}
	u.textC(c, label, lf, rx(255, 255, 255), u.r(cx-R*0.86, labelY, R*1.72, labelH))
	// Hit area is the key's bounding circle plus a small margin. It stays
	// clickable while connecting: that click cancels the attempt.
	u.addSpot("connect", u.r(cx-r-8, cy-r-8, (r+8)*2, (r+8)*2), clickable)
}

// ---------------------------------------------------------------------------
// Protocol selector
// ---------------------------------------------------------------------------

// paintHomeDropdown is the wide selector under the disc. In subscription mode it
// is the front-node picker — flag (or the auto bolt) + name + measured latency,
// opening the latency-sorted node list; in WARP mode it is the protocol picker —
// shield + protocol name, opening the six-protocol list. One pill, two meanings,
// both wired to the same business actions the node page already uses.
func (u *natUI) paintHomeDropdown(c *walk.Canvas, x, y, w, h float64) {
	box := u.r(x, y, w, h)
	u.shadowRound(c, box, pillRad(h), shadowTint(), th.window)
	u.fillRound(c, th.card, box, pillRad(h))
	u.strokeRound(c, th.line, box, pillRad(h))
	enabled := !u.m.working && !u.m.connecting
	sub := u.m.set.ConnMode == "subscription"
	hoverID := "drop:proto"
	if sub {
		hoverID = "drop:homenode"
	}
	if u.m.hover == hoverID && enabled {
		u.strokeRound(c, th.accentLine, box, pillRad(h))
	}

	const padX = 16.0
	if sub {
		name, cc, ms, hasMS := u.homeActiveProxy()
		lx := x + padX
		switch {
		case u.m.set.SubAutoSelect:
			bs := h - 16
			u.fillRound(c, mix(th.accent2, th.card, 0.82), u.r(lx, y+8, bs, bs), 8)
			u.icon(c, "bolt", lx+bs*0.24, y+8+bs*0.24, bs*0.52, th.accent2)
			lx += bs + 10
		case cc != "":
			u.flagChip(c, lx, y+(h-16)/2, 24, 16, cc)
			lx += 24 + 10
		default:
			u.icon(c, "globe", lx, y+h/2-9, 18, th.accent)
			lx += 18 + 10
		}
		label := tr("自动选择")
		switch {
		case name != "" && u.m.set.SubAutoSelect:
			label = tr("自动 · ") + clipName(name)
		case name != "":
			label = clipName(name)
		case len(u.m.set.CustomProxies) == 0:
			label = tr("订阅节点 · 未导入")
		}
		latW := 0.0
		if hasMS {
			latW = u.textW(itoa(int64(ms))+"ms", 11) + 14
		}
		labelW := w - (lx - x) - latW - 34
		u.textL(c, label, u.f.f13b, th.text, u.r(lx, y, labelW, h))
		if hasMS {
			u.textR(c, itoa(int64(ms))+"ms", u.f.f10b, homeLatColor(ms), u.r(x+w-latW-30, y, latW, h))
		}
		u.icon(c, "chevron", x+w-28, y+h/2-6.5, 13, th.faint)
		u.addSpot("drop:homenode", box, enabled)
		return
	}
	u.icon(c, "shield", x+padX, y+h/2-11, 22, th.accent)
	u.textL(c, protoDisplayName(u.m.proto), u.f.f13b, th.text, u.r(x+padX+32, y, w-padX-66, h))
	u.icon(c, "chevron", x+w-28, y+h/2-6.5, 13, th.faint)
	u.addSpot("drop:proto", box, enabled)
}

// paintHomeHints is the band under the selector. WARP-in-WARP keeps its
// interactive outer/inner chain chips here — the only place the chain is chosen,
// so homeLayout forces this band to survive even the compact heights. Every other
// layout shows read-only state chips summarising the session at a glance.
func (u *natUI) paintHomeHints(c *walk.Canvas, g homeGeo) {
	if g.wwarp {
		u.paintWWarpChips(c, g.cx, g.hintY)
		return
	}
	mode := tr("WARP 模式")
	if u.m.set.ConnMode == "subscription" {
		mode = tr("订阅模式")
	}
	exit := tr("直连")
	if u.m.openvpn {
		exit = "VPN Gate"
	} else if u.m.psiphon {
		exit = "Psiphon"
	}
	route := tr("已启用")
	switch u.m.set.ProxyMode {
	case modeGlobal:
		route = tr("全局")
	case modeDirect:
		route = tr("直连")
	}
	capture := tr("系统代理")
	if u.m.set.CaptureMode == captureTun {
		capture = "TUN"
	}
	labels := []string{
		mode,
		tr("出口方式") + " " + exit,
		tr("规则分流") + " " + route,
		tr("接管") + " " + capture,
	}
	const gap = 8.0
	total := -gap
	for _, l := range labels {
		total += chipWidth(l) + gap
	}
	x := g.cx - total/2
	if x < g.x {
		x = g.x
	}
	for _, l := range labels {
		x += u.hintChip(c, l, x, g.hintY+1) + gap
	}
}

// hintChip is a passive (non-clickable) state pill: recessed surface, faint
// label, no hit spot. It reads as a caption, not a control.
func (u *natUI) hintChip(c *walk.Canvas, label string, x, y float64) float64 {
	w := chipWidth(label)
	r := u.r(x, y, w, 24)
	u.fillRound(c, th.inset, r, pillRad(24))
	u.strokeRound(c, th.line2, r, pillRad(24))
	u.textC(c, label, u.f.f8, th.dim, r)
	return w
}

// paintWWarpChips is the carrier/inner pair, shown only for WARP-in-WARP.
func (u *natUI) paintWWarpChips(c *walk.Canvas, cx, y float64) {
	total := 190.0 + 12 + 190.0
	x := cx - total/2
	u.txt(c, x, y+4, 34, 18, tr("外层"), u.f.f8, th.dim)
	u.chainChips(c, x+38, y, "outer:", u.m.outerProto)
	x2 := x + 190 + 12
	u.txt(c, x2, y+4, 34, 18, tr("内层"), u.f.f8, th.dim)
	u.chainChips(c, x2+38, y, "inner:", u.m.innerProto)
}

func (u *natUI) chainChips(c *walk.Canvas, x, y float64, prefix, cur string) {
	for i, p := range []string{protoWG, protoAWG} {
		u.chipAt(c, prefix+p, strings.ToUpper(p), x+float64(i)*54, y, cur == p, !u.m.working && !u.m.connecting)
	}
}

// ---------------------------------------------------------------------------
// Info card: IP / country / latency
// ---------------------------------------------------------------------------

// paintInfoCard is the reference's row of three separate tiles — exit IP,
// country, latency — each with a round tinted badge (or the flag) on the left and
// the label over the value to its right. The badge is centred on the text block,
// not pinned to the card's top edge, and the value sits on the label's left edge,
// which is what makes the row read as aligned rather than hand-placed. Badge size
// and tile height come from the breakpoint table (g), so the row stays
// proportionate to the connect disc above it instead of competing with it.
func (u *natUI) paintInfoCard(c *walk.Canvas, x, y, w, h float64, g homeGeo) {
	const gap = 16.0
	badge := g.badge
	padX := 18.0
	labelH, valueH := 16.0, 26.0
	valueFont := u.f.f17b
	if g.compactH {
		padX, labelH, valueH, valueFont = 14, 14, 22, u.f.f15b
	}
	blockH := labelH + 4 + valueH
	textX := padX + badge + 14

	type tile struct{ x, y, w, h float64 }
	tiles := make([]tile, 3)
	if g.stackInfos {
		for i := range tiles {
			tiles[i] = tile{x, y + float64(i)*(h+10), w, h}
		}
	} else {
		cw := (w - gap*2) / 3
		for i := range tiles {
			tiles[i] = tile{x + float64(i)*(cw+gap), y, cw, h}
		}
	}
	geom := func(t tile) (labelY, valueY, badgeY float64) {
		labelY = t.y + (t.h-blockH)/2
		valueY = labelY + labelH + 4
		badgeY = labelY + (blockH-badge)/2
		return
	}

	// Exit IP (本机IP while idle): a blue pin badge, the address, and a copy
	// affordance that follows the measured value width.
	t := tiles[0]
	u.cardPlain(c, t.x, t.y, t.w, t.h)
	labelY, valueY, badgeY := geom(t)
	u.homeBadge(c, t.x+padX, badgeY, badge, "pin", th.up)
	ipLabel := tr("本机IP")
	if u.m.connected {
		ipLabel = tr("出口IP")
	}
	u.txt(c, t.x+textX, labelY, t.w-textX-padX, labelH, ipLabel, u.f.f8, th.dim)
	ip := u.displayIP()
	if ip == "" {
		u.txt(c, t.x+textX, valueY, t.w-textX-padX, valueH, "—", valueFont, th.faint)
	} else {
		u.txt(c, t.x+textX, valueY, t.w-textX-padX-30, valueH, ip, valueFont, th.text)
		ipW := float64(u.measure(c, ip, valueFont)) / u.k
		cx := t.x + textX + ipW + 8
		if cx > t.x+t.w-30 {
			cx = t.x + t.w - 30
		}
		u.iconButton(c, cx, valueY+(valueH-22)/2, 22, "copyip", "copy", true)
	}

	// Country / region: the flag when known, a cyan globe before the first geo
	// answer. No osRegionCC() fallback — the Windows UI locale is not the
	// machine's location, and using it painted a foreign flag on every launch.
	t = tiles[1]
	u.cardPlain(c, t.x, t.y, t.w, t.h)
	labelY, valueY, badgeY = geom(t)
	cc, _ := u.displayGeo()
	if cc == "" {
		u.homeBadge(c, t.x+padX, badgeY, badge, "globe", th.accent2)
	} else {
		fh := badge * 0.675
		u.flagChip(c, t.x+padX, badgeY+(badge-fh)/2, badge, fh, cc)
	}
	u.txt(c, t.x+textX, labelY, t.w-textX-padX, labelH, tr("国家/地区"), u.f.f8, th.dim)
	if cc == "" {
		label := tr("—")
		if !u.m.connected {
			label = tr("本机")
		}
		u.txt(c, t.x+textX, valueY, t.w-textX-padX, valueH, label, valueFont, th.faint)
	} else {
		u.txt(c, t.x+textX, valueY, t.w-textX-padX, valueH, regionLabel(cc), valueFont, th.text)
	}

	// Latency: an amber clock badge, the number and its unit once connected, a
	// placeholder until the first sample, an honest dash while idle.
	t = tiles[2]
	u.cardPlain(c, t.x, t.y, t.w, t.h)
	labelY, valueY, badgeY = geom(t)
	u.homeBadge(c, t.x+padX, badgeY, badge, "clock", th.warn)
	u.txt(c, t.x+textX, labelY, t.w-textX-padX, labelH, tr("延迟"), u.f.f8, th.dim)
	ms := u.m.latency
	switch {
	case u.m.connected && ms > 0:
		num := itoa(ms)
		u.txt(c, t.x+textX, valueY, 110, valueH, num, valueFont, th.text)
		u.txt(c, t.x+textX+u.textW(num, 15)+6, valueY+valueH-19, 40, 18, "ms", u.f.f8, th.dim)
	case u.m.connected:
		u.txt(c, t.x+textX, valueY+2, t.w-textX-padX, valueH, tr("检测中…"), u.f.f13, th.faint)
	default:
		u.txt(c, t.x+textX, valueY, t.w-textX-padX, valueH, "—", valueFont, th.faint)
	}
}

// homeBadge is the round tinted icon at the head of an info tile: a soft disc of
// the tile's accent, a faint rim, and the glyph centred inside. size is the
// diameter, so the three tiles share one metric whatever the leading element is.
func (u *natUI) homeBadge(c *walk.Canvas, x, y, size float64, kind string, col walk.Color) {
	u.circleFill(c, mix(col, th.card, 0.86), x+size/2, y+size/2, size/2)
	u.circleStrokeW(c, mix(col, th.card, 0.60), x+size/2, y+size/2, size/2-0.5, 1)
	u.icon(c, kind, x+size*0.27, y+size*0.27, size*0.46, col)
}

// ---------------------------------------------------------------------------
// Traffic card: live chart + per-direction stats + application share
// ---------------------------------------------------------------------------

// paintTrafficCard fills the remainder below the info row. Its height is whatever
// the fixed hero/info budget leaves, so it can never push the connect disc or the
// exit-IP row upward. Inside, the head and the chart/stats body come first; the
// application-share band only appears when a live session has classified bytes
// AND the remainder is tall enough — otherwise the chart keeps the whole space.
func (u *natUI) paintTrafficCard(c *walk.Canvas, x, y, w, h float64, g homeGeo) {
	u.cardPlain(c, x, y, w, h)
	pad := g.pad
	u.paintTrafficHead(c, x+pad, y+pad, w-2*pad, g.headH, g)

	bodyX := x + pad
	bodyW := w - 2*pad
	if g.statsRow {
		// Short layout: chart on top, the three stat tiles in a row beneath it.
		statsH := 78.0
		chartH := g.bodyH - statsH - 10
		if chartH < 50 {
			chartH = 50
			statsH = g.bodyH - chartH - 10
			if statsH < 40 {
				statsH = 40
			}
		}
		u.paintTrafficChart(c, bodyX, g.bodyY, bodyW, chartH, g)
		u.paintTrafficStatsRow(c, bodyX, g.bodyY+chartH+10, bodyW, statsH, g)
	} else {
		chartW := bodyW - g.statsW - 18
		u.paintTrafficChart(c, bodyX, g.bodyY, chartW, g.bodyH, g)
		u.paintTrafficStatsColumn(c, bodyX+chartW+18, g.bodyY, g.statsW, g.bodyH, g)
	}
	if g.showShare {
		u.paintTrafficShare(c, bodyX, g.shareY, bodyW, g.shareH, g)
	}
}

// paintTrafficHead is the panel's title row: title, a pulsing "live" badge while
// connected, the down/up legend, and the time-window chip pinned to the right.
func (u *natUI) paintTrafficHead(c *walk.Canvas, x, y, w, h float64, g homeGeo) {
	title := tr("实时流量")
	u.txt(c, x, y, 150, h, title, u.f.f13b, th.text)
	tx := x + float64(u.measure(c, title, u.f.f13b))/u.k + 14

	wlabel := tr("最近 60 秒")
	ww := float64(u.measure(c, wlabel, u.f.f8))/u.k + 22
	wr := u.r(x+w-ww, y+(h-22)/2, ww, 22)

	if u.m.connected {
		lw := 54.0
		lr := u.r(tx, y+(h-22)/2, lw, 22)
		u.fillRound(c, mix(th.ok, th.card, 0.88), lr, pillRad(22))
		u.strokeRound(c, mix(th.ok, th.card, 0.62), lr, pillRad(22))
		u.statusDot(c, tx+13, y+h/2, 3, th.ok2)
		u.txt(c, tx+21, y+(h-18)/2, lw-26, 18, tr("实时"), u.f.f8, th.ok2)
		tx += lw + 16
	}
	// Legend, only while it fits clear of the window chip.
	for _, lg := range []struct {
		label string
		col   walk.Color
	}{{tr("下载"), th.ok2}, {tr("上传"), th.up}} {
		lw := 14 + float64(u.measure(c, lg.label, u.f.f8))/u.k + 16
		if tx+lw > x+w-ww-12 {
			break
		}
		u.fillRound(c, lg.col, u.r(tx, y+h/2-4.5, 9, 9), 3)
		u.txt(c, tx+14, y+(h-18)/2, lw, 18, lg.label, u.f.f8, th.dim)
		tx += lw
	}
	u.fillRound(c, th.inset, wr, pillRad(22))
	u.strokeRound(c, th.line2, wr, pillRad(22))
	u.textC(c, wlabel, u.f.f8, th.faint, wr)
}

// paintTrafficChart is the smoothed down/up area chart with a labelled gridline
// axis, mirroring the reference: green download beneath blue upload, a bright
// endpoint dot on each, and round-number MB/s / KB/s gridlines. The window is the
// last 30 samples (≈60s at the 2s poll cadence), so the "最近 60 秒" chip is honest.
func (u *natUI) paintTrafficChart(c *walk.Canvas, x, y, w, h float64, g homeGeo) {
	dS := lastN(u.m.downRates, 30)
	uS := lastN(u.m.upRates, 30)
	peak := nicePeak(maxSeries(dS, uS))
	padL, padR, padT, padB := 48.0, 8.0, 6.0, 4.0
	if g.compactH {
		padL = 40
	}
	// A fixed gutter clips wide axis labels; size it to the widest one.
	for _, f := range []float64{0, 0.5, 1} {
		if lw := float64(u.measure(c, axisRate(peak, f), u.f.fmono))/u.k + 12; lw > padL {
			padL = lw
		}
	}
	plotX := x + padL
	plotW := w - padL - padR
	plotY := y + padT
	plotH := h - padT - padB
	if plotW < 24 || plotH < 24 {
		return
	}

	// Gridlines at 0 / ½ / 1 of the peak, dashed, with a right-aligned axis label.
	for _, f := range []float64{0, 0.5, 1} {
		gy := plotY + plotH*(1-f)
		u.dashedHLine(c, plotX, gy, plotW, th.line2)
		u.textR(c, axisRate(peak, f), u.f.fmono, th.faint, u.r(x, gy-8, padL-8, 16))
	}

	base := plotY + plotH
	if len(dS) < 2 && len(uS) < 2 {
		u.textC(c, tr("等待数据"), u.f.f9, th.faint, u.r(plotX, plotY, plotW, plotH))
		return
	}
	// Download area + line (green), then upload (blue) on top.
	if len(dS) > 1 {
		pts := u.curveSamples(plotX, plotY, plotW, plotH, dS, peak, 4)
		u.curveFill(c, pts, base, mix(th.card, th.ok2, 0.20), plotW/float64(len(dS)*4)+0.8)
		u.polylineW(c, th.ok2, pts, 2.2)
		last := pts[len(pts)-1]
		ex, ey := u.ux(last.X), u.uy(last.Y)
		u.circleFill(c, mix(th.ok2, th.card, 0.70), ex, ey, 7)
		u.circleFill(c, th.ok2, ex, ey, 3.6)
	}
	if len(uS) > 1 {
		pts := u.curveSamples(plotX, plotY, plotW, plotH, uS, peak, 4)
		u.curveFill(c, pts, base, mix(th.card, th.up, 0.18), plotW/float64(len(uS)*4)+0.8)
		u.polylineW(c, th.up, pts, 2.0)
		last := pts[len(pts)-1]
		ex, ey := u.ux(last.X), u.uy(last.Y)
		u.circleFill(c, mix(th.up, th.card, 0.70), ex, ey, 6)
		u.circleFill(c, th.up, ex, ey, 3.2)
	}
}

// paintTrafficStatsColumn is the right-hand stack: a download tile, an upload
// tile, and the session-total card. Tile heights adapt to the body; the
// cumulative/peak second row only appears when a tile is tall enough for it.
func (u *natUI) paintTrafficStatsColumn(c *walk.Canvas, x, y, w, h float64, g homeGeo) {
	const gap = 8.0
	totalH := 48.0
	tileH := (h - totalH - gap*2) / 2
	if tileH < 46 {
		tileH = 46
	}
	u.paintRateTile(c, x, y, w, tileH, "down", tr("下载"), th.ok2, lastOf(u.m.downRates), u.m.sessionDown, u.m.peakDown)
	u.paintRateTile(c, x, y+tileH+gap, w, tileH, "up", tr("上传"), th.up, lastOf(u.m.upRates), u.m.sessionUp, u.m.peakUp)
	u.paintSessionTotal(c, x, y+2*(tileH+gap), w, totalH)
}

// paintTrafficStatsRow is the short-layout variant: the same three tiles side by
// side beneath the chart.
func (u *natUI) paintTrafficStatsRow(c *walk.Canvas, x, y, w, h float64, g homeGeo) {
	const gap = 8.0
	cw := (w - gap*2) / 3
	u.paintRateTile(c, x, y, cw, h, "down", tr("下载"), th.ok2, lastOf(u.m.downRates), u.m.sessionDown, u.m.peakDown)
	u.paintRateTile(c, x+cw+gap, y, cw, h, "up", tr("上传"), th.up, lastOf(u.m.upRates), u.m.sessionUp, u.m.peakUp)
	u.paintSessionTotal(c, x+2*(cw+gap), y, cw, h)
}

// paintRateTile is one direction's stat: an arrow badge, the label, the live rate
// in the direction's colour, and (when tall enough) the cumulative total and the
// session peak beneath it.
func (u *natUI) paintRateTile(c *walk.Canvas, x, y, w, h float64, kind, label string, col walk.Color, rate, total, peak int64) {
	box := u.r(x, y, w, h)
	u.fillRound(c, th.inset, box, 13)
	u.strokeRound(c, th.line2, box, 13)
	const pad = 13.0
	bs := 30.0
	showSecond := h >= 74
	blockH := 44.0
	if showSecond {
		blockH += 20
	}
	by := y + (h-blockH)/2
	badgeY := by + (44-bs)/2
	u.fillRound(c, mix(col, th.card, 0.84), u.r(x+pad, badgeY, bs, bs), 9)
	u.icon(c, kind, x+pad+bs*0.24, badgeY+bs*0.24, bs*0.52, col)
	lx := x + pad + bs + 10
	u.txt(c, lx, by, w-(lx-x)-pad, 16, label, u.f.f9, th.dim)
	num, unit := splitRate(speedText(rate))
	u.txt(c, lx, by+17, 130, 26, num, u.f.f16b, col)
	if unit != "" {
		u.txt(c, lx+float64(u.measure(c, num, u.f.f16b))/u.k+5, by+25, 72, 16, unit, u.f.f8, th.dim)
	}
	if showSecond {
		r2y := by + 48
		u.txt(c, x+pad, r2y, (w-2*pad)/2, 14, tr("累计")+" "+byteText(total), u.f.f8, th.faint)
		u.textR(c, tr("峰值")+" "+speedText(peak), u.f.f8, th.faint, u.r(x+w/2, r2y, w/2-pad, 14))
	}
}

// paintSessionTotal is the blue→cyan total card: the run's cumulative bytes from
// the core's /connections counters, labelled distinctly from the live share so
// the two real numbers are never confused.
func (u *natUI) paintSessionTotal(c *walk.Canvas, x, y, w, h float64) {
	box := u.r(x, y, w, h)
	u.fillRound(c, mix(th.accent, th.card, 0.88), box, 13)
	// Horizontal blend toward cyan, inset so the rounded rim stays clean.
	const steps = 20
	ix, iw := x+13, w-26
	if iw > 0 {
		bw := iw / steps
		for i := 0; i < steps; i++ {
			t := float64(i) / (steps - 1)
			u.fillRect(c, mix(mix(th.accent, th.card, 0.88), mix(th.accent2, th.card, 0.90), t),
				u.r(ix+float64(i)*bw, y+2, bw+0.6, h-4))
		}
	}
	u.strokeRound(c, mix(th.accent2, th.card, 0.62), box, 13)
	const pad = 14.0
	u.txt(c, x+pad, y+(h-18)/2, w*0.55, 18, tr("本次会话总流量"), u.f.f9, th.dim)
	num, unit := splitRate(byteText(u.m.sessionUp + u.m.sessionDown))
	numW := float64(u.measure(c, num, u.f.f15b)) / u.k
	unitW := float64(u.measure(c, unit, u.f.f8)) / u.k
	rx0 := x + w - pad - numW - unitW - 6
	u.txt(c, rx0, y+(h-22)/2, numW+4, 22, num, u.f.f15b, th.accent2)
	u.txt(c, rx0+numW+6, y+(h-16)/2, unitW+4, 16, unit, u.f.f8, th.faint)
}

// paintTrafficShare is the application-category band: a dashed separator, a
// section title, then the donut (when there is room) beside the per-category
// bars. Every byte here is classified from the core's live connection table —
// nothing is invented, and a zero total hides the whole band upstream.
func (u *natUI) paintTrafficShare(c *walk.Canvas, x, y, w, h float64, g homeGeo) {
	u.dashedHLine(c, x, y, w, th.line)
	titleY := y + 8
	u.txt(c, x, titleY, w, 16, tr("流量占比 · 按应用类别"), u.f.f9, th.dim)
	rowY := titleY + 22
	rowH := h - (rowY - y)
	if rowH < 40 {
		rowH = 40
	}
	if g.showDonut {
		donutW := 120.0
		u.paintDonut(c, x+donutW/2, rowY+rowH/2, 44)
		rx := x + donutW + 20
		u.paintShareRows(c, rx, rowY, w-donutW-20, rowH, g)
	} else {
		u.paintShareRows(c, x, rowY, w, rowH, g)
	}
}

// paintShareRows draws the five category bars: swatch, name, proportional bar,
// percent, and byte size. The size column drops out on the narrowest layouts.
func (u *natUI) paintShareRows(c *walk.Canvas, x, y, w, h float64, g homeGeo) {
	total := u.m.shareTotal
	if total <= 0 {
		return
	}
	cats := u.shareCats()
	rh := h / float64(len(cats))
	nw := 78.0
	if g.compactW {
		nw = 64
	}
	for i, cat := range cats {
		ry := y + float64(i)*rh
		cy := ry + rh/2
		pct := float64(cat.bytes) / float64(total) * 100
		u.fillRound(c, cat.col, u.r(x, cy-4.5, 9, 9), 3)
		u.txt(c, x+16, ry, nw, rh, cat.label, u.f.f8, th.dim)
		barX := x + 16 + nw + 8
		pcW, szW := 40.0, 70.0
		barW := w - (barX - x) - pcW - szW - 16
		if barW < 24 {
			barW = 24
			szW = 0
		}
		u.fillRound(c, th.inset, u.r(barX, cy-3, barW, 6), 3)
		if pct > 0 {
			fw := barW * pct / 100
			if fw < 3 {
				fw = 3
			}
			u.fillRound(c, cat.col, u.r(barX, cy-3, fw, 6), 3)
		}
		u.textR(c, fmt.Sprintf("%.0f%%", pct), u.f.f8, th.text, u.r(barX+barW+8, ry, pcW, rh))
		if szW > 0 {
			u.textR(c, byteText(cat.bytes), u.f.f8, th.faint, u.r(x+w-szW, ry, szW, rh))
		}
	}
}

// paintDonut is the category ring: a recessed track with one coloured arc per
// category (small gaps between segments) and the session's classified total in
// the centre. Segments start at 12 o'clock and sweep clockwise.
func (u *natUI) paintDonut(c *walk.Canvas, cx, cy, r float64) {
	total := u.m.shareTotal
	if total <= 0 {
		return
	}
	width := r * 0.30
	u.ring(c, th.inset, th.card, cx, cy, r, width)
	start := -90.0
	for _, cat := range u.shareCats() {
		if cat.bytes <= 0 {
			continue
		}
		sweep := float64(cat.bytes) / float64(total) * 360
		a1, a2 := start+1.5, start+sweep-1.5
		if a2 > a1 {
			u.arcW(c, cat.col, cx, cy, r-width/2, width, a1, a2)
		}
		start += sweep
	}
	u.textC(c, fmt.Sprintf("%.2f", float64(total)/(1<<30)), u.f.f13b, th.text, u.r(cx-r, cy-13, 2*r, 16))
	u.textC(c, tr("GB 总量"), u.f.f8, th.faint, u.r(cx-r, cy+3, 2*r, 12))
}

// shareCat is one application category's label, colour and classified bytes.
type shareCat struct {
	label string
	col   walk.Color
	bytes int64
}

// shareCats pairs the five category slots with their display label and colour.
// The order and hues match the reference legend so the donut, bars and chart
// read as one system.
func (u *natUI) shareCats() []shareCat {
	return []shareCat{
		{tr("流媒体视频"), th.ok2, u.m.shareBytes[shareStream]},
		{tr("网页浏览"), th.up, u.m.shareBytes[shareWeb]},
		{tr("文件传输"), th.accent2, u.m.shareBytes[shareFile]},
		{tr("游戏加速"), th.warn, u.m.shareBytes[shareGame]},
		{tr("其他"), th.mag, u.m.shareBytes[shareOther]},
	}
}

// dashedHLine is the reference's dashed separator (4 on, 5 off), drawn as short
// fills because GDI+ has no dash style on a cosmetic pen here.
func (u *natUI) dashedHLine(c *walk.Canvas, x, y, w float64, col walk.Color) {
	for dx := 0.0; dx < w; dx += 9 {
		seg := 4.0
		if dx+seg > w {
			seg = w - dx
		}
		u.fillRect(c, col, u.r(x+dx, y, seg, 1))
	}
}

// ---------------------------------------------------------------------------
// Open popups (painted above the pages by the shell)
// ---------------------------------------------------------------------------

func (u *natUI) paintDropdownPopups(c *walk.Canvas) {
	switch u.m.dropOpen {
	case "region":
		ax, ay, aw, ah := u.regionAnchor()
		u.paintRegionPopup(c, ax, ay, aw, ah)
	case "vpnregion":
		ax, ay, aw, ah := u.openvpnRegionAnchor()
		u.paintVPNRegionPopup(c, ax, ay, aw, ah)
	case "family":
		ax, ay, aw, ah := u.familyAnchor()
		u.paintFamilyPopup(c, ax, ay, aw, ah)
	case "preset":
		ax, ay, aw, ah := u.presetAnchor()
		u.paintPresetPopup(c, ax, ay, aw, ah)
	case "capture":
		ax, ay, aw, ah := u.captureAnchor()
		u.paintCapturePopup(c, ax, ay, aw, ah)
	case "proto":
		g := u.homeLayout()
		u.paintProtoPopup(c, g.ddX, g.ddY, g.ddW, g.ddH)
	case "homenode":
		g := u.homeLayout()
		u.paintHomeNodePopup(c, g.ddX, g.ddY, g.ddW, g.ddH)
	case "connmode":
		ax, ay, aw, ah := u.modeConnAnchor()
		u.paintConnModePopup(c, ax, ay, aw, ah)
	case "addmenu":
		ax, ay, aw, ah := u.modeAddAnchor()
		u.paintAddMenuPopup(c, ax, ay, aw, ah)
	case "submgr":
		ax, ay, aw, ah := u.modeSubAnchor(u.contentX(), u.contentW())
		u.paintSubMgrPopup(c, ax, ay, aw, ah)
	}
}

// paintHomeNodePopup is the subscription front-node picker opened from the home
// pill: a header, an auto-select row (lowest measured latency), the latency-sorted
// node list with flag + name + delay + tick, and a footer link to the mode page.
// It flips above the pill when below would clip, and the wheel scrolls the list.
func (u *natUI) paintHomeNodePopup(c *walk.Canvas, ax, ay, aw, ah float64) {
	rows := u.homeNodeRows()
	visible := u.homeNodeVisible()
	const (
		headH = 30.0
		autoH = 44.0
		rowH  = 36.0
		footH = 32.0
		pad   = 8.0
	)
	listH := float64(visible) * rowH
	ph := pad*2 + headH + autoH + listH + footH
	pw := aw
	if pw < 320 {
		pw = 320
	}
	px := ax
	if px+pw > u.dw-8 {
		px = u.dw - 8 - pw
	}
	if px < 8 {
		px = 8
	}
	py := ay + ah + 8
	if py+ph > u.dh-8 {
		py = ay - 8 - ph
	}
	if py < 8 {
		py = 8
	}
	box := u.r(px, py, pw, ph)
	u.shadowRound(c, box, panelRadius, shadowTint(), th.window)
	u.fillRound(c, th.overlay, box, panelRadius)
	u.strokeRound(c, th.line, box, panelRadius)

	// Header.
	u.txt(c, px+16, py+pad, pw-140, headH, tr("选择节点 · 按延迟排序"), u.f.f9, th.faint)
	u.textR(c, trf("%d 个节点", len(rows)), u.f.f8, th.faint, u.r(px+pw-118, py+pad, 102, headH))

	// Auto-select row.
	autoY := py + pad + headH
	u.hline(c, px+12, autoY, pw-24, th.line2)
	autoR := u.r(px+8, autoY+4, pw-16, autoH-8)
	if u.m.hover == "subauto" {
		u.fillRound(c, th.cardHover, autoR, ctrlRadius)
	}
	bs := 30.0
	bx := px + 16
	by := autoY + (autoH-bs)/2
	u.fillRound(c, mix(th.accent2, th.card, 0.82), u.r(bx, by, bs, bs), 9)
	u.icon(c, "bolt", bx+bs*0.24, by+bs*0.24, bs*0.52, th.accent2)
	tx := bx + bs + 12
	u.txt(c, tx, autoY+6, pw-(tx-px)-50, 18, tr("自动选择"), u.f.f10b, th.text)
	sub := tr("当前最低延迟") + " · " + tr("未测")
	if best := bestMeasuredProxy(rows); best != "" {
		sub = tr("当前最低延迟") + " · " + clipName(best)
	}
	u.txt(c, tx, autoY+24, pw-(tx-px)-50, 14, sub, u.f.f8, th.dim)
	if u.m.set.SubAutoSelect {
		u.textC(c, "✓", u.f.f12b, th.accent2, u.r(px+pw-44, autoY, 32, autoH))
	}
	u.addSpot("subauto", autoR, true)

	// Node list (scrollable).
	listY := autoY + autoH
	maxScroll := len(rows) - visible
	if maxScroll < 0 {
		maxScroll = 0
	}
	if u.m.homeNodeScroll > maxScroll {
		u.m.homeNodeScroll = maxScroll
	}
	if u.m.homeNodeScroll < 0 {
		u.m.homeNodeScroll = 0
	}
	activeName, _, _, _ := u.homeActiveProxy()
	for i := 0; i < visible; i++ {
		idx := u.m.homeNodeScroll + i
		if idx >= len(rows) {
			break
		}
		p := rows[idx]
		ry := listY + float64(i)*rowH
		id := "subpick:" + p.Name
		rr := u.r(px+8, ry+2, pw-16, rowH-4)
		if p.Name == activeName {
			u.fillRound(c, mix(th.accent2, th.card, 0.90), rr, ctrlRadius)
		} else if u.m.hover == id {
			u.fillRound(c, th.cardHover, rr, ctrlRadius)
		}
		fx := px + 16
		if p.CC != "" {
			u.flagChip(c, fx, ry+(rowH-16)/2, 24, 16, p.CC)
		} else {
			u.icon(c, "globe", fx+2, ry+(rowH-16)/2, 16, th.faint)
		}
		nx := fx + 34
		msW := 64.0
		u.textL(c, clipName(p.Name), u.f.f10, th.text, u.r(nx, ry, pw-(nx-px)-msW-40, rowH))
		latTxt, latCol := tr("未测"), th.faint
		if p.DelayMS > 0 {
			latTxt = itoa(int64(p.DelayMS)) + "ms"
			latCol = homeLatColor(p.DelayMS)
		} else if p.DelayErr {
			latTxt, latCol = tr("超时"), th.bad
		}
		u.textR(c, latTxt, u.f.f9, latCol, u.r(px+pw-msW-30, ry, msW, rowH))
		if p.Name == activeName {
			u.textC(c, "✓", u.f.f10, th.accent2, u.r(px+pw-30, ry, 24, rowH))
		}
		u.addSpot(id, rr, true)
	}
	if maxScroll > 0 {
		thumbH := listH * float64(visible) / float64(len(rows))
		if thumbH < 20 {
			thumbH = 20
		}
		thumbY := listY + (listH-thumbH)*float64(u.m.homeNodeScroll)/float64(maxScroll)
		u.fillRound(c, th.line, u.r(px+pw-7, listY, 3, listH), 2)
		u.fillRound(c, th.faint, u.r(px+pw-7, thumbY, 3, thumbH), 2)
	}

	// Footer link to the mode page.
	footY := listY + listH
	u.hline(c, px+12, footY, pw-24, th.line2)
	u.txt(c, px+16, footY, pw-32, footH, tr("管理节点与分组 → 模式页"), u.f.f9, th.accent2)
	u.addSpot("subnodes", u.r(px+8, footY, pw-16, footH), true)
}

func (u *natUI) paintProtoPopup(c *walk.Canvas, ax, ay, aw, ah float64) {
	const (
		rowH = 40.0
		pad  = 6.0
	)
	protos := []string{protoWG, protoAWG, protoWWarp, protoMASQUE, protoMASQUEH2, protoMASQUEMASQUE}
	ph := pad*2 + float64(len(protos))*rowH
	px, py := ax, ay+ah+6
	box := u.r(px, py, aw, ph)
	u.shadowRound(c, box, panelRadius, shadowTint(), th.window)
	u.fillRound(c, th.card, box, panelRadius)
	u.strokeRound(c, mix(th.card, rx(255, 255, 255), 0.55), box, panelRadius)

	for i, p := range protos {
		ry := py + pad + float64(i)*rowH
		id := "proto:" + p
		r := u.r(px+6, ry, aw-12, rowH)
		if u.m.hover == id {
			u.fillRound(c, th.cardHover, r, ctrlRadius)
		}
		col := th.text
		if u.m.proto == p {
			col = th.accent
		}
		u.txt(c, px+16, ry+10, aw-120, 20, protoDisplayName(p), u.f.f10, col)
		// Core capability, so a protocol the installed mihomo cannot parse is
		// visibly marked before it is picked.
		state, stCol := tr("不可用"), th.bad
		if u.m.capab == nil {
			state, stCol = tr("未探测"), th.faint
		} else if u.protoOK(p) {
			state, stCol = tr("可用"), th.ok
		}
		u.statusDot(c, px+aw-74, ry+rowH/2, 3, stCol)
		u.txt(c, px+aw-64, ry+10, 50, 20, state, u.f.f8, th.dim)
		u.addSpot(id, r, !u.m.working && !u.m.connecting)
	}
}

// ---------------------------------------------------------------------------
// Region popup (settings proxy tab) and the region table
// ---------------------------------------------------------------------------

// settingsFieldAnchor is the right-hand field box on a settings card: every
// dropdown on that page is 228 wide and 30 tall, aligned to the card's right
// padding, so one helper keeps the popups over the control that opened them
// even while the single column is scrolled.
