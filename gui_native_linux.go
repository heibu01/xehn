//go:build linux && desktop

package main

// Native GTK3 desktop front-end for Linux. It is the same client as the
// Windows window: the pages drive the shared connect/disconnect/scan/settings
// code, so behaviour (protocol handling, routing, DNS, subscription pipeline,
// health guard) does not fork between the two desktops.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gotk3/gotk3/cairo"
	"github.com/gotk3/gotk3/glib"
	"github.com/gotk3/gotk3/gtk"
	"golang.org/x/sys/unix"

	"github.com/xhwarp/warp-client/internal/core"
)

const (
	lgAppW   = 1080
	lgAppH   = 740
	lgLogCap = 600
)

type lgLogLine struct {
	at  time.Time
	txt string
	bad bool
}

type linuxGUI struct {
	win *gtk.Window
	nb  *gtk.Notebook

	ctx    context.Context
	cancel context.CancelFunc

	set clientSettings

	mu   sync.Mutex
	logs []lgLogLine

	// Session state mirrored from state.json by statusLoop.
	connected  bool
	connecting bool
	working    bool
	status     clientState
	lastProbe  time.Time

	// 60s rings, sampled once per status tick.
	latSamples  []int64
	upSamples   []int64
	downSamples []int64
	sessionUp   int64
	sessionDown int64
	peakUp      int64
	peakDown    int64

	connectCancel context.CancelFunc
	scanBusy      bool
	lockFile      *os.File

	// Home widgets.
	lblStatus   *gtk.Label
	lblSub      *gtk.Label
	lblExitIP   *gtk.Label
	lblRegion   *gtk.Label
	lblNode     *gtk.Label
	lblLatency  *gtk.Label
	lblRate     *gtk.Label
	lblTotal    *gtk.Label
	lblProgress *gtk.Label
	btnConnect  *gtk.Button
	protoCombo  *gtk.ComboBoxText
	tunSwitch   *gtk.Switch
	latArea     *gtk.DrawingArea
	trafficArea *gtk.DrawingArea

	// Nodes page widgets.
	epStore    *gtk.ListStore
	epView     *gtk.TreeView
	epInfo     *gtk.Label
	epCountry  *gtk.Entry
	epColo     *gtk.Entry
	subStore   *gtk.ListStore
	subView    *gtk.TreeView
	subInfo    *gtk.Label
	modeSwitch *gtk.Switch
	modeLabel  *gtk.Label

	// Logs page.
	logBuf  *gtk.TextBuffer
	logView *gtk.TextView

	// Settings widgets.
	sProto     *gtk.ComboBoxText
	sCapture   *gtk.ComboBoxText
	sFamily    *gtk.ComboBoxText
	sRank      *gtk.ComboBoxText
	sRoute     *gtk.ComboBoxText
	sMixed     *gtk.Entry
	sAPI       *gtk.Entry
	sLan       *gtk.Switch
	sLanUser   *gtk.Entry
	sLanPass   *gtk.Entry
	sDomDir    *gtk.Entry
	sDomProxy  *gtk.Entry
	sDNS       *gtk.Entry
	sDNSOff    *gtk.Switch
	sDNSLeak   *gtk.Switch
	sPsiphon   *gtk.Switch
	sPsiphonR  *gtk.Entry
	sOpenVPN   *gtk.Switch
	sOpenVPNR  *gtk.Entry
	sAutoRep   *gtk.Switch
	sAutoConn  *gtk.Switch
	sAutoStart *gtk.Switch
	sOuter     *gtk.ComboBoxText
	sInner     *gtk.ComboBoxText
	sStatus    *gtk.Label

	// About widgets.
	aVersion *gtk.Label
	aCore    *gtk.Label
	aCode    *gtk.Label
	aUpdate  *gtk.Label
	aControl *gtk.Label
}

// ---------------------------------------------------------------------------
// Entry point
// ---------------------------------------------------------------------------

