//go:build windows

package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/xhwarp/warp-client/internal/core"
)

func (u *natUI) reloadEndpoints(force bool) {
	proto := u.m.proto
	outer, inner := u.m.outerProto, u.m.innerProto
	if force {
		go func() {
			if !u.rescanBusy.CompareAndSwap(false, true) {
				u.sync(func() { u.addLog(tr("已有扫描在进行中，忽略重复点击"), false) })
				return
			}
			defer u.rescanBusy.Store(false)
			opts := defaultConnectOptions(proto, false, true)
			if proto == protoWWarp {
				// Mirror runConnectCmd's chain normalisation: a wwarp scan is
				// the inner scan through an auto-picked outer endpoint, never
				// a scan of "wwarp" as a wire protocol.
				opts.outerProto = outer
				opts.innerProto = inner
				if err := ensureAccount(u.ctx, opts); err != nil {
					u.sync(func() {
						u.addLog("账号加载失败: "+err.Error(), true)
						u.invalidate()
					})
					return
				}
				u.sync(func() { u.addLog("[WARP-in-WARP] 选择外层端点…", false) })
				endpoint, err := pickOuterEndpoint(u.ctx, opts)
				if err != nil {
					u.sync(func() {
						u.addLog("外层端点获取失败: "+err.Error(), true)
						u.invalidate()
					})
					return
				}
				opts.through = endpoint
				opts.proto = opts.outerProto
				u.sync(func() {
					u.addLog(fmt.Sprintf("[WARP-in-WARP] 外层端点 %s，扫描内层端点…", endpoint), false)
				})
			}
			u.sync(func() { u.addLog("重新扫描 WARP 端点（可能需要 1-2 分钟）…", false) })
			_, _, err := runCachedScan(u.ctx, opts)
			u.sync(func() {
				if err != nil {
					u.addLog("扫描失败: "+err.Error(), true)
				} else {
					u.addLog("扫描完成", false)
				}
				u.applyEndpoints(proto)
				u.invalidate()
			})
		}()
		return
	}
	u.applyEndpoints(proto)
}

// refreshVPNGatePool reloads the VPN Gate country list for the OpenVPN region
// dropdown. The cached list answers immediately; a stale or empty cache is
// refreshed off-thread. The fetch tries direct HTTPS, then the live mixed port,
// then a throwaway WARP tunnel — the last one is what makes the list work on
// networks that block vpngate.net (and when the selected WARP endpoint died).
// force (optional) skips the cache age check, for the popup's retry action.
func (u *natUI) refreshVPNGatePool(force ...bool) {
	if u.m.vpnPoolBusy {
		if len(force) > 0 && force[0] {
			u.addLog(tr("VPN Gate 节点正在刷新中…"), false)
			u.invalidate()
		}
		return
	}
	forced := len(force) > 0 && force[0]
	nodes, at := loadVPNGateCache()
	stale := forced || len(nodes) == 0 || time.Since(at) >= vpnGateCacheTTL
	if len(nodes) > 0 {
		u.m.vpnNodes = nodes
		u.m.vpnCountries = vpnGateCountries(nodes)
	}
	if !stale {
		u.invalidate()
		return
	}
	u.m.vpnPoolBusy = true
	u.m.vpnPoolNote = tr("正在获取 VPN Gate 节点…")
	u.addLog(tr("正在获取 VPN Gate 节点…"), false)
	u.invalidate()
	go func() {
		fresh, route, err := u.fetchVPNGatePool()
		if len(fresh) > 0 {
			saveVPNGateCache(fresh)
		}
		u.sync(func() {
			u.m.vpnPoolBusy = false
			switch {
			case len(fresh) > 0:
				u.m.vpnNodes = fresh
				u.m.vpnCountries = vpnGateCountries(fresh)
				// A refresh is a pure list fetch: rows stay 未检测 until the
				// user presses 延迟测试. No TCP probe runs here.
				u.m.vpnMeasured = false
				u.m.vpnPoolNote = ""
				u.addLog(trf("VPN Gate 节点获取成功：%d 个节点，%d 个国家（%s）",
					len(fresh), len(u.m.vpnCountries), tr(route)), false)
			case len(u.m.vpnNodes) == 0:
				if err != nil {
					u.m.vpnPoolNote = trf("节点列表获取失败：%s（点击重试）", vpnShortErr(err))
					u.addLog(trf("VPN Gate 节点获取失败：%s", vpnShortErr(err)), true)
				} else {
					u.m.vpnPoolNote = tr("节点列表获取失败：请点击重试")
					u.addLog(tr("VPN Gate 节点获取失败：节点列表为空"), true)
				}
			default:
				// Keep the stale countries usable; the note is only shown when
				// the popup has nothing else to display.
				u.m.vpnPoolNote = ""
				if err != nil {
					u.addLog(trf("VPN Gate 节点刷新失败：%s（沿用缓存列表）", vpnShortErr(err)), true)
				}
			}
			u.invalidate()
		})
	}()
}

