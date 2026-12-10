//go:build linux && desktop

package main

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gotk3/gotk3/gdk"
	"github.com/gotk3/gotk3/glib"
	"github.com/gotk3/gotk3/gtk"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"

	"github.com/xhwarp/warp-client/internal/core"
)

// ---------------------------------------------------------------------------
// Logs page
// ---------------------------------------------------------------------------

func (g *linuxGUI) buildLogsPage() error {
	root := lgBoxV(8)
	root.SetBorderWidth(12)

	root.PackStart(lgSectionLabel("运行日志 / 连接事件"), false, false, 0)
	tv, err := gtk.TextViewNew()
	if err != nil {
		return err
	}
	g.logView = tv
	tv.SetEditable(false)
	tv.SetMonospace(true)
	tv.SetWrapMode(gtk.WRAP_WORD_CHAR)
	buf, err := tv.GetBuffer()
	if err != nil {
		return err
	}
	g.logBuf = buf

	sw, err := gtk.ScrolledWindowNew(nil, nil)
	if err != nil {
		return err
	}
	sw.SetPolicy(gtk.POLICY_AUTOMATIC, gtk.POLICY_AUTOMATIC)
	sw.Add(tv)
	root.PackStart(sw, true, true, 0)

	row := lgBoxH(8)
	lgButton(row, "复制全部", g.copyLog)
	lgButton(row, "清空", func() {
		g.mu.Lock()
		g.logs = nil
		g.mu.Unlock()
		g.logBuf.SetText("")
	})
	lgButton(row, "打开数据目录", func() {
		if d, err := appDir(); err == nil {
			lgOpenPath(d)
		}
	})
	lgButton(row, "载入 xehn.log", g.loadRunLog)
	lgButton(row, "诊断信息", g.appendDiagnostics)
	root.PackStart(row, false, false, 0)

	g.addPage(root, "日志")
	return nil
}

func (g *linuxGUI) copyLog() {
	if g.logBuf == nil {
		return
	}
	txt, err := g.logBuf.GetText(g.logBuf.GetStartIter(), g.logBuf.GetEndIter(), true)
	if err != nil {
		return
	}
	cb, err := gtk.ClipboardGet(gdk.SELECTION_CLIPBOARD)
	if err != nil {
		return
	}
	cb.SetText(txt)
	cb.Store()
	g.log("日志已复制到剪贴板")
}

// lgDecodeQRFile reads a png/jpeg/gif QR screenshot and returns its payload.
func lgDecodeQRFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("不支持的图片格式（png/jpeg/gif）: %w", err)
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", fmt.Errorf("二维码二值化失败: %w", err)
	}
	res, err := qrcode.NewQRCodeReader().Decode(bmp, nil)
	if err != nil {
		return "", fmt.Errorf("未识别到二维码: %w", err)
	}
	return res.GetText(), nil
}

// loadRunLog appends the tail of the on-disk log (which also carries mihomo's
// own output). It is a snapshot, not a live tail: the live lines are the ones
// this window appended itself.
func (g *linuxGUI) loadRunLog() {
	d, err := appDir()
	if err != nil {
		return
	}
	p := filepath.Join(d, "xehn.log")
	raw, err := os.ReadFile(p)
	if err != nil {
		g.logErr("读取 %s 失败: %s", p, err.Error())
		return
	}
	if len(raw) > 200<<10 {
		raw = raw[len(raw)-(200<<10):]
		if i := bytes.IndexByte(raw, '\n'); i >= 0 {
			raw = raw[i+1:]
		}
	}
	g.idle(func() {
		end := g.logBuf.GetEndIter()
		g.logBuf.Insert(end, "\n--- xehn.log ---\n"+string(raw)+"\n")
	})
}

func (g *linuxGUI) appendDiagnostics() {
	home, _ := appDir()
	cDir, _ := coreDir()
	lines := []string{
		"--- 诊断信息 ---",
		"version: " + resolveVersion(),
		"appDir: " + home,
	}
	if bin := core.CoreInDir(cDir); bin != "" {
		lines = append(lines, "core: "+bin)
		if v, err := core.BinaryVersion(bin); err == nil {
			lines = append(lines, "coreVersion: "+v)
		} else {
			lines = append(lines, "coreVersion: ERR "+err.Error())
		}
	}
	lines = append(lines, fmt.Sprintf("geodataReady: %v", core.GeoDataReady(cDir)))
	lines = append(lines, "--- 诊断结束 ---")
	g.log("%s", strings.Join(lines, "\n"))
}

