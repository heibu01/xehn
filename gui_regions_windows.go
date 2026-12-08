//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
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

func (u *natUI) settingsFieldAnchor(cardY, rowOff float64) (x, y, w, h float64) {
	return u.contentX() + u.contentW() - 16 - 228, cardY + 40 + rowOff, 228, 30
}

// regionAnchor is the Psiphon egress dropdown in the exit/startup card.
func (u *natUI) regionAnchor() (x, y, w, h float64) {
	_, _, exit := u.settingsTops()
	return u.settingsFieldAnchor(exit, 50)
}

// openvpnRegionAnchor is the VPN Gate egress dropdown, one exit-toggle below
// the Psiphon one in the same card.
func (u *natUI) openvpnRegionAnchor() (x, y, w, h float64) {
	_, _, exit := u.settingsTops()
	return u.settingsFieldAnchor(exit, 154)
}

// familyAnchor is the address-family box in the connection card.
func (u *natUI) familyAnchor() (x, y, w, h float64) {
	conn, _, _ := u.settingsTops()
	return u.settingsFieldAnchor(conn, 162)
}

// presetAnchor is the routing-preset dropdown in the split-rules card.
func (u *natUI) presetAnchor() (x, y, w, h float64) {
	_, routing, _ := u.settingsTops()
	return u.settingsFieldAnchor(routing, 4)
}

// captureAnchor is the capture-mode dropdown at the top of the connection card.
func (u *natUI) captureAnchor() (x, y, w, h float64) {
	conn, _, _ := u.settingsTops()
	return u.settingsFieldAnchor(conn, 4)
}

// regionPopupRows is how many rows the Psiphon region popup shows at once; the
// wheel scrolls the rest (the live egress set can exceed 30 countries).
const regionPopupRows = 13

func (u *natUI) paintRegionPopup(c *walk.Canvas, ax, ay, aw, ah float64) {
	const (
		rowH = 34.0
		pad  = 6.0
		pw   = 300.0
	)
	regions := currentPsiphonRegions()
	items := 1 + len(regions) // automatic + countries
	visible := items
	if visible > regionPopupRows {
		visible = regionPopupRows
	}
	ph := pad*2 + float64(visible)*rowH
	px := ax + aw - pw
	if px < 8 {
		px = 8
	}
	py := ay + ah + pad
	if py+ph > 686 {
		py = ay - pad - ph // open upward when below would clip
	}
	if py < 4 {
		py = 4
	}
	box := u.r(px, py, pw, ph)
	u.shadowRound(c, box, panelRadius, shadowTint(), th.window)
	u.fillRound(c, th.card, box, panelRadius)
	u.strokeRound(c, mix(th.card, rx(255, 255, 255), 0.55), box, panelRadius)

	maxScroll := items - visible
	if u.m.regionScroll > maxScroll {
		u.m.regionScroll = maxScroll
	}
	if u.m.regionScroll < 0 {
		u.m.regionScroll = 0
	}
	cur := u.m.set.PsiphonRegion
	ry := py + pad
	for i := u.m.regionScroll; i < u.m.regionScroll+visible; i++ {
		cc := ""
		if i > 0 {
			cc = regions[i-1].cc
		}
		u.regionPopupRow(c, px, ry, pw, rowH, cc, cur == cc)
		ry += rowH
	}
}

// regionEnsureSelectedVisible scrolls the popup just enough to show the saved
// region when it opens (row 0 is automatic).
func (u *natUI) regionEnsureSelectedVisible() {
	cur := u.m.set.PsiphonRegion
	if cur == "" {
		return
	}
	for i, r := range currentPsiphonRegions() {
		if r.cc != cur {
			continue
		}
		idx := i + 1
		if idx < u.m.regionScroll {
			u.m.regionScroll = idx
		}
		if idx >= u.m.regionScroll+regionPopupRows {
			u.m.regionScroll = idx - regionPopupRows + 1
		}
		return
	}
}

func (u *natUI) regionPopupRow(c *walk.Canvas, x, y, w, h float64, cc string, cur bool) {
	id := "pickregion:" + cc
	r := u.r(x+6, y, w-12, h)
	if u.m.hover == id {
		u.fillRound(c, th.cardHover, r, ctrlRadius)
	}
	if cc == "" {
		u.icon(c, "globe", x+16, y+h/2-8, 16, th.dim)
	} else {
		u.flagChip(c, x+16, y+(h-18)/2, 26, 18, cc)
	}
	col := th.text
	if cur {
		col = th.accent
	}
	u.txt(c, x+54, y+(h-20)/2, w-190, 20, regionName(cc), u.f.f10, col)
	u.textR(c, regionSubName(cc), u.f.f8, th.faint, u.r(x+w-140, y+(h-18)/2, 124, 18))
	u.addSpot(id, r, true)
}

// paintRegionDropdownSmall is the settings-page region control: a compact
// edit-box-sized dropdown on one line.
func (u *natUI) paintRegionDropdownSmall(c *walk.Canvas, x, y, w, h float64, enabled bool) {
	box := u.r(x, y, w, h)
	u.fillRound(c, th.input, box, ctrlRadius)
	if u.m.hover == "drop:region" && enabled {
		u.strokeRound(c, th.accentLine, box, ctrlRadius)
	}
	cc := u.m.set.PsiphonRegion
	col := th.text
	if !enabled {
		col = th.faint
	}
	if cc == "" {
		u.icon(c, "globe", x+10, y+h/2-8, 16, col)
	} else {
		u.flagChip(c, x+10, y+(h-18)/2, 24, 18, cc)
	}
	u.textL(c, regionName(cc), u.f.f10, col, u.r(x+42, y, w-60, h))
	u.icon(c, "chevron", x+w-22, y+h/2-6, 12, th.faint)
	u.addSpot("drop:region", box, enabled)
}

// ---------------------------------------------------------------------------
// OpenVPN / VPN Gate region control
// ---------------------------------------------------------------------------