// loadVPNGateCacheOnly fills the picker from the on-disk cache. No network
// request, no classification lookup and no TCP probe: startup, switch toggle
// and opening the region picker must never fetch or measure anything. Only the
// 刷新 button may fetch live data, and only 延迟测试 may measure a node.
func (u *natUI) loadVPNGateCacheOnly() {
	nodes, _ := loadVPNGateCache()
	if len(nodes) == 0 {
		return
	}
	u.m.vpnNodes = nodes
	u.m.vpnCountries = vpnGateCountries(nodes)
	// A fresh read carries no measurements: rows show 未检测 until the user
	// runs the manual OpenVPN handshake/speed test.
	u.m.vpnMeasured = false
}

// fetchVPNGatePool pulls the node list and classifies it off the GUI thread.
// It deliberately does NOT measure latency: a refresh is a pure list fetch.
// The only latency/speed numbers shown are real OpenVPN handshake + download
// results produced by the manual 延迟测试 button.
func (u *natUI) fetchVPNGatePool() ([]vpnGateNode, string, error) {
	directErr := error(nil)
	if raw, err := fetchVPNGateDirect(u.ctx); err == nil {
		if nodes := parseVPNGateCSV(raw); len(nodes) > 0 {
			u.classifyVPNGatePool(nodes, nil)
			sortVPNGateNodesByLatency(nodes)
			return nodes, "直连", nil
		}
		directErr = fmt.Errorf("VPN Gate 返回的列表为空")
	} else {
		directErr = err
	}

	proxyErr := directErr
	if st, lerr := loadState(); lerr == nil && st.Connected && st.MixedPort > 0 {
		if raw, perr := fetchVPNGateViaProxy(u.ctx, st.MixedPort); perr == nil {
			if nodes := parseVPNGateCSV(raw); len(nodes) > 0 {
				u.classifyVPNGatePool(nodes, vpnGateProxyClient(st.MixedPort, 15*time.Second))
				sortVPNGateNodesByLatency(nodes)
				return nodes, "本机代理", nil
			}
		} else {
			proxyErr = perr
		}
	}

	// Subscription mode has no WARP tunnel to fall back on, and building one
	// here would contradict the mode. The honest fallback is the mode's own
	// first hop: fetch through the imported node the session would use. Without
	// this, a network that blocks vpngate.net directly left subscription mode
	// with no way to refresh the exit pool at all ("无法拉取节点").
	if u.m.set.ConnMode == "subscription" {
		u.sync(func() {
			u.m.vpnPoolNote = tr("直连不可用，正在经订阅节点获取节点…")
			u.addLog(tr("直连不可用，正在经订阅节点获取节点…"), false)
			u.invalidate()
		})
		var lastErr error
		fronts := subscriptionFronts(u.m.set)
		for i, front := range fronts {
			if i > 0 {
				prev := fronts[i-1]
				u.sync(func() {
					u.addLog(trf("前置节点 %s 不可用，换下一个…", prev), false)
					u.invalidate()
				})
			}
			nodes, serr := fetchVPNGateViaSubscription(u.ctx, u.m.set.CustomProxies, front)
			if serr == nil {
				return nodes, "订阅节点", nil
			}
			lastErr = serr
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("没有可用于抓取的订阅节点")
		}
		return nil, "", fmt.Errorf("%s；订阅节点: %s", vpnShortErr(directErr), vpnShortErr(lastErr))
	}
	u.sync(func() {
		u.m.vpnPoolNote = tr("直连不可用，正在经 WARP 获取节点…")
		u.addLog(tr("直连不可用，正在经 WARP 获取节点…"), false)
		u.invalidate()
	})
	nodes, werr := u.fetchVPNGatePoolViaWARP()
	if werr != nil {
		return nil, "", fmt.Errorf("%s；WARP: %s", vpnShortErr(proxyErr), vpnShortErr(werr))
	}
	return nodes, "WARP 隧道", nil
}

