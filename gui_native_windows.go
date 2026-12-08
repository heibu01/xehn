//go:build windows

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"os"
	"sync/atomic"
	"time"

	"github.com/lxn/walk"

	"github.com/xhwarp/warp-client/internal/core"
)

// guiNativeAvailable reports that this platform builds a native window.
const guiNativeAvailable = true

// ---------------------------------------------------------------------------
// Model — mutated only on the GUI thread; workers compute off-thread and hand
// results back through mw.Synchronize.
// ---------------------------------------------------------------------------

type natModel struct {
	proto      string
	outerProto string // WARP-in-WARP outer carrier (wg|awg)
	innerProto string // WARP-in-WARP inner tunnel (wg|awg)
	psiphon    bool   // Psiphon exit switch: base protocol + Psiphon (never for chained protocols)
	openvpn    bool   // OpenVPN (VPN Gate) exit switch; mutually exclusive with Psiphon
	// vpnCountries is the VPN Gate pool grouped by country, for the OpenVPN
	// region dropdown. It is derived from the cached node list, so the popup
	// never offers a country with no node behind it. vpnNodes keeps the full
	// pool so an expanded country can list its relays with measured latency.
	vpnNodes     []vpnGateNode
	vpnCountries []vpnGateCountry
	vpnExpanded  string // country whose node list is open in the popup
	vpnPoolBusy  bool
	vpnPoolNote  string
	vpnScroll    int  // vpnregion popup scroll (rows)
	regionScroll int  // Psiphon region popup scroll (rows)
	vpnProbeBusy bool // latency probe for the cached pool is in flight
	vpnMeasured  bool // the current pool already carries measured latency
	// Progress for the manual test, drawn under the picker header.
	vpnProbeDone  int
	vpnProbeTotal int
	// vpnProbeOK / vpnProbeFail split the finished run so the result line says
	// how many relays actually answered instead of only "12/12 completed",
	// which read as success when every row had failed.
	vpnProbeOK   int
	vpnProbeFail int
	// probeResults keeps this session's measured state per node ID. The pool
	// slice is rebuilt on every refresh (which resets every row to 未检测), so
	// results stored only on the nodes vanished from the list while the header
	// still said "测试完成". Keyed by id, they survive a rebuild.
	probeResults    map[string]probeResult
	vpnProbeCurrent string
	vpnProbeNote    string // scope: 全部 / 指定国家 / 指定节点

	endpoints []cachedEndpoint
	pin       string
	scanFresh bool
	scanAt    time.Time
	// subTestAt is when the last subscription latency test finished; the mode
	// page footer shows it as 上次测试 in subscription mode.
	subTestAt time.Time

	connecting bool
	// cancelling is true between the cancel click and the pipeline returning:
	// the button says "正在取消…" instead of pretending to still connect.
	cancelling bool
	// connectAt is when the current attempt started: the button shows the
	// elapsed seconds, which is what tells a user "it is still working" even
	// between animation frames.
	connectAt time.Time
	working   bool // true while a connect/disconnect goroutine is in flight
	connected bool
	status    clientState
	latency   int64 // live delay ms: through the tunnel, or direct when idle
	samples   []int64
	upRates   []int64 // live throughput samples, bytes/sec (upload)
	downRates []int64 // live throughput samples, bytes/sec (download)
	// Session byte totals and per-direction peaks for the home traffic card.
	// Totals come from the core's /connections counters (cumulative for the
	// run); peaks are the largest rate sample seen this session. Both clear
	// with the rate rings on disconnect.
	sessionUp   int64
	sessionDown int64
	peakUp      int64
	peakDown    int64
	// shareBytes is the live per-category byte split from /connections, indexed
	// by the shareCat* constants; shareTotal is their sum. A zero total hides
	// the share panel rather than drawing a fabricated split.
	shareBytes [5]int64
	shareTotal int64
	// homeNodeScroll is the home node dropdown's list offset, in rows.
	homeNodeScroll int

	// The machine's own coordinates, shown on the home tiles while no tunnel
	// is up: the LAN address, and the public IP's country/city.
	localLan  string
	localIP   string
	localCC   string
	localCity string

	logs []natLog // newest last; capped by addLog

	coreInstalled bool
	coreSize      int64
	coreBusy      bool
	coreVersion   string          // parsed from `mihomo -v` by the capability probe
	capab         map[string]bool // protocol → core can parse its config

	proxyBlocker   string // security suite detected while ProxyWarn is set (banner hint)
	blockerChecked bool   // DetectProxyBlocker ran once (touched only by statusLoop)

	// proxyLost means the session is up but the host proxy no longer points at
	// our port (another client rewrote WinINET). Every browser then goes out
	// directly, so the home page must stop saying 已连接.
	proxyLost bool

	hover  string
	spin   int
	scroll int // node list scroll (rows)
	// Settings scroll: design-pixel offset into the single settings column and
	// the furthest it may go, both recomputed by the page each paint.
	setScroll    int
	setScrollMax int
	// dropOpen names the currently open dropdown popup ("", "region" or
	// "proto"). One at a time; a click anywhere else closes it.
	dropOpen string

	// Shell state: which page, which tab inside it, and the node list's own
	// view (search text, filter, sort, how many rows fit).
	page            string
	nodeSearch      string
	nodeFilter      string
	nodeSort        string
	nodeVisibleRows int
	// Subscription grid: rows that fit, and the largest scroll offset. The
	// wheel uses these instead of the WARP endpoint count in mode B.
	subVisibleRows int
	subMaxScroll   int
	// subTesting marks nodes whose latency test is in flight, so the list can
	// animate 未检测 → 测试中(spinner) → 延迟. Nil when no test is running.
	subTesting map[string]bool
	// subMgrScroll is the subscription-manager popup's list offset, in rows.
	subMgrScroll   int
	logTab         string
	logScroll      int // run-log lines scrolled up from the newest; 0 follows live
	logVisibleRows int // rows the last run-log paint could show

	// set is the persisted preference file, kept in the model so every page
	// renders straight from it.
	set       clientSettings
	setDirty  bool // a setting changed while connected: reconnect applies it
	updLatest string
	// updAvail is the version a completed check found to be newer; when it is
	// set the update card's primary button installs it instead of checking.
	updAvail   string
	updChecked bool
	updTime    time.Time
	updBusy    bool
	updNote    string

	// Remote control: this install's code lives in the settings file, and
	// control is the last verdict read from the published stop list. The
	// verdict is cached on disk, so a restart cannot quietly put a stopped
	// client back into service while the network is unreachable.
	control     controlState
	controlBusy bool

	// geoBusy is true while the geo databases the bypass preset needs are
	// downloading, so a second click cannot start a second transfer.
	geoBusy bool

	// scrollDrag is the settings scrollbar's grab state. The wheel alone was
	// the only way to scroll that page, which is what users complained about.
	scrollDrag   bool
	scrollGrabDY float64 // pointer offset inside the thumb, design units

	// connectCancel stops the connect pipeline started by connectAsync. The
	// button stays clickable while connecting, and that click has to do
	// something rather than being swallowed.
	connectCancel context.CancelFunc
}

