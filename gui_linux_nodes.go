//go:build linux && desktop

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gotk3/gotk3/gdk"
	"github.com/gotk3/gotk3/glib"
	"github.com/gotk3/gotk3/gtk"
)

// ---------------------------------------------------------------------------
// Nodes page — WARP endpoints plus the subscription (mode B) node list.
// ---------------------------------------------------------------------------

func (g *linuxGUI) buildNodesPage() error {
	root := lgBoxV(8)
	root.SetBorderWidth(14)

	root.PackStart(lgSectionLabel("WARP 端点（扫描缓存）"), false, false, 0)
	g.epInfo = lgLabel("")
	root.PackStart(g.epInfo, false, false, 0)

	frow := lgBoxH(8)
	frow.PackStart(lgLabel("过滤：国家"), false, false, 0)
	g.epCountry, _ = gtk.EntryNew()
	g.epCountry.SetWidthChars(8)
	g.epCountry.SetPlaceholderText("如 JP")
	g.epCountry.Connect("changed", func() { g.reloadEndpoints() })
	frow.PackStart(g.epCountry, false, false, 0)
	frow.PackStart(lgLabel("Colo"), false, false, 0)
	g.epColo, _ = gtk.EntryNew()
	g.epColo.SetWidthChars(8)
	g.epColo.SetPlaceholderText("如 NRT")
	g.epColo.Connect("changed", func() { g.reloadEndpoints() })
	frow.PackStart(g.epColo, false, false, 0)
	root.PackStart(frow, false, false, 0)

	store, err := gtk.ListStoreNew(
		glib.TYPE_STRING, glib.TYPE_STRING, glib.TYPE_STRING,
		glib.TYPE_STRING, glib.TYPE_STRING, glib.TYPE_STRING,
	)
	if err != nil {
		return err
	}
	g.epStore = store
	view, err := gtk.TreeViewNewWithModel(store)
	if err != nil {
		return err
	}
	g.epView = view
	lgAddColumn(view, "端点", 0, 260)
	lgAddColumn(view, "国家", 1, 70)
	lgAddColumn(view, "Colo", 2, 70)
	lgAddColumn(view, "Ping", 3, 90)
	lgAddColumn(view, "丢包", 4, 70)
	lgAddColumn(view, "收藏", 5, 60)
	sw, err := gtk.ScrolledWindowNew(nil, nil)
	if err != nil {
		return err
	}
	sw.SetPolicy(gtk.POLICY_AUTOMATIC, gtk.POLICY_AUTOMATIC)
	sw.SetSizeRequest(0, 150)
	sw.Add(view)
	root.PackStart(sw, false, true, 0)

	row := lgBoxH(8)
	lgButton(row, "重新扫描", g.rescanEndpoints)
	lgButton(row, "设为默认", g.pinSelectedEndpoint)
	lgButton(row, "自动选择", func() {
		g.set.Pin = ""
		g.persistSettings()
		g.epInfo.SetText("默认端点：自动选择（延迟最低）")
		g.log("默认端点：自动选择")
	})
	lgButton(row, "收藏", g.starSelectedEndpoint)
	g.epView.Connect("row-activated", func(_ *gtk.TreeView, _ *gtk.TreePath, _ *gtk.TreeViewColumn) {
		g.pinSelectedEndpoint()
	})
	root.PackStart(row, false, false, 0)

	root.PackStart(lgSeparator(), false, false, 0)

	mode := lgBoxH(8)
	g.modeLabel = lgLabel("")
	g.modeSwitch, _ = gtk.SwitchNew()
	g.modeSwitch.SetActive(g.set.ConnMode == "subscription")
	g.modeSwitch.Connect("state-set", func(_ *gtk.Switch, on bool) bool {
		g.toggleConnMode(on)
		return false
	})
	mode.PackStart(g.modeLabel, false, false, 0)
	mode.PackStart(g.modeSwitch, false, false, 0)
	root.PackStart(mode, false, false, 0)

	root.PackStart(lgSectionLabel("订阅节点"), false, false, 0)
	g.subInfo = lgLabel("")
	root.PackStart(g.subInfo, false, false, 0)

	subStore, err := gtk.ListStoreNew(glib.TYPE_STRING, glib.TYPE_STRING, glib.TYPE_STRING, glib.TYPE_STRING)
	if err != nil {
		return err
	}
	g.subStore = subStore
	subView, err := gtk.TreeViewNewWithModel(subStore)
	if err != nil {
		return err
	}
	g.subView = subView
	lgAddColumn(subView, "节点", 0, 300)
	lgAddColumn(subView, "类型", 1, 90)
	lgAddColumn(subView, "延迟", 2, 90)
	lgAddColumn(subView, "订阅", 3, 160)
	sw2, err := gtk.ScrolledWindowNew(nil, nil)
	if err != nil {
		return err
	}
	sw2.SetPolicy(gtk.POLICY_AUTOMATIC, gtk.POLICY_AUTOMATIC)
	sw2.SetSizeRequest(0, 130)
	sw2.Add(subView)
	root.PackStart(sw2, true, true, 0)

	srow := lgBoxH(8)
	lgButton(srow, "导入订阅 URL", g.importSubURL)
	lgButton(srow, "文件导入", g.importSubFile)
	lgButton(srow, "剪贴板导入", g.importSubClipboard)
	lgButton(srow, "二维码图片", g.importSubQR)
	root.PackStart(srow, false, false, 0)

	srow2 := lgBoxH(8)
	lgButton(srow2, "刷新订阅", g.refreshSubscriptions)
	lgButton(srow2, "延迟测试", g.testSubDelays)
	lgButton(srow2, "设为当前", g.useSelectedProxy)
	lgButton(srow2, "自动选最快", func() {
		g.set.SubAutoSelect = true
		g.set.ConnMode = "subscription"
		g.persistSettings()
		g.log("订阅模式：自动选择延迟最低的节点")
		g.refreshSubView()
	})
	lgButton(srow2, "删除节点", g.deleteSelectedProxy)
	root.PackStart(srow2, false, false, 0)

	g.addPage(root, "节点")
	g.refreshModeLabel()
	return nil
}

