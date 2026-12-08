//go:build windows

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/xhwarp/warp-client/internal/core"
)

func (u *natUI) action(id string) {
	m := u.m
	switch {
	case id == "connect":
		if m.connecting {
			// Cancelling is the only sensible meaning of the click while the
			// pipeline runs; swallowing it made the button look dead.
			u.cancelConnect()
			return
		}
		if m.connected {
			u.doDisconnect()
		} else {
			u.doConnect()
		}
	case strings.HasPrefix(id, "proto:"):
		p := strings.TrimPrefix(id, "proto:")
		m.dropOpen = ""
		if p != m.proto {
			// Capability gate: never switch to (let alone render) a protocol
			// the installed core cannot parse — say so instead.
			if !u.protoOK(p) {
				u.addLog(trf("当前 Core 不支持 %s 协议，请升级 Core（Mihomo 官方最新版）", protoLabel(p)), true)
				return
			}
			m.proto = p
			m.pin = ""
			// Nested protocols cannot carry IPv6 (inner MTU is below the v6
			// minimum), so the family follows the capability down to v4 rather
			// than letting the page offer a choice the renderer would ignore.
			// Subscription mode has no WARP tunnel, so the gate skips it.
			if m.set.ConnMode != "subscription" && !protoV6Capable(p) && m.set.IPFamily != famV4 {
				u.mutateSettings(func(s *clientSettings) {
					s.IPFamily = famV4
					s.Pin = ""
				})
			}
			m.scroll = 0
			u.reloadEndpoints(false)
			u.invalidate()
			// Hot switch: a live connection swaps protocols without making
			// the user disconnect by hand first.
			if m.connected {
				u.doSwitch()
			}
		}
	case id == "psiphon":
		if !u.exitV6OK() {
			u.addLog(tr("仅 IPv6 模式下不能启用出口：Psiphon 服务器经 IPv4 出网"), true)
			return
		}
		m.psiphon = !m.psiphon
		// The two exits replace the same thing; enabling one turns the other
		// off instead of letting a file/UI carry both.
		if m.psiphon {
			m.openvpn = false
			// The stacked exit is v4-only. Clamp the live family now:
			// saveSettings normalizes a copy, so without this the in-memory
			// selector would keep offering a v6 the session cannot carry.
			if m.set.IPFamily != famV4 {
				m.pin = ""
				u.mutateSettings(func(s *clientSettings) {
					s.IPFamily = famV4
					s.Pin = ""
				})
			}
		}
		u.invalidate()
		// Hot switch, like the protocol chips: a live connection swaps its exit
		// without making the user disconnect by hand first.
		if m.connected && u.exitOK() && !m.working && !m.connecting {
			u.doSwitch()
		}
	case id == "openvpn":
		if !u.exitOK() || !u.exitV6OK() {
			return
		}
		m.openvpn = !m.openvpn
		if m.openvpn {
			m.psiphon = false
			// VPN Gate is v4 end to end; clamp the family like Psiphon does.
			if m.set.IPFamily != famV4 {
				m.pin = ""
				u.mutateSettings(func(s *clientSettings) {
					s.IPFamily = famV4
					s.Pin = ""
				})
			}
		}
		u.invalidate()
		if m.openvpn {
			// Manual refresh only. Turning the switch on must not fetch the
			// pool from the network behind the user's back.
			u.loadVPNGateCacheOnly()
		}
		if m.connected && !m.working && !m.connecting {
			u.doSwitch()
		}
	case id == "drop:region", id == "drop:vpnregion", id == "drop:proto", id == "drop:family", id == "drop:preset", id == "drop:capture", id == "drop:homenode", id == "drop:connmode", id == "drop:addmenu", id == "drop:submgr":
		which := strings.TrimPrefix(id, "drop:")
		if m.dropOpen == which {
			m.dropOpen = ""
		} else {
			m.dropOpen = which
			if which == "vpnregion" {
				m.vpnScroll = 0
				// Opening the picker never refreshes the pool and never runs a
				// TCP probe. Both actions are triggered only by their buttons.
				u.loadVPNGateCacheOnly()
			}
			if which == "region" {
				m.regionScroll = 0
				u.regionEnsureSelectedVisible()
			}
			if which == "homenode" {
				m.homeNodeScroll = 0
			}
			if which == "submgr" {
				m.subMgrScroll = 0
			}
		}
		u.debugLogf(fmt.Sprintf("action %s -> dropOpen=%q page=%q", id, m.dropOpen, m.page))
		u.invalidate()
	case id == "vpnrefresh":
		u.refreshVPNGatePool(true)
	case id == "vpnprobe":
		u.runVPNProbe()
	case id == "suburl":
		m.dropOpen = ""
		u.importSubscriptionURL()
	case id == "subfile":
		m.dropOpen = ""
		u.importSubscriptionFile()
	case id == "subclip":
		m.dropOpen = ""
		u.importSubscriptionClipboard()
	case id == "subqr":
		m.dropOpen = ""
		u.importSubscriptionQR()
	case id == "subsingle":
		m.dropOpen = ""
		u.importSingleProxy()
	case id == "subrefresh":
		m.dropOpen = ""
		u.refreshSubscriptions()
	case strings.HasPrefix(id, "connmode:"):
		mode := strings.TrimPrefix(id, "connmode:")
		m.dropOpen = ""
		if mode != m.set.ConnMode && (mode == "warp" || mode == "subscription") {
			m.set.ConnMode = mode
			// The family gate depends on the mode (a subscription node carries
			// its own v6 capability): re-clamp the live copy so it matches the
			// normalized file saveSettings writes.
			m.set.normalize()
			m.pin = m.set.Pin
			if err := saveSettings(m.set); err != nil {
				u.addLog(tr("设置保存失败: ")+err.Error(), true)
			}
			label := tr("WARP 模式")
			if mode == "subscription" {
				label = tr("订阅模式")
			}
			u.addLog(tr("模式切换")+": "+label, false)
			m.scroll = 0
		}
		u.invalidate()
	case id == "submode":
		u.toggleConnMode()
	case id == "subnodes":
		// The home-page pill in subscription mode is the front-node selector:
		// the actual picking happens on the node page, which owns the grid.
		u.gotoPage(pageNodes)
	case id == "subdelay":
		u.testSubscriptionDelays()
	case id == "subauto":
		m.dropOpen = ""
		u.toggleSubAuto()
	case strings.HasPrefix(id, "subpick:"):
		m.dropOpen = ""
		u.pickSubscriptionProxy(strings.TrimPrefix(id, "subpick:"))
	case id == "subrefreshcur":
		u.refreshCurrentSub()
	case id == "submgr:import":
		u.subMgrImport()
	case strings.HasPrefix(id, "subswitch:"):
		// "" is the "全部订阅" row, so an empty suffix is a real target.
		u.switchSubscription(strings.TrimPrefix(id, "subswitch:"))
	case strings.HasPrefix(id, "subedit:"):
		u.editSubscription(strings.TrimPrefix(id, "subedit:"))
	case strings.HasPrefix(id, "subdel:"):
		u.deleteSubscription(strings.TrimPrefix(id, "subdel:"))
	case strings.HasPrefix(id, "vpncountry:"):
		cc := strings.TrimPrefix(id, "vpncountry:")
		if strings.EqualFold(m.vpnExpanded, cc) {
			m.vpnExpanded = ""
		} else {
			m.vpnExpanded = cc
			for i, row := range u.vpnPopupRows() {
				if row.kind == vpnRowCountry && row.cc == cc {
					u.vpnEnsureRowVisible(i)
					break
				}
			}
		}
		u.invalidate()
	case strings.HasPrefix(id, "pickvpnnode:"):
		nid := strings.TrimPrefix(id, "pickvpnnode:")
		node, ok := u.vpnNodeByID(nid)
		if !ok {
			return
		}
		m.dropOpen = ""
		if m.set.OpenVPNNode != nid || m.set.OpenVPNRegion != node.CountryShort {
			u.mutateSettings(func(s *clientSettings) {
				s.OpenVPNNode = nid
				s.OpenVPNRegion = node.CountryShort
			})
			if m.connected && m.openvpn && !m.working && !m.connecting {
				u.doSwitch()
			}
		}
		u.invalidate()
	case strings.HasPrefix(id, "pickvpnregion:"):
		cc := strings.TrimPrefix(id, "pickvpnregion:")
		m.dropOpen = ""
		if m.set.OpenVPNRegion != cc || m.set.OpenVPNNode != "" {
			u.mutateSettings(func(s *clientSettings) {
				s.OpenVPNRegion = cc
				s.OpenVPNNode = ""
			})
			// The region shapes only the relay: a live OpenVPN session
			// re-applies it by reconnecting.
			if m.connected && m.openvpn && !m.working && !m.connecting {
				u.doSwitch()
			}
		}
		u.invalidate()
	case strings.HasPrefix(id, "pickregion:"):
		cc := strings.TrimPrefix(id, "pickregion:")
		m.dropOpen = ""
		if m.set.PsiphonRegion != cc {
			u.mutateSettings(func(s *clientSettings) { s.PsiphonRegion = cc })
			// The region shapes only a Psiphon exit: like the exit switch, a
			// live Psiphon session re-applies it by reconnecting.
			if m.connected && m.psiphon && u.exitOK() && !m.working && !m.connecting {
				u.doSwitch()
			}
		}
		u.invalidate()
	case strings.HasPrefix(id, "pickfamily:"):
		f := strings.TrimPrefix(id, "pickfamily:")
		m.dropOpen = ""
		if f != famV4 && f != famV6 && f != famBoth {
			u.invalidate()
			return
		}
		if f != famV4 && !u.familyV6OK() {
			if m.psiphon || m.openvpn {
				u.addLog(tr("叠加出口仅支持 IPv4：请先关闭出口"), true)
			} else {
				u.addLog(trf("%s 不支持 IPv6：请先切换协议", protoDisplayName(m.proto)), true)
			}
			u.invalidate()
			return
		}
		if m.set.IPFamily != f {
			u.mutateSettings(func(s *clientSettings) { s.IPFamily = f })
			// normalize drops a pinned node that belongs to the other family.
			m.pin = m.set.Pin
		}
		u.invalidate()
	case id == "copyip":
		if ip := u.displayIP(); ip != "" {
			if err := setClipboardText(ip); err != nil {
				u.addLog(tr("复制失败")+": "+err.Error(), true)
			} else {
				u.addLog(tr("已复制到剪贴板"), false)
			}
			u.invalidate()
		}
	case id == "outer:wg" || id == "outer:awg":
		p := strings.TrimPrefix(id, "outer:")
		if m.outerProto != p && !m.working && !m.connecting {
			m.outerProto = p
			u.invalidate()
			if m.connected && m.proto == protoWWarp {
				u.doSwitch()
			}
		}
	case id == "inner:wg" || id == "inner:awg":
		p := strings.TrimPrefix(id, "inner:")
		if m.innerProto != p && !m.working && !m.connecting {
			m.innerProto = p
			u.invalidate()
			if m.connected && m.proto == protoWWarp {
				u.doSwitch()
			}
		}
	case id == "pin:clear":
		m.pin = ""
		u.mutateSettings(func(s *clientSettings) { s.Pin = "" })
		u.invalidate()
	case strings.HasPrefix(id, "row:"):
		m.pin = strings.TrimPrefix(id, "row:")
		u.mutateSettings(func(s *clientSettings) { s.Pin = m.pin })
		u.invalidate()
	case id == "core":
		u.doCore()
	case id == "rescannow":
		// In subscription mode the refresh button belongs to the node list on
		// screen: re-download the subscriptions. Sweeping WARP endpoints there
		// refreshed a pool the mode never uses.
		if u.m.set.ConnMode == "subscription" {
			u.refreshSubscriptions()
			return
		}
		u.reloadEndpoints(true)
	case id == "logclear":
		u.m.logs = nil
		u.m.logScroll = 0
		u.invalidate()
	case id == "proxyretry":
		go u.retryProxySet()
	case id == "logcopy":
		if len(u.m.logs) == 0 {
			return
		}
		if err := setClipboardText(u.logText()); err != nil {
			u.addLog(tr("复制失败")+": "+err.Error(), true)
		} else {
			u.addLog(trf("%d 行日志已复制到剪贴板", len(u.m.logs)), false)
		}
		u.invalidate()
	default:
		// Page switcher, settings, about and update: all defined in
		// gui_pages_windows.go, keyed by their id prefix.
		u.actionPages(id)
	}
}