// natLog is one line of the log panel.
type natLog struct {
	at    time.Time
	text  string
	lv    int  // 0 = info, 1 = warning, 2 = error
	core  bool // came from the mihomo core, not the client itself
	stage bool // connection pipeline progress: the "sessions" view's material
}

func newNatModel() *natModel {
	return &natModel{
		proto:      protoWG,
		outerProto: protoWG,
		innerProto: protoWG,
		samples:    make([]int64, 0, 240),
		page:       pageHome,
		nodeFilter: "all",
		nodeSort:   "latency",
		logTab:     "run",
		set:        defaultSettings(),
	}
}

// ---------------------------------------------------------------------------
// UI + spot hit-testing
// ---------------------------------------------------------------------------

type spot struct {
	id      string
	r       walk.Rectangle
	enabled bool
}

type natUI struct {
	mw *walk.MainWindow
	cw *walk.CustomWidget

	m *natModel

	// lastHealAt paces the periodic stale-proxy sweep: the startup heal can be
	// skipped while an orphan core still holds the port, and the orphan dies
	// seconds later, so one check at launch is not enough.
	lastHealAt time.Time

	f  fonts
	sp []spot
	k  float64

	// The layout is adaptive: k is the display's DPI factor (times a shrink
	// factor on short non-home pages), ox/oy stay zero, and dw/dh are the
	// logical client width/height the breakpoints lay out against. dh excludes
	// the caption band. winW is the DPI-only logical width (no page shrink), so
	// the sidebar breakpoint does not drift when a short page is scaled down.
	ox, oy int
	dw, dh float64
	winW   float64
	// fonts is the ramp's construction table, and fontK the scale it was built
	// for: paint rebuilds the whole ramp when the window scale drifts.
	fonts []fontSpec
	fontK float64

	glowSpr map[string]*glowSprite

	ctx    context.Context
	cancel context.CancelFunc

	// repairing keeps only one repair inside this process. Ownership keeps
	// other processes out, but nothing stops this loop from meeting the fail
	// count again while the goroutine it already spawned is still verifying a
	// candidate - and two repairs at once means two sets of core kills,
	// state writes and proxy changes interleaved on one session.
	repairing atomic.Bool

	// controlChecking serialises the remote-control check: the periodic loop
	// and the About page's button can fire at the same moment, and two checks
	// racing on one cached verdict would let the slower (stale) answer win.
	controlChecking atomic.Bool

	// rescanBusy keeps a burst of clicks on the refresh button (or a click
	// landing while the frame is redrawn) from starting several 1-2 minute
	// scans at once. Each one re-registers, rewrites the endpoint cache and
	// logs "重新扫描 WARP 端点" — four identical lines in one second were
	// four concurrent scans, not one.
	rescanBusy atomic.Bool

	// subDelayBusy keeps only one subscription latency test in flight; each
	// one starts its own temporary mihomo core.
	subDelayBusy atomic.Bool
	// subRefreshBusy keeps only one subscription re-fetch in flight: the
	// refresh button re-downloads every remembered URL.
	subRefreshBusy atomic.Bool
	// probeCarrier is the WARP base the OpenVPN probe dials through, prepared
	// once per run and cleared when it ends. Written before the probe workers
	// start, read by them, never touched by the painter.
	probeCarrier *probeCarrier

	// ni is the tray icon. Closing the window hides it there instead of
	// quitting, so the tunnel keeps running; the close is only allowed once
	// u.quitting is set from the tray menu.
	ni            *walk.NotifyIcon
	quitting      bool
	quitScheduled bool
	trayHinted    bool
	trayAttempts  int
	trayFailed    bool

	// scrollDrag is the settings scrollbar's grab state: the wheel used to be
	// the only way to scroll that page, which is what users complained about.
	scrollDrag   bool
	scrollGrabDY float64 // pointer offset inside the thumb, design units

	// logDrag is the run-log scrollbar's grab state, same contract as the
	// settings one: the thumb must be draggable, not wheel-only.
	logDrag   bool
	logGrabDY float64

	// pageAnimAt stamps a page switch so paintShell can slide/fade the new page
	// in; spinLoop keeps repainting until the transition window closes.
	pageAnimAt time.Time
	// ax/ay are the transient page-transition offset, in device pixels, added
	// into sx/sy (and removed in ux/uy). Zero except mid-transition.
	ax, ay int

	// connectCancel stops the connect pipeline started by connectAsync. The
	// button stays clickable while connecting, and that click has to do
	// something rather than being swallowed.
	connectCancel context.CancelFunc

	// stateEpoch invalidates a status-loop tick that loaded state before a
	// connect/disconnect/repair finished. Without it, an idle tick that was
	// already probing the local network when a connect completed applied the
	// stale connected:false snapshot last, and the freshly connected home page
	// flipped back to the LAN IP and local flag until the next tick.
	stateEpoch atomic.Int64
}