// classifyVPNGatePool runs the two-source IP classification. proxyClient is
// non-nil when the pool itself was fetched through the local proxy.
func (u *natUI) classifyVPNGatePool(nodes []vpnGateNode, proxyClient *http.Client) {
	u.sync(func() { u.m.vpnPoolNote = tr("正在识别家宽/机房节点…") })
	client := proxyClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	enrichCtx, cancel := context.WithTimeout(u.ctx, 25*time.Second)
	defer cancel()
	_, _ = enrichVPNGateClasses(enrichCtx, client, nodes)
}

// fetchVPNGatePoolViaWARP builds a throwaway tunnel on the protocol the user
// actually connects with and fetches through it. The endpoint preference is the
// user's selected endpoint first, then the last endpoint that ever worked, then
// the cached scan — a half-dead selection costs one handshake, not the fetch.
func (u *natUI) fetchVPNGatePoolViaWARP() ([]vpnGateNode, error) {
	underlay := u.m.proto
	if protoChained(underlay) {
		underlay = protoAWG
	}
	switch underlay {
	case protoWG, protoAWG, protoMASQUE, protoMASQUEH2:
	default:
		underlay = protoAWG
	}
	opts := defaultConnectOptions(underlay, false, false)
	if err := ensureAccount(u.ctx, opts); err != nil {
		return nil, err
	}
	var results []cachedEndpoint
	if cs, ok := cachedScanFor(underlay, scanFamilyV6()); ok {
		results = cs.Results
	}
	prefer := u.m.pin
	if st, err := loadState(); err == nil && st.Endpoint != "" && prefer == "" && st.Proto == underlay {
		prefer = st.Endpoint
	}
	run := mustParseProto(underlay)
	if len(results) == 0 {
		// No scan cache to fall back on. Try the remembered endpoint first —
		// it is usually still alive and a scan costs one to two minutes — but a
		// dead selection must not end the fetch: scan and try again instead.
		quickErr := error(nil)
		if prefer != "" || loadVPNGateUnderlay() != "" {
			if nodes, err := fetchVPNGateNodesViaWARP(u.ctx, nil, run, prefer); err == nil {
				return nodes, nil
			} else {
				quickErr = err
				// Both remembered endpoints were just proved dead; spending a
				// slot on them again after the scan would waste a third of the
				// retry budget.
				prefer = ""
			}
		}
		u.sync(func() {
			u.m.vpnPoolNote = tr("正在扫描 WARP 端点（约 1-2 分钟）…")
			u.addLog(tr("正在扫描 WARP 端点（约 1-2 分钟）…"), false)
			u.invalidate()
		})
		fresh, _, err := runCachedScan(u.ctx, opts)
		if err != nil {
			if quickErr != nil {
				return nil, fmt.Errorf("%s；扫描: %s", vpnShortErr(quickErr), vpnShortErr(err))
			}
			return nil, err
		}
		results = fresh
	}
	// Bound the whole attempt: a dead peer makes every round-trip wait for its
	// timeout, and two endpoints can hold the "正在获取" note for minutes.
	fctx, fcancel := context.WithTimeout(u.ctx, 50*time.Second)
	nodes, ferr := fetchVPNGateNodesViaWARP(fctx, results, run, prefer)
	fcancel()
	if ferr == nil {
		return nodes, nil
	}
	// The cached endpoints carried nothing. That is the normal state after the
	// network moved (or after a bad scan): a WireGuard tunnel to a dead peer
	// still "starts", so the cache keeps claiming the endpoint is working.
	// One forced rescan and one retry — this is what makes WARP mode able to
	// fetch the list again instead of reporting failure forever.
	if len(results) > 0 {
		u.sync(func() {
			u.m.vpnPoolNote = tr("缓存端点无法转发，重新扫描 WARP 端点（约 1-2 分钟）…")
			u.addLog(tr("缓存端点无法转发，重新扫描 WARP 端点（约 1-2 分钟）…"), false)
			u.invalidate()
		})
		scanOpts := opts
		scanOpts.scanNow = true
		fresh, _, serr := runCachedScan(u.ctx, scanOpts)
		if serr == nil && len(fresh) > 0 {
			rctx, rcancel := context.WithTimeout(u.ctx, 50*time.Second)
			nodes, rerr := fetchVPNGateNodesViaWARP(rctx, fresh, run, "")
			rcancel()
			if rerr == nil {
				return nodes, nil
			}
			return nil, fmt.Errorf("%s；重扫后仍失败: %s", vpnShortErr(ferr), vpnShortErr(rerr))
		}
		if serr != nil {
			return nil, fmt.Errorf("%s；重扫: %s", vpnShortErr(ferr), vpnShortErr(serr))
		}
	}
	return nil, ferr
}