func runNativeGUI(ctx context.Context, _ options) error {
	redirectLogs()
	ensurePortableHome()
	logStartupDiagnostics()

	gtk.Init(nil)
	unlock, err := lgSingleInstance()
	if err != nil {
		lgWarnDialog(nil, err.Error())
		return err
	}
	if unlock != nil {
		defer unlock()
	}

	g := &linuxGUI{ctx: ctx, set: loadSettings()}
	g.ctx, g.cancel = context.WithCancel(ctx)
	g.latSamples = make([]int64, 0, 60)
	g.upSamples = make([]int64, 0, 60)
	g.downSamples = make([]int64, 0, 60)

	// Every install carries a control code; mint it before the About page can
	// show an empty field.
	if g.set.ensureControlCode() {
		_ = saveSettings(g.set)
	}

	if err := g.build(); err != nil {
		if g.win != nil {
			g.win.Destroy()
		}
		return err
	}
	g.win.ShowAll()
	g.log("XEHN %s 已启动（GTK 桌面版）", shortVersion())
	g.reloadEndpoints()
	g.refreshSubView()
	g.refreshSettingsWidgets()
	g.refreshAbout()
	g.refreshFromDisk()

	go g.statusLoop()
	if g.set.AutoConnect {
		g.log("设置：启动后自动连接")
		glib.IdleAdd(func() bool { g.doConnect(); return false })
	}

	gtk.Main()
	g.shutdown()
	return nil
}

// lgSingleInstance keeps a second launch from fighting the first one for the
// mixed port and the tray-less window. The lock dies with the process, so a
// crash never leaves a stale gate behind.
func lgSingleInstance() (func(), error) {
	dir, err := appDir()
	if err != nil {
		return nil, nil
	}
	p := filepath.Join(dir, ".xehn-gui.lock")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("已有一个 XEHN 窗口在运行（如未显示，请检查任务栏或结束 xehn 进程后重试）")
	}
	return func() {
		_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
		f.Close()
	}, nil
}

func (g *linuxGUI) shutdown() {
	if g.cancel != nil {
		g.cancel()
	}
	g.persistSettings()
	done := make(chan struct{})
	go func() {
		_ = runDisconnectCmd(context.Background(), options{mixedPort: g.set.MixedPort})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
	}
}

// ---------------------------------------------------------------------------
// Shell
// ---------------------------------------------------------------------------

func (g *linuxGUI) build() error {
	win, err := gtk.WindowNew(gtk.WINDOW_TOPLEVEL)
	if err != nil {
		return err
	}
	g.win = win
	win.SetTitle("XEHN VPN Client")
	win.SetDefaultSize(lgAppW, lgAppH)
	win.SetBorderWidth(0)
	if exe, err := os.Executable(); err == nil {
		for _, p := range []string{
			filepath.Join(filepath.Dir(exe), "share/icons/hicolor/256x256/apps/xehn.png"),
			filepath.Join(filepath.Dir(exe), "assets/logo.png"),
		} {
			if _, err := os.Stat(p); err == nil {
				win.SetIconFromFile(p)
				break
			}
		}
	}
	win.Connect("destroy", func() {
		if g.cancel != nil {
			g.cancel()
		}
		gtk.MainQuit()
	})

	nb, err := gtk.NotebookNew()
	if err != nil {
		return err
	}
	g.nb = nb
	win.Add(nb)

	if err := g.buildHomePage(); err != nil {
		return err
	}
	if err := g.buildNodesPage(); err != nil {
		return err
	}
	if err := g.buildLogsPage(); err != nil {
		return err
	}
	if err := g.buildSettingsPage(); err != nil {
		return err
	}
	if err := g.buildAboutPage(); err != nil {
		return err
	}
	return nil
}

func (g *linuxGUI) addPage(w gtk.IWidget, title string) {
	lbl, _ := gtk.LabelNew(title)
	g.nb.AppendPage(w, lbl)
}

func lgBoxV(spacing int) *gtk.Box {
	b, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, spacing)
	b.SetBorderWidth(12)
	return b
}

func lgBoxH(spacing int) *gtk.Box {
	b, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, spacing)
	return b
}

func lgLabel(text string) *gtk.Label {
	l, _ := gtk.LabelNew(text)
	l.SetHAlign(gtk.ALIGN_START)
	return l
}

// lgIdle runs f on the GTK thread. Workers must use this for every widget
// access; GTK is not thread-safe.
func (g *linuxGUI) idle(f func()) {
	glib.IdleAdd(func() bool {
		f()
		return false
	})
}

