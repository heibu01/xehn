//go:build windows

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xhwarp/warp-client/internal/core"
)

// ---------------------------------------------------------------------------
// Workers
// ---------------------------------------------------------------------------

// controlLoop re-reads the published stop list while the window is open: a
// session running when its code gets stopped is torn down on the next tick,
// not on the next restart.
func (u *natUI) controlLoop() {
	t := time.NewTicker(controlCheckEvery)
	defer t.Stop()
	for {
		select {
		case <-u.ctx.Done():
			return
		case <-t.C:
			u.sync(func() { u.startControlCheck(false) })
		}
	}
}

// startControlCheck runs on the GUI thread: it touches the model, then hands
// the fetch to a worker that reports back through sync. manual is the About
// page's button — only a manual check reports an unreachable list, because a
// periodic one saying "still offline" every quarter hour is just noise.
func (u *natUI) startControlCheck(manual bool) {
	if !u.controlChecking.CompareAndSwap(false, true) {
		return
	}
	u.m.controlBusy = true
	u.invalidate()
	code := u.m.set.ControlCode
	prev := u.m.control
	go func() {
		st := evaluateControl(u.ctx, code, prev)
		u.sync(func() {
			u.controlChecking.Store(false)
			u.m.controlBusy = false
			wasStopped := u.m.control.Stopped
			u.m.control = st
			if err := saveControlState(st); err != nil {
				u.addLog(tr("远程控制状态保存失败")+": "+err.Error(), true)
			}
			switch {
			case st.Stopped && !wasStopped:
				u.addLog(tr("远程控制：本机控制码已被停用"), true)
				if u.m.connected && !u.m.working {
					u.doDisconnect()
				}
				u.controlStoppedDialog()
			case st.Stopped:
				// Already known: keep a live session down, but do not repeat
				// the dialog on every tick.
				if u.m.connected && !u.m.working {
					u.doDisconnect()
				}
				if manual {
					u.controlStoppedDialog()
				}
			case manual && !st.Reached:
				u.addLog(tr("远程控制：停用名单不可达（网络受限），沿用上次结果"), true)
			case manual:
				u.addLog(tr("远程控制：控制码正常"), false)
			}
			u.invalidate()
		})
	}()
}

// guardLogLoop mirrors the detached health guard's findings into the log panel.
// The guard is a separate process whose stderr lands in xehn.log, not in this
// window's in-memory log; without this mirror a guard-driven repair or give-up
// flips the home tile to "disconnected" with no explanation on screen (the
// "connected then disconnected, but the log says nothing" report). Only lines
// the guard tags with [guard] are surfaced, so the GUI's own file output and the
// core's chatter are not duplicated here.
func (u *natUI) guardLogLoop() {
	home, err := appDir()
	if err != nil {
		return
	}
	path := filepath.Join(home, "xehn.log")
	var offset int64
	if fi, serr := os.Stat(path); serr == nil {
		offset = fi.Size()
	}
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-u.ctx.Done():
			return
		case <-t.C:
		}
		f, oerr := os.Open(path)
		if oerr != nil {
			continue
		}
		fi, serr := f.Stat()
		if serr != nil {
			f.Close()
			continue
		}
		if fi.Size() < offset {
			offset = 0 // truncated or rotated
		}
		if fi.Size() == offset {
			f.Close()
			continue
		}
		if _, serr := f.Seek(offset, io.SeekStart); serr != nil {
			f.Close()
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(f, 1<<20))
		f.Close()
		// Consume only complete lines so a line being appended concurrently is
		// not split across two ticks.
		end := strings.LastIndexByte(string(data), '\n')
		if end < 0 {
			continue
		}
		offset += int64(end + 1)
		for _, line := range strings.Split(string(data[:end+1]), "\n") {
			line = strings.TrimRight(line, "\r")
			i := strings.Index(line, "[guard]")
			if i < 0 {
				continue
			}
			txt := strings.TrimSpace(line[i+len("[guard]"):])
			if txt == "" {
				continue
			}
			bad := strings.Contains(txt, "失败") || strings.Contains(txt, "断开") ||
				strings.Contains(txt, "无法") || strings.Contains(txt, "结束会话")
			u.sync(func() { u.addLog("守护："+txt, bad) })
		}
	}
}