// vpnRegionPopupRows is how many rows the country popup shows at once; the
// wheel scrolls the rest (VPN Gate can expose 30+ countries).
const vpnRegionPopupRows = 9

func (u *natUI) paintOpenVPNRegionDropdownSmall(c *walk.Canvas, x, y, w, h float64, enabled bool) {
	box := u.r(x, y, w, h)
	u.fillRound(c, th.input, box, ctrlRadius)
	if u.m.hover == "drop:vpnregion" && enabled {
		u.strokeRound(c, th.accentLine, box, ctrlRadius)
	}
	cc := u.m.set.OpenVPNRegion
	col := th.text
	if !enabled {
		col = th.faint
	}
	if cc == "" {
		u.icon(c, "globe", x+10, y+h/2-8, 16, col)
	} else {
		u.flagChip(c, x+10, y+(h-18)/2, 24, 18, cc)
	}
	label := tr("自动选择（延迟最低）")
	if cc != "" {
		label = u.vpnCountryLabel(cc)
		if pin := u.m.set.OpenVPNNode; pin != "" {
			if n, ok := u.vpnNodeByID(pin); ok {
				label = u.vpnCountryLabel(n.CountryShort) + " · " + u.vpnNodeSlot(n)
			}
		}
	}
	u.textL(c, label, u.f.f10, col, u.r(x+42, y, w-60, h))
	u.icon(c, "chevron", x+w-22, y+h/2-6, 12, th.faint)
	u.addSpot("drop:vpnregion", box, enabled)
}

// VPN Gate picker rows. The popup is a small tree, not a flat list: a country
// collapses to one row, and expanding it adds an "auto" row plus every relay in
// that country with its measured latency — the same shape as the phone client's
// picker.
const (
	vpnRowAuto = iota
	vpnRowCountry
	vpnRowCountryAuto
	vpnRowNode
)

type vpnPopupRow struct {
	kind    int
	cc      string
	country vpnGateCountry
	node    vpnGateNode
}

func (u *natUI) vpnPopupRows() []vpnPopupRow {
	rows := make([]vpnPopupRow, 0, 1+len(u.m.vpnCountries))
	rows = append(rows, vpnPopupRow{kind: vpnRowAuto})
	for _, co := range u.m.vpnCountries {
		rows = append(rows, vpnPopupRow{kind: vpnRowCountry, cc: co.CC, country: co})
		if !strings.EqualFold(u.m.vpnExpanded, co.CC) {
			continue
		}
		rows = append(rows, vpnPopupRow{kind: vpnRowCountryAuto, cc: co.CC, country: co})
		for _, n := range u.vpnNodesIn(co.CC) {
			rows = append(rows, vpnPopupRow{kind: vpnRowNode, cc: co.CC, node: n})
		}
	}
	return rows
}

// vpnNodesIn is the per-country node list in the phone client's order: class
// (residential before datacenter), then measured latency, then the API's
// self-reported ping. The slice is a copy — the popup must not reorder the pool.
func (u *natUI) vpnNodesIn(cc string) []vpnGateNode {
	var out []vpnGateNode
	for _, n := range u.m.vpnNodes {
		if strings.EqualFold(n.CountryShort, cc) {
			out = append(out, u.withProbeResult(n))
		}
	}
	sortVPNGateNodesByLatency(out)
	return out
}

// withProbeResult overlays this session's measured state onto a pool node.
// A pool refresh rebuilds every vpnGateNode with empty probe fields, so the
// list would fall back to 未检测 while the results still existed — reading them
// from the id-keyed table keeps the rows truthful across rebuilds.
func (u *natUI) withProbeResult(n vpnGateNode) vpnGateNode {
	r, ok := u.m.probeResults[n.id()]
	if !ok {
		return n
	}
	n.ProbeState = r.State
	n.ProbeMS = r.MS
	n.MeasuredBps = r.Bps
	n.ProbeErr = r.Err
	if r.State == "ok" {
		n.LatencyMS = r.MS
	}
	return n
}

func (u *natUI) vpnNodeByID(id string) (vpnGateNode, bool) {
	for _, n := range u.m.vpnNodes {
		if n.id() == id {
			return n, true
		}
	}
	return vpnGateNode{}, false
}

// vpnEnsureRowVisible scrolls the popup just enough to keep idx on screen.
func (u *natUI) vpnEnsureRowVisible(idx int) {
	if idx < 0 {
		return
	}
	if idx < u.m.vpnScroll {
		u.m.vpnScroll = idx
	}
	if idx >= u.m.vpnScroll+vpnRegionPopupRows {
		u.m.vpnScroll = idx - vpnRegionPopupRows + 1
	}
	if u.m.vpnScroll < 0 {
		u.m.vpnScroll = 0
	}
}

// vpnNodeSlot numbers a relay inside its country and class, in the order the
// expanded list shows it: JP家宽01, JP家宽02, JP机房01… The phone client's
// reasoning applies verbatim: the class tag is part of the name because that is
// what the user picks between, and numbering each block separately keeps the
// number stable when a different class sorts above it.
func (u *natUI) vpnNodeSlot(n vpnGateNode) string {
	key := n.classKey()
	var same []vpnGateNode
	for _, x := range u.vpnNodesIn(n.CountryShort) {
		if x.classKey() == key {
			same = append(same, x)
		}
	}
	idx := -1
	for i := range same {
		if same[i].id() == n.id() {
			idx = i
			break
		}
	}
	label := strings.ToUpper(n.CountryShort) + n.classTag()
	if idx >= 0 {
		return fmt.Sprintf("%s%02d", label, idx+1)
	}
	return label
}