func (u *natUI) doConnect() {
	m := u.m
	if m.connecting || m.working {
		return
	}
	// The stop list is the one thing that outranks the button: a stopped code
	// explains itself instead of starting a pipeline that would fail anyway.
	if m.control.Stopped {
		u.addLog(tr("远程控制：客户端已停用，无法连接"), true)
		u.controlStoppedDialog()
		return
	}
	m.connecting = true
	m.working = true
	m.cancelling = false
	u.connectAsync()
}

// connectAsync runs the connect pipeline in the background; the caller has
// already set the busy flags (doConnect for a plain connect, doSwitch after
// its disconnect phase finished on the GUI thread).
func (u *natUI) connectAsync() {
	m := u.m
	u.stateEpoch.Add(1)
	m.connectAt = time.Now()
	// The pipeline gets its own context so the button can cancel one attempt
	// without touching the window's lifetime.
	ctx, cancel := context.WithCancel(u.ctx)
	u.connectCancel = cancel
	u.persistSession()
	o := defaultConnectOptions(m.proto, m.set.CaptureMode == captureTun, m.set.Rescan)
	// Settings-page knobs ride on top of the session choices: ports, DNS,
	// IPv6, MTU, system proxy and split tunnelling.
	m.set.apply(&o)
	// Only an endpoint the user explicitly pinned becomes -pick. Falling back
	// to the best endpoint here would pin the connect to that single
	// candidate: no rotation to the next cached endpoint, no fresh-scan retry
	// - one half-dead endpoint then fails the whole connect (and every
	// protocol's best going half-dead looks like "nothing connects").
	o.pick = m.pin
	// Psiphon / OpenVPN are orthogonal exit switches, never protocols, and are
	// mutually exclusive: V2 wins when both somehow arrive set. In WARP mode
	// they need a plain WG/AWG/MASQUE underlay; in subscription mode the
	// imported node is the underlay, so the leftover proto must not veto them.
	switch {
	case m.openvpn && u.exitOK():
		o.openvpnMode = true
		o.openvpnRegion = m.set.OpenVPNRegion
		o.openvpnNodePin = m.set.OpenVPNNode
	case m.psiphon && u.exitOK():
		o.psiphonMode = true
	}
	if m.proto == protoWWarp {
		// WARP-in-WARP: runConnectCmd normalises this into the engine's chain
		// form (outer carrier + inner tunnel + auto-picked outer endpoint);
		// the GUI only contributes the two protocol choices.
		o.outerProto = m.outerProto
		o.innerProto = m.innerProto
	}
	proto := m.proto
	// Tee the mihomo core's stdout into the log panel: the pipe is drained by a
	// scanner that feeds each line back to the GUI thread, and closes by itself
	// once the core dies (EOF) or the window does (ctx).
	pr, pw := io.Pipe()
	o.coreLog = pw
	// A busy session makes the core emit thousands of lines a minute. Posting
	// one u.sync per line blocked the reader on the UI thread and buried the
	// repaint queue — the "after a while the window stops responding" report.
	// Lines are queued instead and flushed in batches; a full queue DROPS rather
	// than blocks, because blocking here would back up into the core's stdout
	// and stall the tunnel itself.
	type coreLine struct {
		lv  int
		msg string
	}
	lines := make(chan coreLine, 1024)
	dropped := 0
	go func() {
		t := time.NewTicker(150 * time.Millisecond)
		defer t.Stop()
		batch := make([]coreLine, 0, 64)
		flush := func() {
			if len(batch) == 0 {
				return
			}
			out := batch
			batch = make([]coreLine, 0, 64)
			u.sync(func() {
				for _, l := range out {
					u.addLogFull(l.msg, l.lv, true)
				}
				u.invalidate()
			})
		}
		for {
			select {
			case <-u.ctx.Done():
				return
			case l, ok := <-lines:
				if !ok {
					flush()
					return
				}
				batch = append(batch, l)
				if len(batch) >= 64 {
					flush()
				}
			case <-t.C:
				flush()
			}
		}
	}()
	go func() {
		sc := bufio.NewScanner(pr)
		// Closing the read end unblocks the exec copier once the scanner exits
		// (window closed), so the pipe can never wedge the child's stdout.
		defer pr.Close()
		defer close(lines)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			select {
			case <-u.ctx.Done():
				return
			default:
			}
			lv, msg := parseCoreLine(line)
			select {
			case lines <- coreLine{lv: lv, msg: msg}:
			default:
				dropped++
				if dropped == 1 || dropped%2000 == 0 {
					n := dropped
					u.sync(func() {
						u.addLog(trf("核心日志过多，已丢弃 %d 行（连接不受影响）", n), false)
					})
				}
			}
		}
	}()
	go func() {
		connectStage = u.connectStageHook
		defer func() { connectStage = nil }()
		err := runConnectCmd(ctx, o)
		_ = pw.Close()
		cancel()
		u.sync(func() {
			u.connectCancel = nil
			u.stateEpoch.Add(1)
			u.m.connecting = false
			u.m.working = false
			u.m.cancelling = false
			u.m.connectAt = time.Time{}
			// Reflect the outcome immediately: leaving connected untouched here
			// let the button flash "connect" between the spinner stopping and
			// the status loop's next 2s poll picking up the new state.
			u.m.connected = err == nil
			// Refresh the status from disk too: the cached one predates this
			// connect, and its stale proxy_warn flashed the blocked banner for
			// a second even when this connect set the proxy fine.
			if st, lerr := loadState(); lerr == nil {
				u.m.status = st
			}
			if err != nil {
				if errors.Is(err, context.Canceled) {
					u.m.connected = false
					u.m.spin = 0
					u.addLog(tr("已取消连接"), false)
					u.invalidate()
					// The attempt may have started a core before it noticed the
					// cancellation: reap it and put the host proxy back, or the
					// next connect finds the mixed port taken.
					go func() {
						if dir, derr := coreDir(); derr == nil {
							core.KillStaleCores(core.CoreInDir(dir))
						}
						_ = runDisconnectCmd(context.Background(), options{mixedPort: core.DefaultMixedPort})
					}()
					return
				}
				u.addLog(err.Error(), true)
			} else {
				u.addLog("已连接", false)
				// A new session starts with a clean slate: any "proxy lost" note
				// from a previous run describes a session that no longer exists.
				u.m.proxyLost = false
				clearProxyLost()
				// No automatic pool refresh after connecting: the user decides
				// when to refresh via the button in the region picker.
				if u.m.openvpn {
					u.loadVPNGateCacheOnly()
				}
			}
			u.applyEndpoints(proto)
			u.invalidate()
		})
	}()
	u.invalidate()
}