// protoOK reports whether the installed core parses this protocol's config.
// Before the probe finishes (or with no core installed) it optimistically
// returns true: the connect pipeline runs the authoritative gate anyway.
func (u *natUI) protoOK(p string) bool {
	if !u.m.coreInstalled || u.m.capab == nil {
		return true
	}
	return u.m.capab[p]
}

// exitOK reports whether the stacked exits (Psiphon / VPN Gate) are available.
// Subscription mode has no WARP tunnel — the imported node is the underlay —
// so the leftover WARP protocol choice must not veto the exits there. WARP
// mode still excludes chained protocols, whose nested tunnel cannot carry a
// third hop.
func (u *natUI) exitOK() bool {
	return u.m.set.ConnMode == "subscription" || !protoChained(u.m.proto)
}

// exitV6OK reports whether an exit can work on an IPv6-only tunnel. Neither
// exit can: VPN Gate relays are IPv4-only (and mihomo's openvpn outbound cannot
// carry a v6 tunnel at all), and Psiphon's own servers are reached over IPv4.
// A v6-only tunnel has no route to either target, so the switches are disabled
// instead of being left to fail after a 30-second connect attempt.
func (u *natUI) exitV6OK() bool {
	return u.m.set.IPFamily != famV6
}

// probeCore stats the core binary and, when present, asks it which protocols
// it can actually parse (`mihomo -t` on a minimal config per protocol). The
// result drives the protocol tiles (unsupported ones are visibly marked) and
// the version line. Runs off the GUI thread; probeCoreCapabilities caches, so
// repeat calls are cheap.
// coreMissingHint explains a missing core in terms the user can act on: the
// two causes look identical in a log line but need different fixes.
func coreMissingHint(dir, bin string) string {
	if _, err := os.Stat(dir); err != nil {
		return tr("内核缺失：当前目录下没有 core 文件夹。请解压整个压缩包后再运行 xehn.exe（不要只把 exe 单独拿出来）。")
	}
	if fi, err := os.Stat(bin); err == nil && fi.Size() == 0 {
		return tr("内核文件 core\\mihomo.exe 是 0 字节（下载或解压中断），请删掉它后用底栏「核心」按钮重新下载。")
	}
	return tr("内核缺失：core\\mihomo.exe 不存在。多数情况是被杀毒软件隔离，请把 XEHN 目录加入白名单后，用底栏「核心」按钮重新下载。")
}

func (u *natUI) probeCore() {
	dir, err := coreDir()
	if err != nil {
		return
	}
	u.sync(func() { u.refreshCoreCard(dir) })
	bin := core.CoreInDir(dir)
	if fi, err := os.Stat(bin); err != nil || fi.Size() == 0 {
		// Say which of the two very different problems this is. "Core missing"
		// has two causes that need opposite fixes: the user ran the bare exe
		// without the rest of the archive, or a security product removed
		// mihomo.exe after extraction.
		u.sync(func() {
			u.addLog(coreMissingHint(dir, bin), true)
		})
		return
	}
	ver, supported, perr := probeCoreCapabilities(bin, dir)
	u.sync(func() {
		u.m.coreVersion = ver
		u.m.capab = supported
		if perr != nil {
			u.addLog("Core 能力探测失败: "+perr.Error(), true)
			// A file that exists but cannot be executed is almost always a
			// security product or Smart App Control, not a broken download.
			// Give the exact recovery steps instead of the generic "请升级核心".
			u.addLog(tr("核心文件存在却无法运行时：请把 XEHN 目录加入杀毒软件白名单；右键 xehn.exe 与 core\\mihomo.exe → 属性 → 勾选「解除锁定」；Windows 安全中心检查「智能应用控制」是否拦截。完成后重启程序"), true)
		} else {
			var ok []string
			for _, r := range protoRuns {
				if supported[r.name] {
					ok = append(ok, protoLabel(r.name))
				}
			}
			u.addLog("Core "+ver+" 就绪，支持协议: "+strings.Join(ok, "、"), false)
		}
		u.invalidate()
	})
}

func (u *natUI) applyEndpoints(proto string) {
	cs, ok := cachedScanFor(proto, scanFamilyV6())
	if !ok || len(cs.Results) == 0 {
		u.m.endpoints = nil
		u.m.scanFresh = false
		return
	}
	u.m.endpoints = cs.Results
	u.m.scanAt = cs.At
	u.m.scanFresh = time.Since(cs.At) < scanTTL
}