// vpnNodeLatencyLabel is the node row's right-hand label. A refresh only
// fetches the list, so rows start at 未检测. The MANUAL OpenVPN handshake test
// is the only thing that produces the three required values: 类型 / 延迟 / 速度
// (or 失败). Self-reported Ping/Score are deliberately never shown here —
// they are not measurements.
func vpnNodeLatencyLabel(n vpnGateNode) string {
	switch n.ProbeState {
	case "fail":
		// The user asked for one word here: 超时, in red. The stage detail
		// (端口不可达 / 握手超时 / 下载中断) stays in the log where it is
		// actionable, instead of widening a 96px column.
		return tr("超时")
	case "ok":
		return trf("%s·%dms·%s", n.classTag(), n.ProbeMS, vpnProbeSpeedText(n.MeasuredBps))
	default:
		return tr("未检测")
	}
}

func vpnProbeSpeedText(bps int64) string {
	switch {
	case bps >= 1<<20:
		return trf("%.1fMB/s", float64(bps)/(1<<20))
	case bps > 0:
		return trf("%dKB/s", bps/1024)
	default:
		return "0KB/s"
	}
}

// vpnCountrySub is the country row's right-hand line, matching the phone
// client: the pool size and how many of its relays answered the probe.
func vpnCountrySub(c vpnGateCountry) string {
	if c.Responded > 0 {
		return trf("%d 个 · %d 有响应", c.Count, c.Responded)
	}
	return trf("%d 个", c.Count)
}

func (u *natUI) paintVPNRegionPopup(c *walk.Canvas, ax, ay, aw, ah float64) {
	const (
		rowH      = 34.0
		pad       = 6.0
		pw        = 440.0 // 两枚头部按钮并排，较原来的 348 加宽，避免与标题文字重叠
		headerH   = 36.0
		progressH = 28.0 // 延迟测试按钮下方的进度行
	)
	empty := len(u.m.vpnCountries) == 0
	rows := u.vpnPopupRows()
	visible := len(rows)
	if visible > vpnRegionPopupRows {
		visible = vpnRegionPopupRows
	}
	bodyRows := visible
	if empty {
		// The empty state keeps a note row under the header: the refresh button
		// is the one control that must stay reachable when there is no list.
		bodyRows = 1
	}
	ph := pad*2 + headerH + progressH + float64(bodyRows)*rowH
	px := ax + aw - pw
	if px < 8 {
		px = 8
	}
	py := ay + ah + pad
	if py+ph > 686 {
		py = ay - pad - ph // open upward when below would clip
	}
	if py < 4 {
		py = 4
	}
	box := u.r(px, py, pw, ph)
	u.shadowRound(c, box, panelRadius, shadowTint(), th.window)
	u.fillRound(c, th.card, box, panelRadius)
	u.strokeRound(c, mix(th.card, rx(255, 255, 255), 0.55), box, panelRadius)

	u.vpnPickerHeader(c, px, py+pad, pw, headerH)
	u.vpnProbeProgressRow(c, px, py+pad+headerH, pw, progressH)
	if empty {
		note := u.m.vpnPoolNote
		if note == "" {
			note = tr("暂无 VPN Gate 节点，点右上角刷新获取")
		}
		col := th.faint
		if !u.m.vpnPoolBusy {
			col = th.accent
		}
		u.txt(c, px+16, py+pad+headerH+progressH+(rowH-20)/2, pw-32, 20, note, u.f.f9, col)
		return
	}

	maxScroll := len(rows) - visible
	if u.m.vpnScroll > maxScroll {
		u.m.vpnScroll = maxScroll
	}
	if u.m.vpnScroll < 0 {
		u.m.vpnScroll = 0
	}
	cur := u.m.set.OpenVPNRegion
	pin := u.m.set.OpenVPNNode
	top := py + pad + headerH + progressH
	for i := u.m.vpnScroll; i < u.m.vpnScroll+visible && i < len(rows); i++ {
		ry := top + float64(i-u.m.vpnScroll)*rowH
		row := rows[i]
		switch row.kind {
		case vpnRowAuto:
			u.vpnRegionPopupRow(c, px, ry, pw, rowH, "", tr("自动选择（按延迟/可用性）"), "", cur == "" && pin == "")
		case vpnRowCountry:
			u.vpnCountryPopupRow(c, px, ry, pw, rowH, row.country, cur == row.cc, strings.EqualFold(u.m.vpnExpanded, row.cc))
		case vpnRowCountryAuto:
			u.vpnRegionPopupRow(c, px, ry, pw, rowH, row.cc,
				// "自动选 X 里的节点" read as "automatic, all nodes" and made a
				// 46-of-99 run look like the scope was broken. Say what it filters.
				trf("只在 %s 国内自动选节点", vpnCountryName(row.country)),
				vpnCountrySub(row.country), cur == row.cc && pin == "")
		case vpnRowNode:
			u.vpnNodePopupRow(c, px, ry, pw, rowH, row.node, pin != "" && pin == row.node.id())
		}
	}
}

// vpnProbeProgressRow sits directly under the 延迟测试 button. It shows the
// scope (全部 / 指定国家 / 指定节点), the done/total counter, the node currently
// being tested and a thin progress bar. Nothing here runs automatically: the
// counters are only set by a manual button press.
func (u *natUI) vpnProbeProgressRow(c *walk.Canvas, x, y, w, h float64) {
	bar := u.r(x+16, y+2, w-32, h-6)
	u.fillRound(c, th.chip, bar, 6)
	text := ""
	switch {
	case u.m.vpnProbeBusy:
		text = trf("延迟测试 %d/%d · %s · %s", u.m.vpnProbeDone, u.m.vpnProbeTotal,
			u.m.vpnProbeNote, u.m.vpnProbeCurrent)
	case u.m.vpnProbeTotal > 0:
		text = trf("延迟测试完成 %d/%d · %s · 成功 %d / 失败 %d",
			u.m.vpnProbeDone, u.m.vpnProbeTotal, u.m.vpnProbeNote, u.m.vpnProbeOK, u.m.vpnProbeFail)
	default:
		text = tr("节点未检测 · 点「延迟测试」做真实 OpenVPN 握手与下载测速")
	}
	u.txt(c, x+24, y+2, w-48, h-10, text, u.f.f9, th.text)
	if u.m.vpnProbeTotal > 0 {
		ratio := float64(u.m.vpnProbeDone) / float64(u.m.vpnProbeTotal)
		if ratio > 1 {
			ratio = 1
		}
		if ratio < 0 {
			ratio = 0
		}
		u.fillRound(c, th.accent, u.r(x+16, y+h-7, (w-32)*ratio, 3), 2)
	}
}