func (u *natUI) connectStageHook(s string) {
	u.sync(func() {
		u.addLogStage(s)
		u.invalidate()
	})
}

// cancelConnect aborts an attempt that is still in flight. The pipeline notices
// its context and returns; the disconnect cleanup runs alongside it so a core
// that was already started does not outlive the cancelled attempt.
func (u *natUI) cancelConnect() {
	cancel := u.connectCancel
	if cancel == nil {
		return
	}
	u.connectCancel = nil
	cancel()
	u.m.cancelling = true
	u.addLog(tr("正在取消连接…"), false)
	u.invalidate()
	// Nothing else happens here on purpose. The pipeline returns at its next
	// checkpoint and connectAsync's completion owns the cleanup; running the
	// disconnect in parallel raced it — the pipeline could start its core right
	// after the cleanup finished, and the attempt then reported success minutes
	// after the user had cancelled.
}

func (u *natUI) doDisconnect() {
	// Not connecting: the button shows a busy "断开中" while working, so the
	// connect animation/label must not appear for a disconnect.
	u.stateEpoch.Add(1)
	u.m.working = true
	go func() {
		err := runDisconnectCmd(u.ctx, options{mixedPort: core.DefaultMixedPort})
		u.sync(func() {
			u.stateEpoch.Add(1)
			u.m.connecting = false
			u.m.working = false
			u.m.connected = false
			// The session this note described is over; leaving it behind would
			// make the next launch read a stale warning.
			u.m.proxyLost = false
			clearProxyLost()
			if err != nil {
				u.addLog(err.Error(), true)
			} else {
				u.addLog("已断开", false)
			}
			// Refresh from disk so the tiles/banner reflect the disconnect
			// immediately instead of on the next 2s poll.
			if st, lerr := loadState(); lerr == nil {
				u.m.status = st
			}
			u.invalidate()
		})
	}()
	u.invalidate()
}