// s scales a length (width, height, radius) from the design grid to pixels.
func (u *natUI) s(v float64) int { return int(v*u.k + 0.5) }

// sx / sy scale a coordinate and add the centring offset; only these two may be
// used for an x or a y. Lengths go through s. sy also skips the caption band, so
// every page can keep using 0 as its own top edge while the window draws its
// buttons above it.
func (u *natUI) sx(v float64) int { return u.ox + u.ax + u.s(v) }
func (u *natUI) sy(v float64) int { return u.oy + u.ay + u.s(v+capH) }

// ux / uy are the inverse, for the few places that reason about a point the
// canvas already drew (the sparkline column fill).
func (u *natUI) ux(px int) float64 { return (float64(px) - float64(u.ox+u.ax)) / u.k }
func (u *natUI) uy(px int) float64 { return (float64(px) - float64(u.oy+u.ay)) / u.k }

func (u *natUI) r(x, y, w, h float64) walk.Rectangle {
	return walk.Rectangle{X: u.sx(x), Y: u.sy(y), Width: u.s(w), Height: u.s(h)}
}

func (u *natUI) p(x, y float64) walk.Point { return walk.Point{X: u.sx(x), Y: u.sy(y)} }

// pxRect is a rectangle given entirely in device pixels: full-bleed surfaces
// (the window, the sidebar strip) are not part of the design grid.
func pxRect(x, y, w, h int) walk.Rectangle {
	return walk.Rectangle{X: x, Y: y, Width: w, Height: h}
}