// ---------------------------------------------------------------------------
// Settings page
// ---------------------------------------------------------------------------

func (g *linuxGUI) buildSettingsPage() error {
	sw, err := gtk.ScrolledWindowNew(nil, nil)
	if err != nil {
		return err
	}
	sw.SetPolicy(gtk.POLICY_NEVER, gtk.POLICY_ALWAYS)
	// The settings grid is taller than a 768-high screen; without this the
	// scrolled window propagates the child's minimum height and forces the
	// whole window past the screen instead of scrolling.
	sw.SetMinContentHeight(0)
	sw.SetPropagateNaturalHeight(false)

	root := lgBoxV(10)
	root.SetBorderWidth(18)
	sw.Add(root)

	// The grid is long; keep Save reachable at the top as well, otherwise it
	// sits below the fold on a 768-high screen.
	topRow := lgBoxH(10)
	saveTop, _ := gtk.ButtonNewWithLabel("保存设置")
	saveTop.Connect("clicked", g.saveSettingsPage)
	topRow.PackStart(saveTop, false, false, 0)
	lgButton(topRow, "检查 / 下载核心", g.downloadCore)
	lgButton(topRow, "打开数据目录", func() {
		if d, err := appDir(); err == nil {
			lgOpenPath(d)
		}
	})
	root.PackStart(topRow, false, false, 0)
	hint := lgLabel("提示：设置项较多，向下滚动查看全部。")
	hint.SetSensitive(false)
	root.PackStart(hint, false, false, 0)

	grid, err := gtk.GridNew()
	if err != nil {
		return err
	}
	grid.SetColumnSpacing(14)
	grid.SetRowSpacing(8)
	row := 0
	add := func(name string, w gtk.IWidget) {
		n := lgLabel(name)
		grid.Attach(n, 0, row, 1, 1)
		grid.Attach(w, 1, row, 1, 1)
		row++
	}
	combo := func(ids []string, labels []string, cur string) *gtk.ComboBoxText {
		c, _ := gtk.ComboBoxTextNew()
		for i, id := range ids {
			c.Append(id, labels[i])
		}
		c.SetActiveID(cur)
		return c
	}
	entry := func(def string) *gtk.Entry {
		e, _ := gtk.EntryNew()
		e.SetText(def)
		e.SetWidthChars(28)
		return e
	}
	switchNew := func(on bool) *gtk.Switch {
		s, _ := gtk.SwitchNew()
		s.SetActive(on)
		return s
	}

	protoIDs := []string{protoWG, protoAWG, protoWWarp, protoMASQUE, protoMASQUEH2, protoMASQUEMASQUE}
	protoNames := []string{"WireGuard", "AmneziaWG", "WARP-in-WARP", "MASQUE (H3)", "MASQUE (H2)", "MASQUE in MASQUE"}
	g.sProto = combo(protoIDs, protoNames, g.set.Proto)
	add("隧道协议", g.sProto)

	g.sOuter = combo([]string{protoWG, protoAWG}, []string{"WireGuard", "AmneziaWG"}, g.set.OuterProto)
	g.sInner = combo([]string{protoWG, protoAWG}, []string{"WireGuard", "AmneziaWG"}, g.set.InnerProto)
	add("WARP-in-WARP 外层", g.sOuter)
	add("WARP-in-WARP 内层", g.sInner)

	g.sCapture = combo([]string{captureProxy, captureTun}, []string{"系统代理端口", "TUN 全局（需要 root）"}, g.set.CaptureMode)
	add("流量捕获", g.sCapture)

	g.sFamily = combo([]string{famV4, famV6, famBoth}, []string{"IPv4", "IPv6", "双栈"}, g.set.IPFamily)
	add("隧道地址族", g.sFamily)

	g.sRank = combo([]string{"ping", "speed"}, []string{"按延迟", "按速度"}, normalizeRank(g.set.EndpointRank))
	add("端点排序", g.sRank)

	g.sRoute = combo(
		[]string{modeBypass, modeBlacklist, modeGlobal, modeDirect, modeCustom},
		[]string{"绕过大陆（预设）", "仅代理指定域名", "全局代理", "全部直连", "自定义规则"},
		g.set.ProxyMode)
	add("路由模式", g.sRoute)

	g.sMixed = entry(strconv.Itoa(nonZero(g.set.MixedPort, core.DefaultMixedPort)))
	add("本地代理端口", g.sMixed)
	g.sAPI = entry(strconv.Itoa(nonZero(g.set.APIPort, core.DefaultAPIPort)))
	add("核心 API 端口", g.sAPI)

	g.sLan = switchNew(g.set.AllowLan)
	add("允许局域网共享", g.sLan)
	g.sLanUser = entry(g.set.LanUser)
	add("局域网用户名（可选）", g.sLanUser)
	g.sLanPass = entry(g.set.LanPass)
	add("局域网密码（可选）", g.sLanPass)

	g.sDomDir = entry(g.set.DomainDirect)
	add("直连域名（逗号分隔）", g.sDomDir)
	g.sDomProxy = entry(g.set.DomainProxy)
	add("代理域名（逗号分隔）", g.sDomProxy)

	g.sDNS = entry(g.set.DNSCustom)
	add("自定义 DNS（逗号分隔）", g.sDNS)
	g.sDNSOff = switchNew(g.set.DNSOff)
	add("完全不使用 DNS", g.sDNSOff)
	g.sDNSLeak = switchNew(g.set.DNSLeak)
	add("DNS 防泄漏（走隧道）", g.sDNSLeak)

	g.sPsiphon = switchNew(g.set.Psiphon)
	add("Psiphon 出口", g.sPsiphon)
	g.sPsiphonR = entry(g.set.PsiphonRegion)
	add("Psiphon 地区（如 US，空=自动）", g.sPsiphonR)

	g.sOpenVPN = switchNew(g.set.OpenVPN)
	add("OpenVPN (VPN Gate) 出口", g.sOpenVPN)
	g.sOpenVPNR = entry(g.set.OpenVPNRegion)
	add("OpenVPN 地区（如 JP，空=自动）", g.sOpenVPNR)
	btnNode, _ := gtk.ButtonNewWithLabel("选择 OpenVPN 出口节点…")
	btnNode.Connect("clicked", g.openVPNNodeDialog)
	add("OpenVPN 节点", btnNode)

	g.sAutoRep = switchNew(g.set.AutoRepair)
	add("自动修复（健康守护）", g.sAutoRep)
	g.sAutoConn = switchNew(g.set.AutoConnect)
	add("启动后自动连接", g.sAutoConn)
	g.sAutoStart = switchNew(lgAutoStartEnabled())
	add("开机自动启动", g.sAutoStart)

	root.PackStart(grid, false, false, 0)

	row2 := lgBoxH(10)
	save, _ := gtk.ButtonNewWithLabel("保存设置")
	save.Connect("clicked", g.saveSettingsPage)
	row2.PackStart(save, false, false, 0)
	lgButton(row2, "检查 / 下载核心", g.downloadCore)
	lgButton(row2, "打开数据目录", func() {
		if d, err := appDir(); err == nil {
			lgOpenPath(d)
		}
	})
	root.PackStart(row2, false, false, 0)

	g.sStatus = lgLabel("")
	g.sStatus.SetLineWrap(true)
	root.PackStart(g.sStatus, false, false, 0)

	g.addPage(sw, "设置")
	return nil
}