// vpnPickerHeader 是出口地区弹窗的标题行：固定的「出口地区」标签，加两枚
// 常驻按钮——「延迟测试」(vpnprobe) 与「刷新」(vpnrefresh)。弹窗宽度已放大
// 到 440，两枚按钮并排各 76px、间隔 8px，与标题文字互不相交。
func (u *natUI) vpnPickerHeader(c *walk.Canvas, x, y, w, h float64) {
	const (
		bw  = 76.0
		bh  = 26.0
		gap = 8.0
	)
	// 标题给右侧两枚按钮让出空间：2*bw + gap + 左右各 16 padding。
	u.txt(c, x+16, y+(h-20)/2, w-32-2*bw-gap-8, 20, tr("出口地区"), u.f.f10b, th.text)
	by := y + (h-bh)/2
	probeR := u.r(x+w-16-2*bw-gap, by, bw, bh)
	refreshR := u.r(x+w-16-bw, by, bw, bh)

	// 延迟测试：busy 时置灰并显示「测试中…」，同时不再注册热区（禁用），
	// 与刷新按钮 busy 时的处理保持一致。
	plabel := tr("延迟测试")
	pcol := th.accent
	pbg := th.accentSoft
	if u.m.vpnProbeBusy {
		plabel = tr("测试中…")
		pcol = th.faint
		pbg = th.chip
	}
	u.fillRound(c, pbg, probeR, ctrlRadius)
	u.textC(c, plabel, u.f.f9, pcol, probeR)
	if !u.m.vpnProbeBusy {
		u.addSpot("vpnprobe", probeR, true)
	}

	// 刷新：保持原有样式与 busy 处理。
	label := tr("刷新")
	col := th.accent
	bg := th.accentSoft
	if u.m.vpnPoolBusy {
		label = tr("刷新中…")
		col = th.faint
		bg = th.chip
	}
	u.fillRound(c, bg, refreshR, ctrlRadius)
	u.textC(c, label, u.f.f9, col, refreshR)
	if !u.m.vpnPoolBusy {
		u.addSpot("vpnrefresh", refreshR, true)
	}
}

// vpnProbeCancelFn 保存当前在飞的测速取消函数。它只在 GUI 线程被读写
// （runVPNProbe 入口、经 u.sync 回投的完成回调、重复点击入口），无需加锁。
// 窗口退出时 u.cancel() 取消 u.ctx，由此派生的 ctx 会随之结束。
var vpnProbeCancelFn context.CancelFunc

// vpnProbeCandidates 决定这一轮测速测哪些节点：
//   - 指定节点 → 只测那一个；
//   - 选了国家（或弹窗里展开了某国）→ 该国全部节点；
//   - 都没选 → 整个池子的全部节点，不再截断。
//
// 数据源是 picker 现有的 u.m.vpnNodes（model 里并无名为 vpnPool 的字段）。
func (u *natUI) vpnProbeCandidates() ([]vpnGateNode, string) {
	// 1) A pinned node wins: test exactly that one.
	if id := u.m.set.OpenVPNNode; id != "" {
		for i := range u.m.vpnNodes {
			if u.m.vpnNodes[i].id() == id {
				return []vpnGateNode{u.m.vpnNodes[i]}, tr("指定节点")
			}
		}
	}
	// 2) A chosen country (or the country row currently expanded in the
	//    picker) restricts the test to that country only.
	cc := u.m.set.OpenVPNRegion
	if cc == "" {
		cc = u.m.vpnExpanded
	}
	var nodes []vpnGateNode
	if cc != "" {
		nodes = u.vpnNodesIn(cc) // 已按延迟/测速排序
	}
	if len(nodes) == 0 {
		nodes = append([]vpnGateNode(nil), u.m.vpnNodes...)
		sortVPNGateNodesByLatency(nodes)
	}
	// 3) Nothing selected = every node in the pool. Truncating here is what made
	//    「全部」 look broken: only the first N were probed, every other row kept
	//    未检测, and the user read that as "整批测试失败".
	if cc != "" {
		return nodes, trf("指定国家 %s · 共 %d 个", strings.ToUpper(cc), len(nodes))
	}
	return nodes, trf("全部节点 · 共 %d 个", len(nodes))
}

// probeCarrier is the WARP base an OpenVPN probe dials through: the same
// outbound a real session uses, resolved once per run.
type probeCarrier struct {
	opts options
	ce   cachedEndpoint
	run  protoRun
}

// prepareProbeCarrier resolves a WARP endpoint + account for the probe. It runs
// off the GUI thread (account registration / a scan can take seconds).
func (u *natUI) prepareProbeCarrier() (*probeCarrier, error) {
	proto := u.m.proto
	if protoChained(proto) {
		proto = protoAWG
	}
	switch proto {
	case protoWG, protoAWG, protoMASQUE, protoMASQUEH2:
	default:
		proto = protoAWG
	}
	o := defaultConnectOptions(proto, false, false)
	u.m.set.apply(&o)
	if err := ensureAccount(u.ctx, o); err != nil {
		return nil, err
	}
	var results []cachedEndpoint
	// The cache key is the *scan* family, not the tunnel's ip_family. Reading it
	// with o.ipv6 while every writer uses scanFamilyV6() meant a user who had
	// once selected "IPv6 only" never found the cached endpoints: the probe then
	// fell back to direct dials, where VPN Gate relays are unreachable, and a
	// 46-node run reported 1/46 or 0/46.
	if cs, ok := cachedScanFor(proto, scanFamilyV6()); ok {
		results = cs.Results
	}
	prefer := u.m.pin
	if st, err := loadState(); err == nil && st.Endpoint != "" && prefer == "" && st.Proto == proto {
		prefer = st.Endpoint
	}
	if prefer != "" {
		if ce, ok := pickForced(results, prefer); ok {
			return &probeCarrier{opts: o, ce: ce, run: mustParseProto(proto)}, nil
		}
	}
	best, ok := pickBest(results)
	if !ok {
		return nil, fmt.Errorf("缓存里没有可用的 WARP 端点")
	}
	return &probeCarrier{opts: o, ce: best, run: mustParseProto(proto)}, nil
}