func (g *linuxGUI) log(format string, args ...any) {
	txt := scrubForLog(fmt.Sprintf(format, args...))
	g.mu.Lock()
	g.logs = append(g.logs, lgLogLine{at: time.Now(), txt: txt, bad: false})
	if len(g.logs) > lgLogCap {
		g.logs = g.logs[len(g.logs)-lgLogCap:]
	}
	g.mu.Unlock()
	g.appendLogView(txt)
}

func (g *linuxGUI) logErr(format string, args ...any) {
	txt := scrubForLog(fmt.Sprintf(format, args...))
	g.mu.Lock()
	g.logs = append(g.logs, lgLogLine{at: time.Now(), txt: txt, bad: true})
	if len(g.logs) > lgLogCap {
		g.logs = g.logs[len(g.logs)-lgLogCap:]
	}
	g.mu.Unlock()
	g.appendLogView(txt)
}

func (g *linuxGUI) appendLogView(txt string) {
	if g.logBuf == nil {
		return
	}
	stamp := time.Now().Format("15:04:05")
	g.idle(func() {
		end := g.logBuf.GetEndIter()
		g.logBuf.Insert(end, "["+stamp+"] "+txt+"\n")
		if g.logView != nil {
			g.logView.ScrollToIter(g.logBuf.GetEndIter(), 0, false, 0, 1)
		}
	})
}

func (g *linuxGUI) setProgress(s string) {
	if g.lblProgress == nil {
		return
	}
	g.idle(func() { g.lblProgress.SetText(s) })
}

// ---------------------------------------------------------------------------
// Home page
// ---------------------------------------------------------------------------