func nonZero(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

func (g *linuxGUI) refreshSettingsWidgets() {
	if g.sProto == nil {
		return
	}
	g.sProto.SetActiveID(g.set.Proto)
	g.sCapture.SetActiveID(g.set.CaptureMode)
	g.sFamily.SetActiveID(g.set.IPFamily)
	g.sRank.SetActiveID(normalizeRank(g.set.EndpointRank))
	g.sRoute.SetActiveID(g.set.ProxyMode)
	g.sPsiphon.SetActive(g.set.Psiphon)
	g.sOpenVPN.SetActive(g.set.OpenVPN)
	g.sAutoRep.SetActive(g.set.AutoRepair)
	g.sAutoConn.SetActive(g.set.AutoConnect)
}

func (g *linuxGUI) saveSettingsPage() {
	prevProto := g.set.Proto
	if id := g.sProto.GetActiveID(); id != "" {
		g.set.Proto = id
	}
	if id := g.sOuter.GetActiveID(); id != "" {
		g.set.OuterProto = id
	}
	if id := g.sInner.GetActiveID(); id != "" {
		g.set.InnerProto = id
	}
	if id := g.sCapture.GetActiveID(); id != "" {
		g.set.CaptureMode = id
	}
	if id := g.sFamily.GetActiveID(); id != "" {
		g.set.IPFamily = id
	}
	if id := g.sRank.GetActiveID(); id != "" {
		g.set.EndpointRank = id
	}
	if id := g.sRoute.GetActiveID(); id != "" {
		g.set.ProxyMode = id
	}
	if v, err := strconv.Atoi(strings.TrimSpace(mustText(g.sMixed))); err == nil && v > 0 && v < 65536 {
		g.set.MixedPort = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(mustText(g.sAPI))); err == nil && v > 0 && v < 65536 {
		g.set.APIPort = v
	}
	g.set.AllowLan = g.sLan.GetActive()
	g.set.LanUser = strings.TrimSpace(mustText(g.sLanUser))
	g.set.LanPass = strings.TrimSpace(mustText(g.sLanPass))
	g.set.DomainDirect = strings.TrimSpace(mustText(g.sDomDir))
	g.set.DomainProxy = strings.TrimSpace(mustText(g.sDomProxy))
	g.set.DNSCustom = strings.TrimSpace(mustText(g.sDNS))
	g.set.DNSOff = g.sDNSOff.GetActive()
	g.set.DNSLeak = g.sDNSLeak.GetActive()
	g.set.Psiphon = g.sPsiphon.GetActive()
	g.set.OpenVPN = g.sOpenVPN.GetActive()
	if g.set.Psiphon && g.set.OpenVPN {
		g.set.OpenVPN = false
		g.sOpenVPN.SetActive(false)
		g.log("Psiphon 与 OpenVPN 出口互斥：已关闭 OpenVPN 出口")
	}
	g.set.PsiphonRegion = strings.ToUpper(strings.TrimSpace(mustText(g.sPsiphonR)))
	g.set.OpenVPNRegion = strings.ToUpper(strings.TrimSpace(mustText(g.sOpenVPNR)))
	g.set.AutoRepair = g.sAutoRep.GetActive()
	g.set.AutoConnect = g.sAutoConn.GetActive()
	if err := lgSetAutoStart(g.sAutoStart.GetActive()); err != nil {
		g.sStatus.SetText("开机自启设置失败: " + err.Error())
	}

	g.persistSettings()
	g.refreshModeLabel()
	if g.set.Proto != prevProto {
		g.reloadEndpoints()
	}
	g.protoCombo.SetActiveID(g.set.Proto)
	g.tunSwitch.SetActive(g.set.CaptureMode == captureTun)
	g.sStatus.SetText("已保存。若当前已连接，请断开后重新连接以应用网络设置。")
	g.log("设置已保存（协议 %s，捕获 %s）", protoLabel(g.set.Proto), g.set.CaptureMode)
}

func mustText(e *gtk.Entry) string {
	if e == nil {
		return ""
	}
	s, _ := e.GetText()
	return s
}

// ---------------------------------------------------------------------------
// Linux autostart (XDG desktop entry)
// ---------------------------------------------------------------------------

func lgAutoStartPath() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "autostart", "xehn.desktop"), nil
}