func (u *natUI) addSpot(id string, r walk.Rectangle, enabled bool) {
	u.sp = append(u.sp, spot{id: id, r: r, enabled: enabled})
}

// ---------------------------------------------------------------------------
// Entry point
// ---------------------------------------------------------------------------

func runNativeGUI(ctx context.Context, _ options) error {
	redirectLogs()
	logStartupDiagnostics()
	enableDPIAwareness()

	// Closing the window only hides it, so a second double-click would start a
	// second client that fights this one for the mixed port and adds a second
	// tray icon. One instance per desktop; a repeat launch just raises the
	// existing window.
	if !claimSingleInstance() {
		return nil
	}

	mw, err := walk.NewMainWindow()
	if err != nil {
		return fmt.Errorf("create window: %w", err)
	}
	if tb := mw.ToolBar(); tb != nil {
		tb.SetVisible(false)
	}
	// walk creates a status bar that nobody asked for. It is part of the client
	// area, and once the caption is stripped it turns into a grey strip under the
	// page that also pushes the window past the work area. The client is the
	// 1080x734 design grid and nothing else.
	if sb := mw.StatusBar(); sb != nil {
		sb.SetVisible(false)
	}
	mw.SetTitle("XEHN VPN Client")
	// Design units are 96-DPI logical pixels, so the initial client is scaled by
	// the display DPI: on a 200% screen the same window would otherwise open at
	// half its intended apparent size with tiny text. fitDesignWindow caps and
	// centres it once the window knows its monitor.
	dpi := windowDPI(uintptr(mw.Handle()))
	if err := mw.SetClientSizePixels(walk.Size{
		Width:  int(math.Round(defaultW * dpi / 96)),
		Height: int(math.Round(defaultH * dpi / 96)),
	}); err != nil {
		mw.Dispose()
		return fmt.Errorf("set client size: %w", err)
	}
	// The pages are adaptive, so the floor is the smallest layout they support
	// rather than a scaled copy of one fixed grid. WM_GETMINMAXINFO enforces the
	// same floor in physical pixels during a drag.
	mw.SetMinMaxSizePixels(walk.Size{
		Width:  int(math.Round(minW * dpi / 96)),
		Height: int(math.Round(minH * dpi / 96)),
	}, walk.Size{})

	u := &natUI{
		mw:  mw,
		m:   newNatModel(),
		sp:  make([]spot, 0, 128),
		ctx: ctx,
	}

	// Preferences first, so the window opens with the theme and language the
	// user chose last time. Autostart is read back from the registry rather
	// than trusted from the file: the registry is what actually launches the
	// program, and a value removed by hand must not keep showing as "on".
	// A leftover .new means an earlier update never finished; a leftover .old
	// means it did and this is the new binary. Either way, clear them.
	if exe, eerr := os.Executable(); eerr == nil {
		cleanupUpdateLeftovers(exe)
	}

	u.m.set = loadSettings()
	// A previous session that was killed from Task Manager (or crashed) never
	// got to put WinINET back, and the browser then stays pointed at a port
	// nobody listens on — the reported "no internet after quitting". Heal it
	// before anything else can rely on the proxy state.
	u.healStaleProxy()
	u.m.set.AutoStart = autoStartEnabled()
	u.syncSessionFromSettings()

	// Every install carries a control code from its first run: it is what the
	// published stop list matches against, so it has to exist before the first
	// check. Minting it here (not in the settings page) means a client that
	// never opens Settings still reports an identity.
	if u.m.set.ensureControlCode() {
		if err := saveSettings(u.m.set); err != nil {
			u.addLog(tr("设置保存失败: ")+err.Error(), true)
		}
	}
	// The cached verdict is applied before any network call: a client stopped
	// last run stays stopped even when this run starts offline.
	u.m.control = loadControlState()
	u.m.control.Code = u.m.set.ControlCode
	u.applyTheme()
	u.applyLang()

	// Hierarchy comes from size and colour; bold is reserved for values and
	// titles. Nav and body text stay regular so small windows never look chunky.
	u.fonts = []fontSpec{
		{&u.f.f8, uiFont, 9, 0},                // caption / hint
		{&u.f.f9, uiFont, 10, 0},               // label, list text
		{&u.f.f10, uiFont, 11, 0},              // body
		{&u.f.f10b, uiFont, 11, walk.FontBold}, // body, emphasised
		{&u.f.f11b, uiFont, 11, walk.FontBold}, // card title
		{&u.f.f12b, uiFont, 12, walk.FontBold}, // stat value, tab
		{&u.f.f12, uiFont, 10, 0},              // small
		{&u.f.f13, uiFont, 11, 0},              // sidebar status
		{&u.f.f13b, uiFont, 12, walk.FontBold}, // brand, button word
		{&u.f.f15, uiFont, 15, 0},              // nav labels, regular weight
		{&u.f.f15b, uiFont, 15, walk.FontBold}, // page title
		{&u.f.f16b, uiFont, 13, walk.FontBold}, // sidebar item
		{&u.f.f17b, uiFont, 15, walk.FontBold}, // big value (IP, rate, ms)
		{&u.f.f18b, uiFont, 17, walk.FontBold}, // display
		{&u.f.f22b, uiFont, 18, walk.FontBold}, // display, large
		{&u.f.f25b, uiFont, 20, walk.FontBold}, // hero
		{&u.f.f30b, uiFont, 24, walk.FontBold}, // hero, large
		{&u.f.fmono, "Consolas", 10, 0},
		{&u.f.fmonoL, "Consolas", 16, 0},
	}
	if err := u.rebuildFonts(1); err != nil {
		mw.Dispose()
		return err
	}

	cw, err := walk.NewCustomWidgetPixels(mw, 0, u.paint)
	if err != nil {
		mw.Dispose()
		return err
	}
	cw.SetPaintMode(walk.PaintBuffered)
	cw.SetBoundsPixels(mw.ClientBoundsPixels())
	u.cw = cw

	// The custom widget is the form's only child and must fill it. Without a
	// layout, FormBase.startLayout() (run when the window becomes visible)
	// dereferences a nil layout; a zero-margin VBox stretches the greedy
	// custom widget across the whole client area.
	layout := walk.NewVBoxLayout()
	_ = layout.SetMargins(walk.Margins{})
	_ = layout.SetSpacing(0)
	if err := mw.SetLayout(layout); err != nil {
		mw.Dispose()
		return fmt.Errorf("set layout: %w", err)
	}

	u.ctx, u.cancel = context.WithCancel(ctx)

	mw.SizeChanged().Attach(func() {
		b := mw.ClientBoundsPixels()
		cw.SetBoundsPixels(walk.Rectangle{X: 0, Y: 0, Width: b.Width, Height: b.Height})
		cw.Invalidate()
	})

	cw.MouseDown().Attach(func(x, y int, _ walk.MouseButton) { u.onDown(x, y) })
	cw.MouseMove().Attach(func(x, y int, b walk.MouseButton) { u.onMove(x, y, b) })
	cw.MouseWheel().Attach(func(x, y int, b walk.MouseButton) { u.onWheel(x, y, b) })

	go u.statusLoop()
	go u.shareLoop()
	go u.spinLoop()
	go u.guardLogLoop()
	go u.probeCore()         // stats the core, asks it which protocols it can parse
	u.reloadEndpoints(false) // fast cache read on the (main) GUI goroutine
	// Pool refresh and latency tests are MANUAL ONLY now. Startup only reads an
	// already cached list: no network fetch, no TCP probe, no classification.
	u.loadVPNGateCacheOnly()

	// Closing the window parks it in the tray instead of quitting: the session
	// keeps running, which is what a VPN client has to do. Only the tray menu's
	// "exit" sets u.quitting and lets the close through.
	mw.Closing().Attach(func(canceled *bool, _ walk.CloseReason) {
		if u.quitting {
			return
		}
		if u.ni == nil || u.trayFailed {
			// Without a tray icon there is no way back to a hidden window, so
			// closing has to mean closing.
			u.quitting = true
			return
		}
		*canceled = true
		mw.Hide()
		if !u.trayHinted {
			u.trayHinted = true
			u.trayHint()
		}
	})

	mw.Show()
	u.initTray()
	// The window owns its top edge: no OS caption, no title text, only the three
	// buttons the page paints. Done after Show, because creating/showing the form
	// applies walk's own window styles.
	u.stripCaptionBar()
	u.fitDesignWindow()
	u.constrainWindowToWorkArea()
	u.setWindowIcon()
	u.invalidate()

	// The licence reminder comes first: it is a condition of using this build,
	// and it must not be buried under an auto-connect pipeline or a scan.
	u.showStartupNotice()
	if u.m.control.Stopped {
		u.controlStoppedDialog()
	}
	// Check once now (the cached verdict may be hours old), then keep checking
	// for as long as the window lives.
	u.startControlCheck(false)
	go u.controlLoop()

	// Auto-connect starts here, after the window exists: the connect pipeline
	// posts its progress through Synchronize, which is a PostMessage and simply
	// waits in the queue until Run drains it below.
	if u.m.set.AutoConnect {
		u.addLog(tr("设置：启动后自动连接"), false)
		u.doConnect()
	}

	_ = mw.Run()

	// Stop the workers before tearing anything down, so no goroutine posts into
	// a disposed window.
	if u.cancel != nil {
		u.cancel()
	}
	// The session choices (protocol, TUN, Psiphon, autostart) are part of the
	// preference file too, so closing the window is the last chance to record
	// them for the next run.
	u.persistSession()
	// State on disk is the source of truth (the UI flag can lag a connect
	// that just finished), so always run the disconnect cleanup: the system
	// proxy must never outlive the window, and the elevated daemon (when in
	// use) makes the restore silent. Safe on an already-disconnected machine.
	// Bounded: a wedged core kill, or a proxy restore that falls back to the
	// elevated helper and waits on a UAC prompt, must not keep a windowless
	// process alive in Task Manager.
	done := make(chan struct{})
	go func() {
		_ = runDisconnectCmd(context.Background(), options{mixedPort: core.DefaultMixedPort})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
	// Last line of defence, and it runs on both paths. runDisconnectCmd restores
	// the snapshot, but that call can wedge (elevation prompt nobody answered,
	// security software swallowing the write) and the state file can be missing
	// entirely. A host proxy pointing at a port whose core just died is the
	// single worst outcome of this program: the user closes it and every page
	// times out until they find Windows' proxy settings. Clearing is idempotent
	// and only touches the proxy when it names our port.
	clearProxyIfOurs(u.m.set.MixedPort, core.DefaultMixedPort)
	// Hand health ownership back: this window's claim must not outlive it, or
	// every other process would keep standing aside for an owner that left.
	releaseHealthOwner(os.Getpid())
	u.disposeFonts()
	u.freeGlowSprites()
	disposeLogo()
	cw.Dispose()
	mw.Dispose()
	return nil
}

// healStaleProxy clears a WinINET proxy that still points at our mixed port
// while nothing is listening on it. It is the startup half of the cleanup: the
// exit path restores the proxy, and this catches the sessions that never reached
// it (killed, crashed, or a restore that was blocked).
// healProxyIfStale clears a host proxy that points at our port while nothing is
// listening on it. Safe to call off the GUI thread; returns true when it
// actually cleared something, so the caller can log it once.
func healProxyIfStale(port int) bool {
	if port <= 0 {
		port = core.DefaultMixedPort
	}
	if !core.SystemProxyEnabledAt(port) {
		return false
	}
	if conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond); err == nil {
		_ = conn.Close()
		return false
	}
	return core.ClearSystemProxy() == nil
}