func (g *linuxGUI) buildHomePage() error {
	root := lgBoxV(10)
	root.SetBorderWidth(18)

	head := lgBoxH(12)
	g.lblStatus, _ = gtk.LabelNew("未连接")
	g.lblStatus.SetMarkup("<span size='xx-large' weight='bold'>未连接</span>")
	g.lblStatus.SetHAlign(gtk.ALIGN_START)
	g.lblStatus.SetXAlign(0)
	head.PackStart(g.lblStatus, false, false, 0)

	btn, err := gtk.ButtonNewWithLabel("连接")
	if err != nil {
		return err
	}
	g.btnConnect = btn
	btn.SetSizeRequest(160, 48)
	btn.Connect("clicked", func() {
		if g.connected || g.connecting {
			g.doDisconnect()
		} else {
			g.doConnect()
		}
	})
	head.PackEnd(btn, false, false, 0)
	root.PackStart(head, false, false, 0)

	g.lblSub = lgLabel("")
	root.PackStart(g.lblSub, false, false, 0)

	// Choices: protocol and capture mode, the two decisions a connect makes.
	opts := lgBoxH(12)
	opts.PackStart(lgLabel("协议"), false, false, 0)
	pc, err := gtk.ComboBoxTextNew()
	if err != nil {
		return err
	}
	g.protoCombo = pc
	for _, p := range protoRuns {
		pc.Append(p.name, protoLabel(p.name))
	}
	pc.SetActiveID(g.set.Proto)
	pc.Connect("changed", func() {
		id := pc.GetActiveID()
		if id == "" || id == g.set.Proto {
			return
		}
		// A pinned endpoint belongs to one protocol's pools.
		g.set.Proto = id
		g.set.Pin = ""
		g.persistSettings()
		g.reloadEndpoints()
	})
	opts.PackStart(pc, false, false, 0)

	g.tunSwitch, _ = gtk.SwitchNew()
	g.tunSwitch.SetActive(g.set.CaptureMode == captureTun)
	g.tunSwitch.Connect("state-set", func(_ *gtk.Switch, on bool) bool {
		if on {
			g.set.CaptureMode = captureTun
			g.log("捕获模式：TUN（需要 root/CAP_NET_ADMIN）")
		} else {
			g.set.CaptureMode = captureProxy
			g.log("捕获模式：系统代理端口")
		}
		return false
	})
	opts.PackStart(lgLabel("TUN 全局"), false, false, 0)
	opts.PackStart(g.tunSwitch, false, false, 0)
	root.PackStart(opts, false, false, 0)

	// Stat grid.
	grid, err := gtk.GridNew()
	if err != nil {
		return err
	}
	grid.SetColumnSpacing(18)
	grid.SetRowSpacing(8)
	g.lblExitIP = lgValueLabel("—")
	g.lblRegion = lgValueLabel("—")
	g.lblNode = lgValueLabel("—")
	g.lblLatency = lgValueLabel("—")
	g.lblRate = lgValueLabel("—")
	g.lblTotal = lgValueLabel("—")
	lgGridPut(grid, 0, 0, "出口 IP", g.lblExitIP)
	lgGridPut(grid, 1, 0, "地区 / 节点", g.lblRegion)
	lgGridPut(grid, 0, 1, "当前端点", g.lblNode)
	lgGridPut(grid, 1, 1, "延迟", g.lblLatency)
	lgGridPut(grid, 0, 2, "实时速率", g.lblRate)
	lgGridPut(grid, 1, 2, "本次会话流量", g.lblTotal)
	root.PackStart(grid, false, false, 0)

	g.lblProgress = lgLabel("就绪")
	g.lblProgress.SetLineWrap(true)
	root.PackStart(g.lblProgress, false, false, 0)

	// Latency chart.
	latFrame := lgLabel("最近 60 秒延迟")
	root.PackStart(latFrame, false, false, 0)
	la, err := gtk.DrawingAreaNew()
	if err != nil {
		return err
	}
	g.latArea = la
	la.SetSizeRequest(400, 70)
	la.Connect("draw", func(_ *gtk.DrawingArea, cr *cairo.Context) bool {
		lgDrawSeries(la, cr, g.snapshotLat(), 0.15, 0.55, 0.95, "ms")
		return false
	})
	root.PackStart(la, true, true, 0)

	trafFrame := lgLabel("实时吞吐（上 / 下）")
	root.PackStart(trafFrame, false, false, 0)
	ta, err := gtk.DrawingAreaNew()
	if err != nil {
		return err
	}
	g.trafficArea = ta
	ta.SetSizeRequest(400, 70)
	ta.Connect("draw", func(_ *gtk.DrawingArea, cr *cairo.Context) bool {
		up, down := g.snapshotRates()
		lgDrawSeries(ta, cr, up, 0.95, 0.55, 0.20, "B/s")
		lgDrawSeriesOverlay(ta, cr, down, 0.25, 0.80, 0.45)
		return false
	})
	root.PackStart(ta, true, true, 0)

	g.addPage(root, "首页")
	return nil
}

func lgValueLabel(s string) *gtk.Label {
	l, _ := gtk.LabelNew(s)
	l.SetMarkup("<span size='large' weight='bold'>" + s + "</span>")
	l.SetHAlign(gtk.ALIGN_START)
	l.SetSelectable(true)
	return l
}

func lgSetValue(l *gtk.Label, s string) {
	if l == nil {
		return
	}
	if s == "" {
		s = "—"
	}
	l.SetMarkup("<span size='large' weight='bold'>" + glib.MarkupEscapeText(s) + "</span>")
}

func lgGridPut(grid *gtk.Grid, col, row int, name string, val *gtk.Label) {
	n, _ := gtk.LabelNew(name)
	n.SetHAlign(gtk.ALIGN_START)
	grid.Attach(n, col*2, row, 1, 1)
	grid.Attach(val, col*2+1, row, 1, 1)
}

// ---------------------------------------------------------------------------
// Status loop
// ---------------------------------------------------------------------------