func lgAutoStartEnabled() bool {
	p, err := lgAutoStartPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

func lgSetAutoStart(on bool) error {
	p, err := lgAutoStartPath()
	if err != nil {
		return err
	}
	if !on {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	entry := "[Desktop Entry]\nType=Application\nName=XEHN VPN Client\nExec=\"" + exe + "\" gui\n" +
		"X-GNOME-Autostart-enabled=true\nTerminal=false\n"
	return os.WriteFile(p, []byte(entry), 0o644)
}

// ---------------------------------------------------------------------------
// Core / update / OpenVPN picker
// ---------------------------------------------------------------------------

func (g *linuxGUI) downloadCore() {
	cDir, err := coreDir()
	if err != nil {
		g.logErr("定位核心目录失败: %s", err.Error())
		return
	}
	g.log("检查 Clash 核心…")
	go func() {
		bin, err := core.EnsureBinary(cDir, "")
		if err != nil {
			g.idle(func() {
				g.logErr("核心不可用: %s", err.Error())
				g.refreshAbout()
			})
			return
		}
		v, _ := core.BinaryVersion(bin)
		g.idle(func() {
			g.log("核心就绪：%s", v)
			g.refreshAbout()
		})
	}()
}

func (g *linuxGUI) openVPNNodeDialog() {
	nodes, _ := loadVPNGateCache()
	dlg, err := gtk.DialogNew()
	if err != nil {
		return
	}
	dlg.SetTitle("OpenVPN 出口节点（VPN Gate）")
	dlg.SetTransientFor(g.win)
	dlg.SetDefaultSize(760, 480)
	_, _ = dlg.AddButton("关闭", gtk.RESPONSE_CLOSE)
	_, _ = dlg.AddButton("使用选中节点", gtk.RESPONSE_OK)
	area, _ := dlg.GetContentArea()

	store, _ := gtk.ListStoreNew(glib.TYPE_STRING, glib.TYPE_STRING, glib.TYPE_STRING, glib.TYPE_STRING, glib.TYPE_STRING)
	view, _ := gtk.TreeViewNewWithModel(store)
	lgAddColumn(view, "国家", 0, 130)
	lgAddColumn(view, "城市", 1, 130)
	lgAddColumn(view, "IP", 2, 160)
	lgAddColumn(view, "Ping", 3, 80)
	lgAddColumn(view, "端口", 4, 70)
	sw, _ := gtk.ScrolledWindowNew(nil, nil)
	sw.Add(view)
	area.PackStart(sw, true, true, 6)

	cur := nodes
	fill := func(list []vpnGateNode) {
		cur = list
		store.Clear()
		for _, n := range list {
			it := store.Append()
			_ = store.SetValue(it, 0, n.CountryLong)
			_ = store.SetValue(it, 1, n.HostName)
			_ = store.SetValue(it, 2, n.IP)
			_ = store.SetValue(it, 3, lgMs(int64(n.PingMS)))
			_ = store.SetValue(it, 4, strconv.Itoa(n.Port))
		}
	}
	fill(nodes)

	rrow := lgBoxH(8)
	lgButton(rrow, "刷新节点列表", func() {
		g.log("正在获取 VPN Gate 节点列表…")
		go func() {
			fresh, src, err := g.fetchVPNGateForDialog()
			g.idle(func() {
				if err != nil || len(fresh) == 0 {
					g.logErr("VPN Gate 节点获取失败: %v", err)
					return
				}
				fill(fresh)
				g.log("VPN Gate 节点：%d 个（来源：%s）", len(fresh), src)
			})
		}()
	})
	lgButton(rrow, "清除固定节点（自动）", func() {
		g.set.OpenVPNNode = ""
		g.persistSettings()
		g.log("OpenVPN 出口：自动选择")
	})
	area.PackStart(rrow, false, false, 0)
	area.PackStart(lgLabel("列表来自 VPN Gate 公共 API；固定节点会优先尝试，失败后仍会自动轮换。"), false, false, 0)

	dlg.ShowAll()
	resp := dlg.Run()
	if resp == gtk.RESPONSE_OK {
		sel, _ := view.GetSelection()
		if _, iter, ok := sel.GetSelected(); ok {
			ip := lgStoreValue(store, iter, 2)
			port := lgStoreValue(store, iter, 4)
			cc := ""
			for _, n := range cur {
				if n.IP == ip && strconv.Itoa(n.Port) == port {
					cc = strings.ToLower(n.CountryShort)
					break
				}
			}
			if cc != "" {
				g.set.OpenVPNNode = cc + "-" + ip + "-" + port
				g.set.OpenVPN = true
				g.sOpenVPN.SetActive(true)
				g.persistSettings()
				g.log("OpenVPN 固定出口：%s", g.set.OpenVPNNode)
			}
		}
	}
	dlg.Destroy()
}

// fetchVPNGateForDialog refreshes the VPN Gate pool for the OpenVPN picker.
// A direct fetch alone is not enough: vpngate.net is blocked on the networks
// this client targets, which is why the picker used to come back empty even
// while a tunnel was up. Try the routes in the order the Windows picker uses:
// direct, the live tunnel's mixed port, the subscription front, then a
// throwaway WARP tunnel built from the cached scan.
func (g *linuxGUI) fetchVPNGateForDialog() ([]vpnGateNode, string, error) {
	var firstErr error
	if raw, err := fetchVPNGateDirect(g.ctx); err == nil {
		if nodes := parseVPNGateCSV(raw); len(nodes) > 0 {
			saveVPNGateCache(nodes)
			return nodes, "直连", nil
		}
		firstErr = fmt.Errorf("VPN Gate 返回的列表为空")
	} else {
		firstErr = err
	}

	// A running session already has a verified route; refresh through its
	// mixed port before building anything new.
	if st, err := loadState(); err == nil && st.Connected && st.MixedPort > 0 {
		if raw, perr := fetchVPNGateViaProxy(g.ctx, st.MixedPort); perr == nil {
			if nodes := parseVPNGateCSV(raw); len(nodes) > 0 {
				saveVPNGateCache(nodes)
				return nodes, "本机代理", nil
			}
		}
	}

	// Subscription mode has no WARP underlay by design; use its own first hop.
	if g.set.ConnMode == "subscription" {
		for _, front := range subscriptionFronts(g.set) {
			if nodes, err := fetchVPNGateViaSubscription(g.ctx, g.set.CustomProxies, front); err == nil && len(nodes) > 0 {
				saveVPNGateCache(nodes)
				return nodes, "订阅节点", nil
			}
		}
	}

	underlay := g.set.Proto
	if protoChained(underlay) {
		underlay = protoAWG
	}
	switch underlay {
	case protoWG, protoAWG, protoMASQUE, protoMASQUEH2:
	default:
		underlay = protoAWG
	}
	var results []cachedEndpoint
	if cs, ok := cachedScanFor(underlay, scanFamilyV6()); ok {
		results = cs.Results
	}
	if len(results) > 0 {
		opts := defaultConnectOptions(underlay, false, false)
		if err := ensureAccount(g.ctx, opts); err == nil {
			prefer := g.set.Pin
			if st, err := loadState(); err == nil && st.Endpoint != "" && prefer == "" && st.Proto == underlay {
				prefer = st.Endpoint
			}
			if nodes, err := fetchVPNGateNodesViaWARP(g.ctx, results, mustParseProto(underlay), prefer); err == nil && len(nodes) > 0 {
				saveVPNGateCache(nodes)
				return nodes, "WARP 隧道", nil
			}
		}
	}

	if firstErr == nil {
		firstErr = fmt.Errorf("没有可用路由获取节点列表（请先连接或刷新 WARP 端点）")
	}
	return nil, "", firstErr
}

// ---------------------------------------------------------------------------
// About page
// ---------------------------------------------------------------------------

func (g *linuxGUI) buildAboutPage() error {
	root := lgBoxV(10)
	root.SetBorderWidth(18)

	title, _ := gtk.LabelNew("XEHN VPN Client")
	title.SetMarkup("<span size='xx-large' weight='bold'>XEHN VPN Client</span>")
	title.SetHAlign(gtk.ALIGN_START)
	root.PackStart(title, false, false, 0)

	g.aVersion = lgLabel("")
	g.aCore = lgLabel("")
	g.aCode = lgLabel("")
	g.aUpdate = lgLabel("")
	g.aControl = lgLabel("")
	for _, l := range []*gtk.Label{g.aVersion, g.aCore, g.aCode, g.aUpdate, g.aControl} {
		l.SetSelectable(true)
		l.SetLineWrap(true)
		root.PackStart(l, false, false, 0)
	}

	row := lgBoxH(8)
	lgButton(row, "检查核心", func() {
		cDir, _ := coreDir()
		bin := core.CoreInDir(cDir)
		if v, err := core.BinaryVersion(bin); err == nil {
			g.log("核心版本：%s", v)
		} else {
			g.logErr("核心不可用: %s", err.Error())
		}
		g.refreshAbout()
	})
	lgButton(row, "下载核心", g.downloadCore)
	lgButton(row, "检查更新", g.checkUpdate)
	lgButton(row, "检查远程控制", g.checkControl)
	lgButton(row, "打开发布页", func() {
		lgOpenPath("https://github.com/" + repoOwner + "/" + repoName + "/releases")
	})
	root.PackStart(row, false, false, 0)

	notice := `本程序按 GNU GPL-3.0 发布，包含或调用以下第三方组件：
· Mihomo（Clash Meta 核心）— GPL-3.0
· WireGuard-go / AmneziaWG-go — MIT / GPL-2.0
· quic-go / usque / connect-ip-go — MIT
· gotk3（GTK3 绑定）— ISC
完整许可见 THIRD_PARTY_NOTICES.md 与仓库 LICENSE。使用本程序即表示你理解：它只应被用于合法用途，服务条款由 Cloudflare WARP 与节点提供方决定。`
	n, _ := gtk.LabelNew(notice)
	n.SetLineWrap(true)
	n.SetHAlign(gtk.ALIGN_START)
	n.SetXAlign(0)
	root.PackStart(n, false, false, 0)

	g.addPage(root, "关于")
	return nil
}

func (g *linuxGUI) refreshAbout() {
	if g.aVersion == nil {
		return
	}
	g.aVersion.SetText("版本：" + shortVersion() + "（Linux GTK 桌面版）")
	cDir, _ := coreDir()
	bin := core.CoreInDir(cDir)
	go func() {
		v, err := core.BinaryVersion(bin)
		g.idle(func() {
			if err == nil {
				g.aCore.SetText("Clash 核心：" + v)
			} else {
				g.aCore.SetText("Clash 核心：未安装（设置页可下载）")
			}
		})
	}()
	g.aCode.SetText("本机控制码：" + g.set.ControlCode)
	if cur, _ := g.aUpdate.GetText(); cur == "" {
		g.aUpdate.SetText("更新：点击「检查更新」")
	}
	st := loadControlState()
	if st.Reached {
		g.aControl.SetText(fmt.Sprintf("远程控制：最近检查 %s，状态 %s", st.CheckedAt.Format("01-02 15:04"), lgControlVerdict(st.Stopped)))
	} else {
		g.aControl.SetText("远程控制：尚未成功检查（离线不影响使用）")
	}
}

func lgControlVerdict(stopped bool) string {
	if stopped {
		return "已停用"
	}
	return "正常"
}

func (g *linuxGUI) checkUpdate() {
	g.aUpdate.SetText("更新：正在检查…")
	go func() {
		v := latestVersion(g.ctx)
		g.idle(func() {
			cur := resolveVersion()
			if v == "" {
				g.aUpdate.SetText("更新：检查失败（网络不可达或无发布）")
				return
			}
			if newerVersion(v, cur) {
				g.aUpdate.SetText(fmt.Sprintf("更新：发现新版本 %s（当前 %s）。Linux 请从发布页下载 tar.gz。", v, cur))
			} else {
				g.aUpdate.SetText("更新：已是最新（" + cur + "）")
			}
		})
	}()
}

func (g *linuxGUI) checkControl() {
	g.aControl.SetText("远程控制：正在检查…")
	go func() {
		st := evaluateControl(g.ctx, g.set.ControlCode, loadControlState())
		_ = saveControlState(st)
		g.idle(func() {
			g.refreshAbout()
			if st.Stopped {
				g.logErr("远程控制：本机已被停用（%s）", st.Message)
			} else {
				g.log("远程控制：检查完成，状态正常")
			}
		})
	}()
}