func lgSectionLabel(s string) *gtk.Label {
	l, _ := gtk.LabelNew(s)
	l.SetMarkup("<span weight='bold' size='large'>" + glibEscape(s) + "</span>")
	l.SetHAlign(gtk.ALIGN_START)
	return l
}

func glibEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func lgButton(parent *gtk.Box, text string, fn func()) *gtk.Button {
	b, _ := gtk.ButtonNewWithLabel(text)
	b.Connect("clicked", fn)
	parent.PackStart(b, false, false, 0)
	return b
}

func lgSeparator() *gtk.Separator {
	s, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	return s
}

func lgAddColumn(view *gtk.TreeView, title string, col int, width int) {
	c, _ := gtk.TreeViewColumnNew()
	c.SetTitle(title)
	c.SetMinWidth(width)
	r, _ := gtk.CellRendererTextNew()
	c.PackStart(r, true)
	c.AddAttribute(r, "text", col)
	view.AppendColumn(c)
}

func lgStoreValue(store *gtk.ListStore, iter *gtk.TreeIter, col int) string {
	v, err := store.GetValue(iter, col)
	if err != nil {
		return ""
	}
	s, err := v.GetString()
	if err != nil {
		return ""
	}
	return s
}

func (g *linuxGUI) reloadEndpoints() {
	if g.epStore == nil {
		return
	}
	proto := g.set.Proto
	cs, ok := cachedScanFor(proto, scanFamilyV6())
	g.epStore.Clear()
	if !ok || len(cs.Results) == 0 {
		g.epInfo.SetText(fmt.Sprintf("暂无缓存端点（协议 %s）。点击「重新扫描」获取。", protoLabel(proto)))
		return
	}
	for _, e := range cs.Results {
		if !e.Working {
			continue
		}
		cc, _ := g.epCountry.GetText()
		colo, _ := g.epColo.GetText()
		if cc = strings.TrimSpace(cc); cc != "" && !strings.EqualFold(e.Country, cc) && !strings.EqualFold(e.NodeISO, cc) {
			continue
		}
		if colo = strings.TrimSpace(colo); colo != "" && !strings.EqualFold(e.Colo, colo) {
			continue
		}
		star := ""
		if g.set.starred(e.Endpoint) {
			star = "★"
		}
		iter := g.epStore.Append()
		_ = g.epStore.SetValue(iter, 0, e.Endpoint)
		_ = g.epStore.SetValue(iter, 1, e.Country)
		_ = g.epStore.SetValue(iter, 2, e.Colo)
		_ = g.epStore.SetValue(iter, 3, lgMs(e.EpPingMS))
		_ = g.epStore.SetValue(iter, 4, lgLoss(e.Loss))
		_ = g.epStore.SetValue(iter, 5, star)
	}
	note := ""
	if g.set.Pin != "" {
		note = " · 默认：" + g.set.Pin
	}
	g.epInfo.SetText(fmt.Sprintf("%d 个可用端点，扫描于 %s%s", len(cs.Results), cs.At.Format("01-02 15:04"), note))
}