func (g *linuxGUI) statusLoop() {
	// A recorded connected:true plus the previous exit IP is what a killed
	// client leaves behind. If the core does not answer its API, there is no
	// session to display; clear the stale record before the first tick.
	if st, err := loadState(); err == nil && st.Connected {
		if _, _, terr := core.Traffic(st.APIPort); terr != nil {
			st.Connected = false
			st.ExitIP, st.Country, st.Colo, st.NodeCity = "", "", "", ""
			st.CorePID = 0
			_ = saveState(st)
		}
	}
	time.Sleep(400 * time.Millisecond)
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-g.ctx.Done():
			return
		case <-t.C:
		}
		st, err := loadState()
		if err != nil {
			st = clientState{}
		}
		lat := int64(-1)
		var up, down int64 = -1, -1
		var totalUp, totalDown int64
		if st.Connected {
			if probe, perr := fetchSessionProbe(st.MixedPort, st.Family); perr == nil {
				if probe.ExitIP != "" {
					st.ExitIP = probe.ExitIP
				}
				if probe.Country != "" {
					st.Country = probe.Country
				}
				if probe.Colo != "" {
					st.Colo = probe.Colo
				}
				if probe.NodeCity != "" {
					st.NodeCity = probe.NodeCity
				}
			}
			if d, e := core.ProxyDelay(st.APIPort, "WARP", "http://www.gstatic.com/generate_204"); e == nil {
				lat = d
			}
			if snap, e := core.Connections(st.APIPort); e == nil {
				totalUp, totalDown = snap.UploadTotal, snap.DownloadTotal
			}
			if u, d, e := core.Traffic(st.APIPort); e == nil {
				up, down = u, d
			}
		}
		g.idle(func() { g.applyStatus(st, lat, up, down, totalUp, totalDown) })
	}
}

func (g *linuxGUI) applyStatus(st clientState, lat, up, down, totalUp, totalDown int64) {
	g.status = st
	g.connected = st.Connected

	if g.connected {
		g.lblStatus.SetMarkup("<span size='xx-large' weight='bold' color='#1a7f37'>已连接</span>")
		g.btnConnect.SetLabel("断开")
		g.btnConnect.SetSensitive(!g.working)
	} else if g.connecting {
		g.lblStatus.SetMarkup("<span size='xx-large' weight='bold' color='#b26a00'>连接中…</span>")
		g.btnConnect.SetLabel("取消")
		g.btnConnect.SetSensitive(true)
	} else {
		g.lblStatus.SetMarkup("<span size='xx-large' weight='bold' color='#666666'>未连接</span>")
		g.btnConnect.SetLabel("连接")
		g.btnConnect.SetSensitive(!g.working)
	}

	sub := st.Proto
	if sub == "" {
		sub = g.set.Proto
	}
	sub = protoLabel(sub)
	if st.SubMode {
		sub = "订阅模式"
	}
	if st.PsiphonMode {
		sub += " · Psiphon 出口"
	}
	if st.OpenVPNMode {
		sub += " · OpenVPN 出口"
	}
	if st.TUN {
		sub += " · TUN"
	}
	if st.Connected && st.ProxyWarn != "" && !st.TUN {
		port := st.MixedPort
		if port == 0 {
			port = g.set.MixedPort
		}
		sub += fmt.Sprintf(" · 浏览器/应用代理请指向 127.0.0.1:%d", port)
	}
	g.lblSub.SetText(sub)

	lgSetValue(g.lblExitIP, st.ExitIP)
	region := st.Country
	if st.Colo != "" {
		region += " · " + st.Colo
	}
	if st.NodeCity != "" {
		region += " · " + st.NodeCity
	}
	lgSetValue(g.lblRegion, strings.TrimPrefix(region, " · "))
	lgSetValue(g.lblNode, st.Endpoint)
	if lat >= 0 {
		lgSetValue(g.lblLatency, fmt.Sprintf("%d ms", lat))
	} else if st.LatencyMS > 0 {
		lgSetValue(g.lblLatency, fmt.Sprintf("%d ms", st.LatencyMS))
	} else {
		lgSetValue(g.lblLatency, "—")
	}
	if up >= 0 && down >= 0 {
		lgSetValue(g.lblRate, "↑ "+lgRate(up)+"  ↓ "+lgRate(down))
	} else {
		lgSetValue(g.lblRate, "—")
	}
	if totalUp > 0 || totalDown > 0 {
		lgSetValue(g.lblTotal, "↑ "+lgSize(totalUp)+"  ↓ "+lgSize(totalDown))
	} else {
		lgSetValue(g.lblTotal, "—")
	}

	if g.connected {
		if lat > 0 && len(g.latSamples) < 60 {
			g.latSamples = append(g.latSamples, lat)
		} else if lat > 0 {
			g.latSamples = append(g.latSamples[1:], lat)
		}
		if up >= 0 && down >= 0 {
			g.upSamples = lgPush(g.upSamples, up, 60)
			g.downSamples = lgPush(g.downSamples, down, 60)
			if up > g.peakUp {
				g.peakUp = up
			}
			if down > g.peakDown {
				g.peakDown = down
			}
		}
	} else {
		g.latSamples = g.latSamples[:0]
		g.upSamples = g.upSamples[:0]
		g.downSamples = g.downSamples[:0]
	}
	g.latArea.QueueDraw()
	g.trafficArea.QueueDraw()
}