func (u *natUI) statusLoop() {
	// A killed client, a crash or a reboot leaves connected:true plus the
	// PREVIOUS exit IP/country in state.json. The first tick would otherwise
	// paint that stale (often US) exit for seconds before the idle probe
	// corrects it — the "starts as America, then shows the local IP" report.
	// A live mihomo answers its local API instantly; if it does not, there is
	// no session to display. Do this once at startup, not on every tick.
	if st, err := loadState(); err == nil && st.Connected {
		if _, _, terr := core.Traffic(st.APIPort); terr != nil {
			st.Connected = false
			st.ExitIP, st.Country, st.Colo, st.NodeCity = "", "", "", ""
			st.CorePID, st.PsiphonPID = 0, 0
			_ = saveState(st)
		}
	}
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	var blocker string
	localTick := 0
	var lip, lcc, lcity string
	// Consecutive failed tunnel probes. An endpoint DPI tears down
	// mid-session leaves a Connected light over a dark tunnel — the exact
	// "shows connected but every page fails" state this client must never
	// show. Three misses in a row (≥6s, and each probe already waits 8s on
	// a hanging tunnel) is death; one slow answer must not trip it.
	tunnelFails := 0
	const tunnelFailLimit = 3
	for {
		select {
		case <-u.ctx.Done():
			return
		case <-t.C:
		}
		epoch := u.stateEpoch.Load()
		st, err := loadState()
		if err != nil {
			st = clientState{}
		}
		// The proxy-blocked banner names the usual suspect once, off the GUI
		// thread; the result outlives the loop variable.
		if st.ProxyWarn != "" && !u.m.blockerChecked {
			u.m.blockerChecked = true
			blocker = core.DetectProxyBlocker()
		}
		var exIP, cc, colo, city string
		var lat int64 = -1
		var up, down int64 = -1, -1
		if st.Connected {
			// Start from the persisted values and only override with fields the
			// probe actually returned: a CN egress gets 403/empty JSON from
			// speed.cloudflare.com/meta, and blanking the country/colo that the
			// connect itself verified makes them flicker off right after
			// "Connected" appears.
			exIP, cc, colo, city = st.ExitIP, st.Country, st.Colo, st.NodeCity
			if st.OpenVPNMode && st.OpenVPNNode != nil {
				// The relay is the egress; the carrier's WARP country is not.
				// Older sessions saved that carrier country into Country, so
				// the node's ISO code is the only trustworthy flag source.
				if ncc := strings.ToUpper(st.OpenVPNNode.CountryShort); ncc != "" {
					cc = ncc
				}
				colo, city = "", ""
			}
			if probe, perr := fetchSessionProbe(st.MixedPort, st.Family); perr == nil {
				tunnelFails = 0
				if probe.ExitIP != "" {
					exIP = probe.ExitIP
				}
				if probe.Country != "" {
					cc = probe.Country
				}
				if probe.Colo != "" {
					colo = probe.Colo
				}
				if probe.NodeCity != "" {
					city = probe.NodeCity
				}
			} else {
				tunnelFails++
			}
			if d, err := core.ProxyDelay(st.APIPort, "WARP", "http://www.gstatic.com/generate_204"); err == nil {
				lat = d
			}
			if u2, d2, err := core.Traffic(st.APIPort); err == nil {
				up, down = u2, d2
			}
			// Ownership decides who is allowed to repair, and it is decided by
			// the claim: this GUI only gets it when nobody else holds it -
			// which in practice means the detached guard from a CLI connect
			// keeps the job it already has, and this window stays a watcher.
			// Only a session with no living owner (the guard killed outright,
			// then no process caught it) leaves the claim free for this tick.
			// "Auto repair" is the user's switch over all of this: off means the
			// session is left alone, and this window does not even claim it, so
			// nobody else stands aside for a window that has opted out.
			ownsHealth := false
			if u.m.set.AutoRepair {
				ownsHealth = claimHealthOwner(os.Getpid())
			}

			// Tunnel death: the state says Connected but the data plane has
			// not answered three probes in a row. Repair it first - rotate to
			// another cached endpoint - and only stop when nothing left can
			// carry traffic. Disconnecting used to be the first move, which
			// put every repair on the user as another click, and the same dead
			// endpoint answered that click because only a failing verify ever
			// marked it dead. Never fires while a connect/disconnect/switch is
			// in flight: those own the state. Never fires unowned either -
			// another process already owns repair, and doing it anyway is how
			// two schedules end up killing each other's cores.
			if tunnelFails >= tunnelFailLimit && ownsHealth && !u.m.working && !u.m.connecting && u.repairing.CompareAndSwap(false, true) {
				tunnelFails = 0
				openvpnSession := st.OpenVPNMode
				u.sync(func() {
					if openvpnSession {
						u.addLog("数据面无响应（VPN Gate 出口失效）：正在更换出口节点…", true)
					} else {
						u.addLog("数据面无响应（端点已失效）：正在自动切换到备用端点…", true)
					}
				})
				go func(st clientState) {
					defer u.repairing.Store(false)
					logf := func(s string) {
						u.sync(func() { u.addLog(s, false) })
					}
					var (
						newState clientState
						ok       bool
					)
					if st.OpenVPNMode {
						// Relay first: a VPN Gate node churns far faster than the
						// WARP underlay, and rotating the underlay would silently
						// drop the exit the user chose.
						newState, ok = repairOpenVPNOnce(u.ctx, st, logf)
					} else {
						opts := optionsFromState(st)
						tried := map[string]bool{}
						newState, ok = repairOnce(u.ctx, opts, st.Endpoint, tried, logf)
						if !ok {
							// Every cached candidate failed too: the cache is
							// stale as a whole. One fresh scan, then admit defeat.
							logf("缓存端点全部失活，重新扫描…")
							opts.scanNow = true
							newState, ok = repairOnce(u.ctx, opts, st.Endpoint, tried, logf)
						}
					}
					if ok {
						u.sync(func() {
							u.stateEpoch.Add(1)
							u.m.status = newState
							u.m.connected = true
							u.addLog("已自动恢复：新端点 "+newState.Endpoint, false)
							u.invalidate()
						})
						return
					}
					giveUp(logf)
					u.sync(func() {
						u.stateEpoch.Add(1)
						u.m.connected = false
						u.m.connecting = false
						u.m.working = false
						if st2, lerr := loadState(); lerr == nil {
							u.m.status = st2
						}
						u.addLog("隧道已断开：代理已恢复、核心已停止。请重新点击连接", true)
						u.invalidate()
					})
				}(st)
			}
		} else {
			tunnelFails = 0
			// Idle: the tiles show the machine itself. Latency is a direct
			// TCP handshake; the public geo probe is throttled once it has an
			// answer (every 15th tick ≈ 30s) but retries briskly until the
			// first success, so a failed first lookup does not blank the tile
			// for half a minute.
			lat = directLatency()
			interval := 15
			if lip == "" {
				interval = 3
			}
			if localTick%interval == 1 {
				if ip, cc, city, err := fetchLocalProbe(); err == nil {
					lip, lcc, lcity = ip, cc, city
				}
			}
			localTick++
		}
		u.sync(func() {
			if u.stateEpoch.Load() != epoch {
				// A connect/disconnect/repair landed while this tick was
				// probing; its snapshot is older than the state already shown.
				return
			}
			// Persist a CONFIRMED exit once, for every mode (not just
			// OpenVPN). Otherwise each tick re-reads the WARP carrier's US
			// from state.json, a successful probe paints GB, and the next
			// failed probe falls back to US — the US/GB flicker.
			if st.Connected && cc != "" && st.Country != cc {
				st.Country, st.Colo, st.NodeCity, st.ExitIP = cc, colo, city, exIP
				_ = saveState(st)
			}
			st.ExitIP, st.Country, st.Colo, st.NodeCity = exIP, cc, colo, city
			u.m.status = st
			u.m.proxyBlocker = blocker
			// Keep watching the host proxy for the whole session. Another client
			// (v2rayN rewrites WinINET on its own timer) can take it away minutes
			// after connect; the tunnel stays up, the window keeps saying 已连接,
			// and every browser goes out directly — the user believes they are on
			// Psiphon while their ISP sees the real address.
			if u.m.connected && !st.TUN && !st.NoProxy && st.MixedPort > 0 {
				if !core.SystemProxyEnabledAt(st.MixedPort) {
					if !u.m.proxyLost {
						u.m.proxyLost = true
						u.addLog(trf("系统代理已被其它程序改动，当前流量可能未经过隧道（应为 127.0.0.1:%d）", st.MixedPort), true)
					}
				} else if u.m.proxyLost {
					u.m.proxyLost = false
					u.addLog(tr("系统代理已恢复，流量重新经过隧道"), false)
				}
			} else if u.m.proxyLost {
				u.m.proxyLost = false
			}
			// While an attempt is in flight the pipeline owns this flag. A poll
			// that read state.json before the cancel landed must not flip the
			// button back to "已连接" afterwards — that is the "cancelled, then
			// suddenly connected" report.
			if !u.m.connecting && !u.m.cancelling && !u.m.working {
				u.m.connected = st.Connected
			}
			// Recompute on a slow cadence, not just when empty: a machine that
			// gains a Docker/WSL adapter mid-session would otherwise keep
			// advertising a 172.x address that no phone can reach, and a Wi-Fi
			// switch changes the answer too. Enumerating adapters is a few
			// hundred microseconds, so every 30s is free.
			if u.m.localLan == "" || localTick%15 == 0 {
				if ip := localLanIP(); ip != "" {
					u.m.localLan = ip
				}
			}
			// Periodic stale-proxy sweep. The startup heal runs while an orphan
			// core from a killed session may still hold the port, so it sees a
			// listener and backs off; that core then dies and the host proxy is
			// left pointing at nothing. Re-checking once a minute while idle
			// catches that window without ever touching a live session.
			if time.Since(u.lastHealAt) > time.Minute &&
				!u.m.connected && !u.m.connecting && !u.m.working {
				u.lastHealAt = time.Now()
				port := u.m.set.MixedPort
				go func() {
					if healProxyIfStale(port) {
						u.sync(func() {
							u.addLog(trf("已清理残留的系统代理（127.0.0.1:%d，端口已无监听）", port), false)
						})
					}
				}()
			}
			if lip != "" {
				u.m.localIP, u.m.localCC, u.m.localCity = lip, lcc, lcity
			}
			if lat >= 0 {
				u.m.latency = lat
				u.m.samples = append(u.m.samples, lat)
				if len(u.m.samples) > 120 {
					u.m.samples = u.m.samples[len(u.m.samples)-120:]
				}
			}
			if up >= 0 && down >= 0 {
				u.m.upRates = append(u.m.upRates, up)
				u.m.downRates = append(u.m.downRates, down)
				if len(u.m.upRates) > 120 {
					u.m.upRates = u.m.upRates[len(u.m.upRates)-120:]
				}
				if len(u.m.downRates) > 120 {
					u.m.downRates = u.m.downRates[len(u.m.downRates)-120:]
				}
				if up > u.m.peakUp {
					u.m.peakUp = up
				}
				if down > u.m.peakDown {
					u.m.peakDown = down
				}
			}
			if !st.Connected && (len(u.m.upRates) > 0 || len(u.m.downRates) > 0) {
				u.m.upRates, u.m.downRates = nil, nil
				u.m.peakUp, u.m.peakDown = 0, 0
				u.m.sessionUp, u.m.sessionDown = 0, 0
				u.m.shareBytes = [5]int64{}
				u.m.shareTotal = 0
			}
			// Never clobber the busy flag while a connect/disconnect is in
			// flight: first-use connects spend minutes scanning, and wiping
			// the spinner every poll made the button look dead and allowed
			// double-clicks to start overlapping connects.
			if !st.Connected && !u.m.working {
				u.m.connecting = false
			}
			u.invalidate()
		})
	}
}