func lgMs(ms int64) string {
	if ms <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d ms", ms)
}

func lgLoss(v float32) string {
	if v <= 0 {
		return "0%"
	}
	return fmt.Sprintf("%.0f%%", v)
}

func (g *linuxGUI) selectedEndpoint() string {
	if g.epView == nil || g.epStore == nil {
		return ""
	}
	sel, err := g.epView.GetSelection()
	if err != nil {
		return ""
	}
	_, iter, ok := sel.GetSelected()
	if !ok {
		return ""
	}
	return lgStoreValue(g.epStore, iter, 0)
}

func (g *linuxGUI) pinSelectedEndpoint() {
	ep := g.selectedEndpoint()
	if ep == "" {
		g.epInfo.SetText("请先在列表中选择一个端点")
		return
	}
	g.set.Pin = ep
	g.persistSettings()
	g.log("默认端点已设为 %s", ep)
	g.reloadEndpoints()
}

func (g *linuxGUI) starSelectedEndpoint() {
	ep := g.selectedEndpoint()
	if ep == "" {
		return
	}
	g.set.Starred = toggleStar(g.set.Starred, ep)
	g.persistSettings()
	g.reloadEndpoints()
}

func (g *linuxGUI) toggleConnMode(on bool) {
	if on {
		if len(g.set.CustomProxies) == 0 {
			g.modeSwitch.SetActive(false)
			g.logErr("还没有导入任何订阅节点：请先导入订阅")
			g.refreshModeLabel()
			return
		}
		g.set.ConnMode = "subscription"
		g.log("连接模式：订阅模式（不使用 WARP）")
	} else {
		g.set.ConnMode = "warp"
		g.log("连接模式：WARP")
	}
	g.persistSettings()
	g.refreshModeLabel()
	g.refreshSubView()
}

func (g *linuxGUI) refreshModeLabel() {
	if g.modeLabel == nil {
		return
	}
	if g.set.ConnMode == "subscription" {
		g.modeLabel.SetText("连接模式：订阅模式（已开启）")
		g.modeSwitch.SetActive(true)
	} else {
		g.modeLabel.SetText("连接模式：WARP（关闭订阅模式）")
		g.modeSwitch.SetActive(false)
	}
}

// ---------------------------------------------------------------------------
// Endpoint rescan
// ---------------------------------------------------------------------------

func (g *linuxGUI) rescanEndpoints() {
	if g.scanBusy {
		g.log("已有扫描在进行中，忽略重复点击")
		return
	}
	g.scanBusy = true
	proto := g.set.Proto
	go func() {
		defer func() { g.scanBusy = false }()
		opts := defaultConnectOptions(proto, false, true)
		g.set.apply(&opts)
		opts.outerProto = g.set.OuterProto
		opts.innerProto = g.set.InnerProto
		if proto == protoWWarp {
			if err := ensureAccount(g.ctx, opts); err != nil {
				g.idle(func() { g.logErr("账号加载失败: %s", err.Error()) })
				return
			}
			g.idle(func() { g.log("WARP-in-WARP：选择外层端点…") })
			endpoint, err := pickOuterEndpoint(g.ctx, opts)
			if err != nil {
				g.idle(func() { g.logErr("外层端点获取失败: %s", err.Error()) })
				return
			}
			opts.through = endpoint
			opts.proto = opts.outerProto
		}
		g.idle(func() { g.log("重新扫描 %s 端点（可能需要 1-2 分钟）…", protoLabel(proto)) })
		_, _, err := runCachedScan(g.ctx, opts)
		g.idle(func() {
			if err != nil {
				g.logErr("扫描失败: %s", err.Error())
			} else {
				g.log("扫描完成")
			}
			g.reloadEndpoints()
		})
	}()
}