// doSwitch swaps protocols on a live connection: disconnect, then reconnect
// with the new selection. The working flag keeps the button busy for the
// whole sequence; the elevated proxy daemon (when needed) makes both the
// restore and the re-set silent — no second UAC prompt.
func (u *natUI) doSwitch() {
	m := u.m
	if m.working || m.connecting {
		return
	}
	m.connecting = true
	m.working = true
	u.addLog("切换协议：断开当前连接并重连…", false)
	go func() {
		_ = runDisconnectCmd(u.ctx, options{mixedPort: core.DefaultMixedPort})
		u.sync(func() { u.connectAsync() })
	}()
	u.invalidate()
}

func (u *natUI) doCore() {
	if u.m.coreBusy {
		return
	}
	dir, err := coreDir()
	if err != nil {
		u.addLog(err.Error(), true)
		return
	}
	u.m.coreBusy = true
	u.addLog("下载/检查 Clash 核心…", false)
	go func() {
		_, err := core.EnsureBinary(dir, "")
		u.sync(func() {
			u.m.coreBusy = false
			if err != nil {
				u.addLog("核心失败: "+err.Error(), true)
			} else {
				u.addLog("核心已就绪", false)
			}
			u.refreshCoreCard(dir)
			u.invalidate()
		})
		if err == nil {
			// The binary may have been replaced at the same path: drop the
			// cached probe result and re-ask the new core what it supports.
			resetCoreCapabilityCache()
			go u.probeCore()
		}
	}()
	u.invalidate()
}

func (u *natUI) refreshCoreCard(dir string) {
	u.m.coreInstalled = false
	u.m.coreSize = 0
	if fi, err := os.Stat(core.CoreInDir(dir)); err == nil && !fi.IsDir() {
		u.m.coreInstalled = true
		u.m.coreSize = fi.Size()
	}
}