func (u *natUI) healStaleProxy() {
	port := u.m.set.MixedPort
	if port <= 0 {
		port = core.DefaultMixedPort
	}
	if !core.SystemProxyEnabledAt(port) {
		return
	}
	// A core left behind by a killed session still holds the port, so the
	// liveness probe below would see a listener and keep a proxy that is about
	// to die with the orphan. Sweep the orphans first — that is exactly the
	// sequence behind "I closed it, reopened it, still no internet": the stale
	// core answered the probe, the heal was skipped, then the watchdog killed
	// the core and the proxy was left pointing at nothing.
	if cDir, err := coreDir(); err == nil {
		_ = core.KillStaleCores(core.CoreInDir(cDir))
	}
	// Only stale when nothing answers: a second instance or a live core would
	// own this port, and clearing then would break a working session.
	if !healProxyIfStale(port) {
		return
	}
	u.addLog(trf("已清理上次退出残留的系统代理（127.0.0.1:%d）", port), false)
}

// syncPanics counts recovered callback panics so a broken worker reports once
// instead of flooding the panel.
var syncPanics int

func (u *natUI) sync(f func()) {
	if u.cw == nil {
		return
	}
	u.mw.Synchronize(func() {
		// A worker hands its result back through here. A panic inside the
		// callback would otherwise unwind the message loop and take the whole
		// process with it — the "it just closed by itself" report. Recover, log
		// once, and keep the session alive: whatever the callback failed to
		// apply is one stale value, not a lost connection.
		defer func() {
			if rec := recover(); rec != nil {
				syncPanics++
				if syncPanics <= 5 {
					u.appendLog(fmt.Sprintf("后台回调异常（已跳过该次更新）: %v", rec), 2, false, false)
					u.invalidate()
				}
			}
		}()
		f()
	})
}