// ---------------------------------------------------------------------------
// Subscription view
// ---------------------------------------------------------------------------

func (g *linuxGUI) refreshSubView() {
	if g.subStore == nil {
		return
	}
	g.subStore.Clear()
	names := make(map[string]string, len(g.set.SubSources))
	for _, s := range g.set.SubSources {
		names[s.ID] = s.Name
	}
	for _, p := range g.set.CustomProxies {
		iter := g.subStore.Append()
		_ = g.subStore.SetValue(iter, 0, p.Name)
		_ = g.subStore.SetValue(iter, 1, p.Type)
		switch {
		case p.DelayErr:
			_ = g.subStore.SetValue(iter, 2, "超时")
		case p.DelayMS > 0:
			_ = g.subStore.SetValue(iter, 2, fmt.Sprintf("%d ms", p.DelayMS))
		default:
			_ = g.subStore.SetValue(iter, 2, "—")
		}
		_ = g.subStore.SetValue(iter, 3, names[p.SubID])
	}
	cur := g.set.ActiveProxy
	if cur == "" {
		cur = "未选择"
	}
	info := fmt.Sprintf("%d 个订阅节点 · 当前：%s", len(g.set.CustomProxies), cur)
	if g.set.SubAutoSelect {
		info += " · 自动选择最快"
	}
	g.subInfo.SetText(info)
}

func (g *linuxGUI) selectedProxyName() string {
	if g.subView == nil || g.subStore == nil {
		return ""
	}
	sel, err := g.subView.GetSelection()
	if err != nil {
		return ""
	}
	_, iter, ok := sel.GetSelected()
	if !ok {
		return ""
	}
	return lgStoreValue(g.subStore, iter, 0)
}

func (g *linuxGUI) useSelectedProxy() {
	name := g.selectedProxyName()
	if name == "" {
		g.logErr("请先选择一个订阅节点")
		return
	}
	g.set.ActiveProxy = name
	g.set.SubAutoSelect = false
	g.set.ConnMode = "subscription"
	g.persistSettings()
	g.log("当前订阅节点：%s（重连后生效）", name)
	g.refreshSubView()
	g.refreshModeLabel()
}

func (g *linuxGUI) deleteSelectedProxy() {
	name := g.selectedProxyName()
	if name == "" {
		return
	}
	out := g.set.CustomProxies[:0]
	for _, p := range g.set.CustomProxies {
		if p.Name != name {
			out = append(out, p)
		}
	}
	g.set.CustomProxies = out
	if g.set.ActiveProxy == name {
		g.set.ActiveProxy = ""
	}
	g.persistSettings()
	g.log("已删除节点 %s", name)
	g.refreshSubView()
}

// ---------------------------------------------------------------------------
// Import
// ---------------------------------------------------------------------------

func (g *linuxGUI) importSubURL() {
	url, ok := g.promptText("导入订阅", "订阅地址（http/https，可含 ss:// vmess:// trojan:// 列表）", "")
	if !ok || strings.TrimSpace(url) == "" {
		return
	}
	url = strings.TrimSpace(url)
	src := SubSource{ID: newSubID(), Name: subNameFromURL(url), URL: url, Kind: "url"}
	g.fetchAndApply(url, src)
}