func lgPush(v []int64, x int64, max int) []int64 {
	if len(v) >= max {
		v = v[1:]
	}
	return append(v, x)
}

func (g *linuxGUI) snapshotLat() []int64 {
	out := make([]int64, len(g.latSamples))
	copy(out, g.latSamples)
	return out
}

func (g *linuxGUI) snapshotRates() ([]int64, []int64) {
	up := make([]int64, len(g.upSamples))
	down := make([]int64, len(g.downSamples))
	copy(up, g.upSamples)
	copy(down, g.downSamples)
	return up, down
}

// refreshFromDisk reads state.json once so the window opens on the session a
// previous run left behind instead of an empty "未连接" until the first tick.
func (g *linuxGUI) refreshFromDisk() {
	st, err := loadState()
	if err != nil {
		return
	}
	g.applyStatus(st, -1, -1, -1, 0, 0)
}

// ---------------------------------------------------------------------------
// Chart painting
// ---------------------------------------------------------------------------

func lgDrawSeries(area *gtk.DrawingArea, cr *cairo.Context, vals []int64, r, gg, b float64, unit string) {
	w := float64(area.GetAllocatedWidth())
	h := float64(area.GetAllocatedHeight())
	cr.SetSourceRGB(0.12, 0.14, 0.17)
	cr.Rectangle(0, 0, w, h)
	cr.Fill()

	// Baseline and grid.
	cr.SetSourceRGB(0.22, 0.25, 0.30)
	cr.SetLineWidth(1)
	for i := 1; i < 4; i++ {
		y := h * float64(i) / 4
		cr.MoveTo(0, y)
		cr.LineTo(w, y)
	}
	cr.Stroke()

	if len(vals) < 2 {
		return
	}
	var max int64 = 1
	for _, v := range vals {
		if v > max {
			max = v
		}
	}
	cr.SetSourceRGB(r, gg, b)
	cr.SetLineWidth(2)
	step := w / float64(len(vals)-1)
	for i, v := range vals {
		x := float64(i) * step
		y := h - (float64(v)/float64(max))*(h-8) - 4
		if i == 0 {
			cr.MoveTo(x, y)
		} else {
			cr.LineTo(x, y)
		}
	}
	cr.Stroke()

	// Peak value in the corner.
	cr.SetSourceRGB(0.75, 0.78, 0.82)
	cr.SelectFontFace("Sans", cairo.FONT_SLANT_NORMAL, cairo.FONT_WEIGHT_NORMAL)
	cr.SetFontSize(11)
	cr.MoveTo(6, 14)
	cr.ShowText(lgRate(max) + " " + unit)
}

func lgDrawSeriesOverlay(area *gtk.DrawingArea, cr *cairo.Context, vals []int64, r, gg, b float64) {
	w := float64(area.GetAllocatedWidth())
	h := float64(area.GetAllocatedHeight())
	if len(vals) < 2 {
		return
	}
	var max int64 = 1
	for _, v := range vals {
		if v > max {
			max = v
		}
	}
	cr.SetSourceRGB(r, gg, b)
	cr.SetLineWidth(2)
	step := w / float64(len(vals)-1)
	for i, v := range vals {
		x := float64(i) * step
		y := h - (float64(v)/float64(max))*(h-8) - 4
		if i == 0 {
			cr.MoveTo(x, y)
		} else {
			cr.LineTo(x, y)
		}
	}
	cr.Stroke()
}

// ---------------------------------------------------------------------------
// Connect / disconnect
// ---------------------------------------------------------------------------