func (u *natUI) invalidate() {
	if u.cw != nil {
		_ = u.cw.Invalidate()
	}
}

// ---------------------------------------------------------------------------
// Actions
// ---------------------------------------------------------------------------

// retryProxySet re-runs the host-side WinINET edit for a live connect whose
// first attempt security software blocked — the user has typically just added
// the client to the suite's trust list. The tunnel itself was already verified
// by the connect, so this only touches the proxy values and the state file.
func (u *natUI) retryProxySet() {
	st, err := loadState()
	if err != nil || !st.Connected || st.MixedPort == 0 {
		return
	}
	u.sync(func() { u.addLog("重新设置系统代理…", false) })
	snap, err := core.SetSystemProxy(st.MixedPort)
	if err != nil && proxyHelperAllowed() {
		u.sync(func() { u.addLog("请求管理员授权设置系统代理（仅本次需要 UAC 确认）…", false) })
		if herr := core.SetSystemProxyElevated(st.MixedPort); herr == nil {
			err = nil
		}
	}
	if err != nil {
		u.sync(func() { u.addLog("系统代理仍被拦截: "+err.Error(), true) })
		return
	}
	if raw, jerr := json.Marshal(snap); jerr == nil {
		st.ProxySnap = raw
	}
	st.ProxyWarn = ""
	if serr := saveState(st); serr != nil {
		u.sync(func() { u.addLog("状态保存失败: "+serr.Error(), true) })
		return
	}
	u.sync(func() { u.addLog("系统代理设置成功", false) })
}