func (g *linuxGUI) importSubFile() {
	path, ok := g.pickFile()
	if !ok {
		return
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if isQRImage(path) {
		content, err := lgDecodeQRFile(path)
		if err != nil {
			g.logErr("二维码解码失败: %s", err.Error())
			return
		}
		g.importContent(content, "qr", name)
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		g.logErr("读取文件失败: %s", err.Error())
		return
	}
	g.importContent(string(raw), "file", name)
}

func (g *linuxGUI) importSubClipboard() {
	cb, err := gtk.ClipboardGet(gdk.SELECTION_CLIPBOARD)
	if err != nil {
		g.logErr("读取剪贴板失败: %s", err.Error())
		return
	}
	text, err := cb.WaitForText()
	if err != nil || strings.TrimSpace(text) == "" {
		g.logErr("剪贴板中没有文本订阅内容")
		return
	}
	g.importContent(text, "clipboard", "剪贴板订阅")
}

func (g *linuxGUI) importSubQR() {
	path, ok := g.pickFile()
	if !ok {
		return
	}
	content, err := lgDecodeQRFile(path)
	if err != nil {
		g.logErr("二维码解码失败: %s", err.Error())
		return
	}
	g.importContent(content, "qr", "二维码订阅")
}

// importContent registers a non-URL source (file / clipboard / QR / a single
// share link) after asking for a display name.
func (g *linuxGUI) importContent(content, kind, defaultName string) {
	content = strings.TrimSpace(content)
	if content == "" {
		g.logErr("导入失败：内容为空")
		return
	}
	name, ok := g.promptText("导入订阅", "订阅名称（分组可选，用 / 分隔）", defaultName)
	if !ok {
		return
	}
	src := SubSource{ID: newSubID(), Name: strings.TrimSpace(name), Kind: kind}
	if src.Name == "" {
		src.Name = defaultName
	}
	if isSubscriptionURL(content) {
		src.URL = content
		src.Kind = "url"
		if src.Name == defaultName {
			src.Name = subNameFromURL(content)
		}
	}
	if src.Kind == "url" {
		g.fetchAndApply(content, src)
		return
	}
	parsed, err := ParseSubscription([]byte(content))
	if err != nil {
		g.logErr("解析失败: %s", err.Error())
		return
	}
	g.applyImport(src, parsed.Proxies)
}

func (g *linuxGUI) fetchAndApply(raw string, src SubSource) {
	g.log("正在获取订阅：%s …", src.Name)
	go func() {
		rawBytes, err := FetchSubscription(g.ctx, raw, subscriptionTotalTimeout)
		if err != nil {
			g.idle(func() { g.logErr("订阅获取失败: %s", err.Error()) })
			return
		}
		parsed, err := ParseSubscription(rawBytes)
		if err != nil {
			g.idle(func() { g.logErr("订阅解析失败: %s", err.Error()) })
			return
		}
		g.idle(func() { g.applyImport(src, parsed.Proxies) })
	}()
}

// applyImport appends parsed nodes under their source id, keeps two
// subscriptions that ship the same node name apart, and makes the first
// imported node current when nothing was picked yet.
func (g *linuxGUI) applyImport(src SubSource, proxies []ProxySpec) {
	if len(proxies) == 0 {
		g.logErr("导入失败：未解析到有效节点")
		return
	}
	// Re-importing the same source replaces its old nodes.
	kept := g.set.CustomProxies[:0]
	for _, p := range g.set.CustomProxies {
		if p.SubID != src.ID {
			kept = append(kept, p)
		}
	}
	g.set.CustomProxies = kept

	owner := make(map[string]string, len(g.set.CustomProxies))
	for _, p := range g.set.CustomProxies {
		owner[p.Name] = p.SubID
	}
	added, renamed := 0, 0
	for _, p := range proxies {
		if len(g.set.CustomProxies) >= 512 || p.Name == "" {
			break
		}
		if _, exists := owner[p.Name]; exists {
			suffix := " · " + src.Name
			cand := p.Name + suffix
			for i := 2; owner[cand] != ""; i++ {
				cand = p.Name + suffix + " (" + itoa(int64(i)) + ")"
			}
			p.Name = cand
			renamed++
		}
		owner[p.Name] = src.ID
		p.SubID = src.ID
		g.set.CustomProxies = append(g.set.CustomProxies, p)
		added++
	}
	// Register the source once; a refresh updates the existing entry instead.
	found := false
	for i := range g.set.SubSources {
		if g.set.SubSources[i].ID == src.ID {
			g.set.SubSources[i] = src
			found = true
			break
		}
	}
	if !found {
		g.set.SubSources = append(g.set.SubSources, src)
	}
	if g.set.ActiveProxy == "" && len(g.set.CustomProxies) > 0 {
		g.set.ActiveProxy = g.set.CustomProxies[0].Name
	}
	g.persistSettings()
	msg := fmt.Sprintf("导入成功：%d 个节点（%s）", added, src.Name)
	if renamed > 0 {
		msg += fmt.Sprintf("，%d 个同名节点已自动改名", renamed)
	}
	g.log("%s", msg)
	g.refreshSubView()
	g.refreshModeLabel()
}

// refreshSubscriptions re-fetches every URL source and replaces its nodes.
func (g *linuxGUI) refreshSubscriptions() {
	srcs := append([]SubSource(nil), g.set.SubSources...)
	if len(srcs) == 0 {
		g.logErr("还没有订阅可刷新")
		return
	}
	g.log("开始刷新 %d 个订阅…", len(srcs))
	go func() {
		for _, src := range srcs {
			if src.URL == "" {
				continue
			}
			raw, err := FetchSubscription(g.ctx, src.URL, subscriptionTotalTimeout)
			if err != nil {
				g.idle(func() { g.logErr("订阅 %s 刷新失败: %s", src.Name, err.Error()) })
				continue
			}
			parsed, err := ParseSubscription(raw)
			if err != nil {
				g.idle(func() { g.logErr("订阅 %s 解析失败: %s", src.Name, err.Error()) })
				continue
			}
			g.idle(func() { g.applyImport(src, parsed.Proxies) })
		}
		g.idle(func() { g.log("订阅刷新完成") })
	}()
}

// testSubDelays measures the imported nodes through the running core. It needs
// a live subscription session (the core has to know the proxy names).
func (g *linuxGUI) testSubDelays() {
	st, err := loadState()
	if err != nil || !st.Connected {
		g.logErr("延迟测试需要先连接订阅模式：当前没有运行中的核心")
		return
	}
	proxies := append([]ProxySpec(nil), g.set.CustomProxies...)
	if len(proxies) == 0 {
		return
	}
	g.log("开始测试 %d 个节点的延迟…", len(proxies))
	go func() {
		results, failed := measureProxyDelays(g.ctx, st.APIPort, proxies, func(s string) {
			g.idle(func() { g.log("%s", s) })
		})
		g.idle(func() {
			for i := range g.set.CustomProxies {
				name := g.set.CustomProxies[i].Name
				if d, ok := results[name]; ok {
					g.set.CustomProxies[i].DelayMS = d
					g.set.CustomProxies[i].DelayErr = false
				} else if failed[name] {
					g.set.CustomProxies[i].DelayMS = 0
					g.set.CustomProxies[i].DelayErr = true
				}
			}
			g.persistSettings()
			g.refreshSubView()
			g.log("延迟测试完成：%d/%d 有响应", len(results), len(proxies))
		})
	}()
}

// ---------------------------------------------------------------------------
// Small dialogs
// ---------------------------------------------------------------------------

func (g *linuxGUI) promptText(title, label, def string) (string, bool) {
	dlg, err := gtk.DialogNew()
	if err != nil {
		return "", false
	}
	dlg.SetTitle(title)
	dlg.SetTransientFor(g.win)
	dlg.SetModal(true)
	dlg.SetDefaultSize(520, 140)
	_, _ = dlg.AddButton("取消", gtk.RESPONSE_CANCEL)
	_, _ = dlg.AddButton("确定", gtk.RESPONSE_OK)

	area, err := dlg.GetContentArea()
	if err != nil {
		dlg.Destroy()
		return "", false
	}
	lbl := lgLabel(label)
	lbl.SetLineWrap(true)
	area.PackStart(lbl, false, false, 6)
	e, err := gtk.EntryNew()
	if err != nil {
		dlg.Destroy()
		return "", false
	}
	e.SetText(def)
	area.PackStart(e, false, false, 6)
	dlg.ShowAll()
	resp := dlg.Run()
	txt, _ := e.GetText()
	dlg.Destroy()
	return txt, resp == gtk.RESPONSE_OK
}

func (g *linuxGUI) pickFile() (string, bool) {
	fc, err := gtk.FileChooserDialogNewWith2Buttons(
		"选择订阅 / 节点 / 二维码文件", g.win, gtk.FILE_CHOOSER_ACTION_OPEN,
		"取消", gtk.RESPONSE_CANCEL, "打开", gtk.RESPONSE_OK)
	if err != nil {
		return "", false
	}
	fc.SetModal(true)
	fc.ShowAll()
	if fc.Run() != gtk.RESPONSE_OK {
		fc.Destroy()
		return "", false
	}
	path := fc.GetFilename()
	fc.Destroy()
	return path, path != ""
}

// isQRImage and isSubscriptionURL are shared with the Windows node page via
// build tags? They are Windows-only there, so Linux keeps its own copies.
func isQRImage(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".bmp", ".gif":
		return true
	}
	return false
}

func isSubscriptionURL(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}