func (u *natUI) spinLoop() {
	// 16ms (~60fps) drives the connect button while a connect/disconnect is in
	// flight, and the page-switch slide. On the home page the hexagon's slow
	// breathing glow (2.2-4.5s cycles) only needs ~7.5fps (every 8th tick), so
	// idle repaints cost half what they did at 15fps on old machines; other
	// pages cost nothing when nothing animates.
	t := time.NewTicker(16 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-u.ctx.Done():
			return
		case <-t.C:
		}
		u.sync(func() {
			// A minimised or hidden window cannot show a frame, so nothing below
			// is worth painting. The spin counter still advances so the glow and
			// spinners resume mid-cycle when the window comes back.
			hidden := u.windowHidden()
			if u.m.connecting || u.m.working {
				u.m.spin++
				if hidden {
					return
				}
				u.invalidate()
				return
			}
			// The subscription latency test turns a per-node spinner; ~20fps
			// (every 3rd tick) is smooth enough and only runs while testing.
			if u.m.page == pageNodes && u.subDelayBusy.Load() {
				u.m.spin++
				if u.m.spin%3 == 0 && !hidden {
					u.invalidate()
				}
				return
			}
			if u.m.page == "home" {
				u.m.spin++
				if u.m.spin%8 == 0 && !hidden {
					u.invalidate()
				}
				return
			}
			if time.Since(u.pageAnimAt) < 260*time.Millisecond && !hidden {
				u.invalidate()
			}
		})
	}
}

// windowHidden reports a minimised or hidden window. Painting a window nobody
// can see is the last idle cost worth removing: the home page repaints ~7.8fps
// for its breathing glow and the connect button runs at 60fps, which a
// background client should not pay.
func (u *natUI) windowHidden() bool {
	if u.mw == nil || !u.mw.Visible() {
		return true
	}
	h := u.mw.Handle()
	if h == 0 {
		return true
	}
	r, _, _ := proc("IsIconic").Call(uintptr(h))
	return r != 0
}