// probeRenderConfig 是测速 Render 回调的占位实现：生成一个含 openvpn 出站与
// MATCH 规则的最小 mihomo YAML。端口取 DefaultProbeConfig 的独立端口，
// rewriteProbePorts 会在每个节点/并发槽上再覆盖成真正隔离的端口。
//
// 注意：这里只搭出配置骨架，openvpn 出站真正需要的证书、加密参数来自
// vpnGateNode.Profile，尚未接入——握手不会成功。需主代理后续接真实渲染：
// 用 nodeID 找回节点并展开 mihomo 的 openvpn 字段，替换本方法即可。
// probeRenderConfig renders a REAL OpenVPN outbound for one relay. The probe
// must prove an actual OpenVPN handshake and carry real download bytes, so a
// stub proxy with only an IP and port is not enough: the certificate/cipher
// material comes from the cached VPN Gate profile, exactly as a connect does.
// The probe runner overwrites mixed-port / external-controller with isolated
// ports, so the values written here only have to be syntactically valid.
// No GEOIP/GEOSITE rules: the isolated WorkDir has no geodata.
func (u *natUI) probeRenderConfig(nodeID string) ([]byte, error) {
	cfg := DefaultProbeConfig()
	var node *vpnGateNode
	for i := range u.m.vpnNodes {
		if u.m.vpnNodes[i].id() == nodeID {
			node = &u.m.vpnNodes[i]
			break
		}
	}
	if node == nil {
		return nil, fmt.Errorf("测速找不到节点 %s，请先刷新节点列表", nodeID)
	}
	// Subscription mode: the relay has to be dialled through the front node,
	// exactly like the real session does. Probing it directly measured a route
	// the session never takes — and on a network where vpngate.net is blocked,
	// every row failed while the session itself was fine.
	if u.m.set.ConnMode == "subscription" {
		o := options{}
		u.m.set.apply(&o)
		prof, perr := parseOVPNProfile(node.Profile)
		if perr != nil {
			return nil, fmt.Errorf("节点 %s 的 OpenVPN 配置无效: %w", nodeID, perr)
		}
		return probeSubscriptionExitConfig(o, prof, cfg.MixedPort, cfg.APIPort)
	}
	// WARP mode: probe through the same WARP base the session uses. A direct
	// dial says nothing about a relay that is only reachable through the tunnel.
	if c := u.probeCarrier; c != nil {
		prof, perr := parseOVPNProfile(node.Profile)
		if perr != nil {
			return nil, fmt.Errorf("节点 %s 的 OpenVPN 配置无效: %w", nodeID, perr)
		}
		return probeCarrierExitConfig(c.opts, c.ce, c.run, prof, cfg.MixedPort, cfg.APIPort)
	}
	profile, err := parseOVPNProfile(node.Profile)
	if err != nil {
		return nil, fmt.Errorf("节点 %s 的 OpenVPN 配置无效: %w", nodeID, err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "mixed-port: %d\n", cfg.MixedPort)
	fmt.Fprintf(&b, "external-controller: 127.0.0.1:%d\n", cfg.APIPort)
	b.WriteString("mode: rule\nlog-level: info\nproxies:\n")
	writeYAML(&b, mihomoOpenVPNProxy(profile, 0), "  ", "- ")
	fmt.Fprintf(&b, "rules:\n  - MATCH,%s\n", mihomoOpenVPNName)
	return []byte(b.String()), nil
}

// runVPNProbe 对当前地区 Top 8 节点做真实 OpenVPN 测速。异步范式与
// refreshVPNGatePool 一致：置 busy → goroutine → u.sync 回投 → invalidate。
// ctx 由 u.ctx 派生，窗口退出自动取消；busy 时再次触发则取消上一次测速。
func (u *natUI) runVPNProbe() {
	if u.m.vpnProbeBusy {
		// 重复点击（或重绘前命中的旧热区）：取消上一次，不启动新的测速。
		if vpnProbeCancelFn != nil {
			vpnProbeCancelFn()
		}
		u.addLog(tr("延迟测试已取消"), false)
		u.invalidate()
		return
	}
	nodes, scope := u.vpnProbeCandidates()
	if len(nodes) == 0 {
		u.addLog(tr("暂无可测速节点，请先点「刷新」获取节点"), true)
		return
	}
	u.m.vpnProbeBusy = true
	u.m.vpnProbeDone = 0
	u.m.vpnProbeOK = 0
	u.m.vpnProbeFail = 0
	u.m.vpnProbeTotal = len(nodes)
	u.m.vpnProbeCurrent = tr("准备中")
	u.m.vpnProbeNote = scope
	u.addLog(trf("开始延迟测试：%s，共 %d 个节点（真实 OpenVPN 握手 + 下载）", scope, len(nodes)), false)
	u.invalidate()

	ctx, cancel := context.WithCancel(u.ctx)
	vpnProbeCancelFn = cancel

	cfg := DefaultProbeConfig() // Top 8 / 单节点 2MiB / 总 16MiB / 独立端口
	cfg.Render = u.probeRenderConfig
	cfg.Log = func(s string) {
		u.sync(func() { u.addLog(s, false) })
	}
	// Live progress for the row under the button; marshalled back to the GUI
	// thread because the probe workers run concurrently.
	cfg.Progress = func(done, total int, current string) {
		u.sync(func() {
			u.m.vpnProbeDone = done
			u.m.vpnProbeTotal = total
			u.m.vpnProbeCurrent = current
			u.invalidate()
		})
	}
	// 在 GUI 线程把候选快照成 []ProbeNode，goroutine 只读，避免并发触碰 model。
	pnodes := make([]ProbeNode, 0, len(nodes))
	for _, n := range nodes {
		pnodes = append(pnodes, ProbeNode{
			ID:     n.id(),
			Region: strings.ToUpper(n.CountryShort),
			// The relay's own endpoint, so the probe can drop a silent port in
			// three seconds instead of spending the whole node budget on it.
			Server: n.IP,
			Port:   n.Port,
			Proto:  n.Proto,
		})
	}
	// Snapshot the mode before leaving the GUI thread: settings can be edited
	// while the probe runs, and reading u.m.set from a worker is a data race.
	subMode := u.m.set.ConnMode == "subscription"
	go func() {
		// Probe through the same carrier the session will use. Dialling the
		// relay directly is what made a 94-node list look 90% dead: most of
		// these relays are only reachable through the tunnel.
		if subMode {
			cfg.SkipReachCheck = true
		} else if c, cerr := u.prepareProbeCarrier(); cerr == nil {
			u.probeCarrier = c
			cfg.SkipReachCheck = true
			u.sync(func() {
				u.addLog(trf("测速经 WARP 底座 %s（与真实连接同一条路径）", c.ce.Endpoint), false)
			})
		} else {
			u.sync(func() {
				u.addLog(tr("未找到可用 WARP 端点，本次按直连测速："+cerr.Error()), true)
			})
		}
		outcomes := RunOpenVPNProbe(ctx, cfg, pnodes)
		u.probeCarrier = nil
		u.sync(func() {
			cancel()
			vpnProbeCancelFn = nil
			u.m.vpnProbeBusy = false
			u.m.vpnProbeDone = len(outcomes)
			u.m.vpnProbeCurrent = ""
			okN, failN := 0, 0
			for _, o := range outcomes {
				// Publish 类型 / 延迟 / 速度 (or 失败) straight into the pool so
				// the picker rows update immediately, not on the next reload.
				class := ""
				for i := range u.m.vpnNodes {
					if u.m.vpnNodes[i].id() != o.NodeID {
						continue
					}
					class = u.m.vpnNodes[i].classTag()
					if u.m.probeResults == nil {
						u.m.probeResults = map[string]probeResult{}
					}
					if o.Err == nil && o.Bps > 0 {
						okN++
						rememberVPNGateSpeed(o.NodeID, o.Bps)
						u.m.probeResults[o.NodeID] = probeResult{State: "ok", MS: o.HandshakeMS, Bps: o.Bps}
						u.m.vpnNodes[i].ProbeState = "ok"
						u.m.vpnNodes[i].ProbeMS = o.HandshakeMS
						u.m.vpnNodes[i].LatencyMS = o.HandshakeMS
						u.m.vpnNodes[i].MeasuredBps = o.Bps
						u.m.vpnNodes[i].ProbeErr = ""
					} else {
						failN++
						u.m.probeResults[o.NodeID] = probeResult{State: "fail", Err: probeFailReason(o)}
						u.m.vpnNodes[i].ProbeState = "fail"
						u.m.vpnNodes[i].ProbeMS = 0
						u.m.vpnNodes[i].MeasuredBps = 0
						u.m.vpnNodes[i].ProbeErr = probeFailReason(o)
					}
					break
				}
				prefix := o.NodeID
				if class != "" {
					prefix += "[" + class + "]"
				}
				u.addLog(prefix+" "+o.Summary(), o.Err != nil)
			}
			u.m.vpnProbeOK = okN
			u.m.vpnProbeFail = failN
			u.m.vpnMeasured = true
			if ctx.Err() == nil {
				u.addLog(trf("延迟测试完成：成功 %d / 失败 %d（共 %d 个节点）", okN, failN, len(outcomes)), false)
			}
			u.invalidate()
		})
	}()
}

func (u *natUI) vpnCountryPopupRow(c *walk.Canvas, x, y, w, h float64, co vpnGateCountry, cur, expanded bool) {
	id := "vpncountry:" + co.CC
	r := u.r(x+6, y, w-12, h)
	if u.m.hover == id {
		u.fillRound(c, th.cardHover, r, ctrlRadius)
	}
	u.flagChip(c, x+16, y+(h-18)/2, 26, 18, co.CC)
	if expanded {
		u.icon(c, "chevron", x+48, y+h/2-6, 12, th.accent)
	} else {
		u.icon(c, "chevron", x+48, y+h/2-6, 12, th.faint)
	}
	col := th.text
	if cur {
		col = th.accent
	}
	u.txt(c, x+68, y+(h-20)/2, w-68-134, 20, vpnCountryName(co), u.f.f10, col)
	u.textR(c, vpnCountrySub(co), u.f.f8, th.faint, u.r(x+w-128, y+(h-18)/2, 112, 18))
	u.addSpot(id, r, true)
}

// vpnClassColor is the phone client's slot colour: residential green, the
// datacenter fleet gold. Dark mode lightens the two accents; the light values
// are the phone's own #1B7F3B / #8A6D3B.
func (u *natUI) vpnClassColor(class string) walk.Color {
	dark := darkNow(u.m.set)
	switch class {
	case "residential":
		if dark {
			return rx(110, 205, 150)
		}
		return rx(27, 127, 59)
	case "datacenter":
		if dark {
			return rx(205, 170, 105)
		}
		return rx(138, 109, 59)
	}
	return th.text
}

func (u *natUI) vpnNodePopupRow(c *walk.Canvas, x, y, w, h float64, n vpnGateNode, cur bool) {
	id := "pickvpnnode:" + n.id()
	r := u.r(x+6, y, w-12, h)
	if u.m.hover == id {
		u.fillRound(c, th.cardHover, r, ctrlRadius)
	}
	u.circleFill(c, th.faint, x+20, y+h/2, 3)
	// Slot only, coloured by class; the class word is inside the slot name.
	u.txt(c, x+34, y+(h-20)/2, w-34-124, 20, u.vpnNodeSlot(n), u.f.f10, u.vpnClassColor(n.classKey()))
	latCol := th.faint
	switch n.ProbeState {
	case "ok":
		latCol = th.ok
	case "fail":
		latCol = rx(214, 69, 69)
	}
	u.textR(c, vpnNodeLatencyLabel(n), u.f.f8, latCol, u.r(x+w-150, y+(h-18)/2, 96, 18))
	if cur {
		u.textC(c, "✓", u.f.f10, th.accent, u.r(x+w-46, y, 28, h))
	}
	u.addSpot(id, r, true)
}

func (u *natUI) vpnRegionPopupRow(c *walk.Canvas, x, y, w, h float64, cc, name, sub string, cur bool) {
	id := "pickvpnregion:" + cc
	r := u.r(x+6, y, w-12, h)
	if u.m.hover == id {
		u.fillRound(c, th.cardHover, r, ctrlRadius)
	}
	if cc == "" {
		u.icon(c, "globe", x+16, y+h/2-8, 16, th.dim)
	} else {
		u.icon(c, "globe", x+30, y+h/2-7, 14, th.dim)
	}
	col := th.text
	if cur {
		col = th.accent
	}
	if sub == "" {
		// Phone parity: the top auto row is one full-width label with only a
		// tick on the right, so it never gets truncated by a side note.
		u.txt(c, x+54, y+(h-20)/2, w-54-54, 20, name, u.f.f10, col)
		if cur {
			u.textC(c, "✓", u.f.f10, th.accent, u.r(x+w-46, y, 28, h))
		}
	} else {
		u.txt(c, x+54, y+(h-20)/2, w-54-134, 20, name, u.f.f10, col)
		u.textR(c, sub, u.f.f8, th.faint, u.r(x+w-128, y+(h-18)/2, 112, 18))
	}
	u.addSpot(id, r, true)
}

// vpnRegionNames covers the countries VPN Gate actually serves, in the same
// Chinese the rest of the UI uses. The pool's own CountryLong is the fallback:
// a country outside this table still gets a usable row instead of a bare code.
var vpnRegionNames = map[string]string{
	"JP": "日本", "KR": "韩国", "US": "美国", "GB": "英国", "DE": "德国",
	"FR": "法国", "CA": "加拿大", "NL": "荷兰", "RU": "俄罗斯", "SG": "新加坡",
	"HK": "中国香港", "TW": "中国台湾", "TH": "泰国", "VN": "越南", "IN": "印度",
	"AU": "澳大利亚", "BR": "巴西", "TR": "土耳其", "PL": "波兰", "SE": "瑞典",
	"CH": "瑞士", "IT": "意大利", "ES": "西班牙", "MY": "马来西亚", "ID": "印度尼西亚",
	"PH": "菲律宾", "UA": "乌克兰", "RO": "罗马尼亚", "CZ": "捷克", "AT": "奥地利",
	"BE": "比利时", "DK": "丹麦", "NO": "挪威", "FI": "芬兰", "IE": "爱尔兰",
	"PT": "葡萄牙", "MX": "墨西哥", "AR": "阿根廷", "CL": "智利", "ZA": "南非",
	"EG": "埃及", "AE": "阿联酋", "IL": "以色列", "SA": "沙特阿拉伯", "KZ": "哈萨克斯坦",
	"GE": "格鲁吉亚", "MD": "摩尔多瓦", "BG": "保加利亚", "HU": "匈牙利", "GR": "希腊",
	"RS": "塞尔维亚", "HR": "克罗地亚", "SK": "斯洛伐克", "SI": "斯洛文尼亚", "LT": "立陶宛",
	"LV": "拉脱维亚", "EE": "爱沙尼亚", "IS": "冰岛", "NZ": "新西兰", "CO": "哥伦比亚",
	"PE": "秘鲁", "IR": "伊朗", "IQ": "伊拉克", "JO": "约旦", "LB": "黎巴嫩",
	"CY": "塞浦路斯", "MT": "马耳他", "LU": "卢森堡", "MO": "中国澳门", "KH": "柬埔寨",
	"MM": "缅甸", "NP": "尼泊尔", "BD": "孟加拉国", "PK": "巴基斯坦", "LK": "斯里兰卡",
	"MN": "蒙古",
}

// vpnRegionName is the dropdown label for a VPN Gate country: the Chinese name
// when known, otherwise the pool's English country name, otherwise the code.
func vpnRegionName(cc string) string {
	cc = strings.ToUpper(cc)
	if zh, ok := vpnRegionNames[cc]; ok {
		return tr(zh)
	}
	return cc
}

// vpnCountryName names one pool entry, using its CountryLong when the Chinese
// table does not know the code.
func vpnCountryName(c vpnGateCountry) string {
	if zh, ok := vpnRegionNames[c.CC]; ok {
		return tr(zh)
	}
	if c.Name != "" {
		return c.Name
	}
	return c.CC
}

// vpnCountryLabel is vpnCountryName for a code whose pool entry may not be
// loaded right now (the dropdown redraws before the first pool refresh).
func (u *natUI) vpnCountryLabel(cc string) string {
	for _, c := range u.m.vpnCountries {
		if c.CC == cc {
			return vpnCountryName(c)
		}
	}
	return vpnRegionName(cc)
}

// regionOption is one Psiphon egress country. The Chinese name is the i18n
// key; the English name doubles as the popup's second line.
type regionOption struct{ cc, zh, en string }

// psiphonRegionsFallback is the built-in egress table shown before the first
// successful Psiphon run. Afterwards the dropdown uses the live list Psiphon
// itself reports (see currentPsiphonRegions).
var psiphonRegionsFallback = []regionOption{
	{"US", "美国", "United States"},
	{"GB", "英国", "United Kingdom"},
	{"DE", "德国", "Germany"},
	{"FR", "法国", "France"},
	{"NL", "荷兰", "Netherlands"},
	{"CA", "加拿大", "Canada"},
	{"JP", "日本", "Japan"},
	{"KR", "韩国", "South Korea"},
	{"SG", "新加坡", "Singapore"},
	{"HK", "中国香港", "Hong Kong"},
	{"IN", "印度", "India"},
	{"AU", "澳大利亚", "Australia"},
}

// regionEnglishNames is the popup's second line for every country the shared
// Chinese table knows; codes outside it fall back to the code itself.
var regionEnglishNames = map[string]string{
	"JP": "Japan", "KR": "South Korea", "US": "United States", "GB": "United Kingdom", "DE": "Germany",
	"FR": "France", "CA": "Canada", "NL": "Netherlands", "RU": "Russia", "SG": "Singapore",
	"HK": "Hong Kong", "TW": "Taiwan, China", "TH": "Thailand", "VN": "Vietnam", "IN": "India",
	"AU": "Australia", "BR": "Brazil", "TR": "Turkey", "PL": "Poland", "SE": "Sweden",
	"CH": "Switzerland", "IT": "Italy", "ES": "Spain", "MY": "Malaysia", "ID": "Indonesia",
	"PH": "Philippines", "UA": "Ukraine", "RO": "Romania", "CZ": "Czechia", "AT": "Austria",
	"BE": "Belgium", "DK": "Denmark", "NO": "Norway", "FI": "Finland", "IE": "Ireland",
	"PT": "Portugal", "MX": "Mexico", "AR": "Argentina", "CL": "Chile", "ZA": "South Africa",
	"EG": "Egypt", "AE": "United Arab Emirates", "IL": "Israel", "SA": "Saudi Arabia", "KZ": "Kazakhstan",
	"GE": "Georgia", "MD": "Moldova", "BG": "Bulgaria", "HU": "Hungary", "GR": "Greece",
	"RS": "Serbia", "HR": "Croatia", "SK": "Slovakia", "SI": "Slovenia", "LT": "Lithuania",
	"LV": "Latvia", "EE": "Estonia", "IS": "Iceland", "NZ": "New Zealand", "CO": "Colombia",
	"PE": "Peru", "IR": "Iran", "IQ": "Iraq", "JO": "Jordan", "LB": "Lebanon",
	"CY": "Cyprus", "MT": "Malta", "LU": "Luxembourg", "MO": "Macao, China", "KH": "Cambodia",
	"MM": "Myanmar", "NP": "Nepal", "BD": "Bangladesh", "PK": "Pakistan", "LK": "Sri Lanka",
	"MN": "Mongolia",
}

// psiphonRegionOption names one live region code: Chinese from the shared
// country table, English from the English table, otherwise the code itself.
func psiphonRegionOption(cc string) regionOption {
	zh, en := cc, cc
	if name, ok := vpnRegionNames[cc]; ok {
		zh = name
	}
	if name, ok := regionEnglishNames[cc]; ok {
		en = name
	}
	return regionOption{cc: cc, zh: zh, en: en}
}

// currentPsiphonRegions is the dropdown's live list: the latest egress set
// Psiphon reported (cached in psiphon-regions.json, refreshed on every run),
// falling back to the built-in table before the first successful run. Memoized
// by file mtime so repaints do not re-read the file; all callers run on the UI
// thread, so no lock is needed.
var (
	regionCacheMTime time.Time
	regionCacheList  []regionOption
	regionCacheInit  bool
)

func currentPsiphonRegions() []regionOption {
	var mt time.Time
	if p := psiphonRegionsPath(); p != "" {
		if fi, err := os.Stat(p); err == nil {
			mt = fi.ModTime()
		}
	}
	if regionCacheInit && mt.Equal(regionCacheMTime) {
		return regionCacheList
	}
	regionCacheInit = true
	regionCacheMTime = mt
	codes := loadPsiphonRegions()
	if len(codes) == 0 {
		regionCacheList = psiphonRegionsFallback
		return regionCacheList
	}
	list := make([]regionOption, 0, len(codes))
	for _, cc := range codes {
		list = append(list, psiphonRegionOption(cc))
	}
	regionCacheList = list
	return list
}

// displayRegions covers codes shown on the home geo tile that are not
// selectable Psiphon egress options (the exit table must not offer the local
// country, but the tile still has to name it).
var displayRegions = map[string]regionOption{
	"CN": {"CN", "中国", "China"},
}

func regionOptionByCC(cc string) (regionOption, bool) {
	for _, r := range currentPsiphonRegions() {
		if r.cc == cc {
			return r, true
		}
	}
	if r, ok := displayRegions[cc]; ok {
		return r, true
	}
	// A saved region Psiphon no longer offers still deserves a real name.
	if _, ok := vpnRegionNames[cc]; ok {
		return psiphonRegionOption(cc), true
	}
	return regionOption{}, false
}

// regionName is the main display name: automatic, the translated country
// name, or the raw code when it is not in the table.
func regionName(cc string) string {
	if cc == "" {
		return tr("自动选择")
	}
	if r, ok := regionOptionByCC(cc); ok {
		return tr(r.zh)
	}
	return cc
}

// regionLabel is the info card's country line: the Chinese name plus the ISO
// code, so the row identifies the country in either language ("中国 · CN").
func regionLabel(cc string) string {
	if cc == "" {
		return tr("自动选择")
	}
	return regionName(cc) + " · " + strings.ToUpper(cc)
}

// regionSubName is the popup's second line: the English name, always in
// English — it is a proper noun.
func regionSubName(cc string) string {
	if cc == "" {
		return "Automatic"
	}
	if r, ok := regionOptionByCC(cc); ok {
		return r.en
	}
	return ""
}

// protoDisplayName is the human protocol name used by the dropdown: the names
// the user asked for — WireGuard / AWG / GOOL / MASQUE H2 / MASQUE H3.