func (g *linuxGUI) doConnect() {
	if g.working {
		return
	}
	if g.connecting {
		if g.connectCancel != nil {
			g.connectCancel()
			g.log("正在取消连接…")
		}
		return
	}
	g.persistSettings()
	opts := defaultConnectOptions(g.set.Proto, g.set.CaptureMode == captureTun, g.set.Rescan)
	g.set.apply(&opts)
	// Pin is a session choice, not a preference-file field: apply() leaves it
	// to the caller so a GUI pick applies to this connect only.
	opts.pick = g.set.Pin
	opts.outerProto = g.set.OuterProto
	opts.innerProto = g.set.InnerProto
	opts.psiphonMode = g.set.Psiphon
	opts.openvpnMode = g.set.OpenVPN
	if opts.psiphonMode && opts.openvpnMode {
		// Both replace the final exit; a session can only land in one place.
		opts.openvpnMode = false
		g.log("Psiphon 与 OpenVPN 出口互斥：本次使用 Psiphon")
	}
	opts.coreLog = &lgLogWriter{g: g}

	if g.set.CaptureMode == captureTun && !core.IsElevated() {
		g.logErr("TUN 模式需要 root/CAP_NET_ADMIN：请用 sudo 运行，或把捕获模式改为系统代理")
	}

	g.working = true
	g.connecting = true
	cctx, cancel := context.WithCancel(g.ctx)
	g.connectCancel = cancel
	connectStage = func(s string) {
		g.setProgress(s)
		g.log("%s", s)
	}
	g.idle(func() { g.applyStatus(g.status, -1, -1, -1, 0, 0) })

	go func() {
		err := runConnectCmd(cctx, opts)
		g.idle(func() {
			g.working = false
			g.connecting = false
			g.connectCancel = nil
			if err != nil {
				if cctx.Err() != nil {
					g.log("连接已取消")
				} else {
					g.logErr("连接失败: %s", err.Error())
				}
			} else {
				g.log("连接成功，数据面已通过验证")
			}
			g.refreshFromDisk()
		})
	}()
}

func (g *linuxGUI) doDisconnect() {
	if g.working && !g.connecting {
		return
	}
	if g.connectCancel != nil {
		g.connectCancel()
		g.connectCancel = nil
	}
	g.working = true
	g.idle(func() { g.applyStatus(g.status, -1, -1, -1, 0, 0) })
	go func() {
		err := runDisconnectCmd(g.ctx, options{mixedPort: g.set.MixedPort})
		g.idle(func() {
			g.working = false
			g.connecting = false
			if err != nil {
				g.logErr("断开时出错: %s", err.Error())
			} else {
				g.log("已断开，代理/核心已清理")
			}
			g.refreshFromDisk()
		})
	}()
}

// lgLogWriter feeds the core's stdout/stderr into the log page.
type lgLogWriter struct{ g *linuxGUI }

func (w *lgLogWriter) Write(p []byte) (int, error) {
	s := strings.TrimSpace(string(p))
	if s != "" {
		w.g.log("core: %s", s)
	}
	return len(p), nil
}

// ---------------------------------------------------------------------------
// Formatting / process helpers
// ---------------------------------------------------------------------------

func lgSize(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func lgRate(bps int64) string {
	return lgSize(bps) + "/s"
}

func lgOpenPath(path string) {
	_ = exec.Command("xdg-open", path).Start()
}

func lgInfoDialog(parent *gtk.Window, msg string) {
	d := gtk.MessageDialogNew(parent, gtk.DIALOG_MODAL, gtk.MESSAGE_INFO, gtk.BUTTONS_OK, "%s", msg)
	d.SetTitle("XEHN")
	d.Run()
	d.Destroy()
}

func lgWarnDialog(parent *gtk.Window, msg string) {
	d := gtk.MessageDialogNew(parent, gtk.DIALOG_MODAL, gtk.MESSAGE_WARNING, gtk.BUTTONS_OK, "%s", msg)
	d.SetTitle("XEHN")
	d.Run()
	d.Destroy()
}

func (g *linuxGUI) persistSettings() {
	if err := saveSettings(g.set); err != nil {
		g.logErr("设置保存失败: %s", err.Error())
	}
}
