package webwin

import (
	"errors"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"glassforge/internal/wv2"
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	kernel = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassEx      = user32.NewProc("RegisterClassExW")
	procCreateWindowEx       = user32.NewProc("CreateWindowExW")
	procDestroyWindow        = user32.NewProc("DestroyWindow")
	procDefWindowProc        = user32.NewProc("DefWindowProcW")
	procGetMessage           = user32.NewProc("GetMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procDispatchMessage      = user32.NewProc("DispatchMessageW")
	procPostMessage          = user32.NewProc("PostMessageW")
	procPostQuitMessage      = user32.NewProc("PostQuitMessage")
	procShowWindow           = user32.NewProc("ShowWindow")
	procSetWindowPos         = user32.NewProc("SetWindowPos")
	procGetClientRect        = user32.NewProc("GetClientRect")
	procGetWindowRect        = user32.NewProc("GetWindowRect")
	procLoadCursor           = user32.NewProc("LoadCursorW")
	procSetTimer             = user32.NewProc("SetTimer")
	procKillTimer            = user32.NewProc("KillTimer")
	procSetLayeredAttribs    = user32.NewProc("SetLayeredWindowAttributes")
	procSetProp              = user32.NewProc("SetPropW")
	procRemoveProp           = user32.NewProc("RemovePropW")
	procGetPointerType       = user32.NewProc("GetPointerType")
	procGetMessageExtraInfo  = user32.NewProc("GetMessageExtraInfo")
	procSetCapture           = user32.NewProc("SetCapture")
	procReleaseCapture       = user32.NewProc("ReleaseCapture")
	procSetWinEventHook      = user32.NewProc("SetWinEventHook")
	procUnhookWinEvent       = user32.NewProc("UnhookWinEvent")
	procGetForegroundWindow  = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	procGetAncestor          = user32.NewProc("GetAncestor")
	procIsWindow             = user32.NewProc("IsWindow")
	procSetThreadDpiAwareCtx = user32.NewProc("SetThreadDpiAwarenessContext")
	procCreateSolidBrush     = gdi32.NewProc("CreateSolidBrush")
	procGetStockObject       = gdi32.NewProc("GetStockObject")
	procGetModuleHandle      = kernel.NewProc("GetModuleHandleW")
	procGlobalAddAtom        = kernel.NewProc("GlobalAddAtomW")
	procGlobalDeleteAtom     = kernel.NewProc("GlobalDeleteAtom")
)

const (
	wmDestroy          = 0x0002
	wmMove             = 0x0003
	wmSize             = 0x0005
	wmActivate         = 0x0006
	wmClose            = 0x0010
	wmMouseActivate    = 0x0021
	wmTimer            = 0x0113
	wmMouseMove        = 0x0200
	wmLButtonDown      = 0x0201
	wmLButtonUp        = 0x0202
	wmLButtonDblClk    = 0x0203
	wmRButtonDown      = 0x0204
	wmRButtonUp        = 0x0205
	wmRButtonDblClk    = 0x0206
	wmMButtonDown      = 0x0207
	wmMButtonUp        = 0x0208
	wmMButtonDblClk    = 0x0209
	wmMouseWheel       = 0x020A
	wmXButtonDown      = 0x020B
	wmXButtonUp        = 0x020C
	wmXButtonDblClk    = 0x020D
	wmMouseHWheel      = 0x020E
	wmCaptureChanged   = 0x0215
	wmPointerUpdate    = 0x0245
	wmPointerDown      = 0x0246
	wmPointerUp        = 0x0247
	wmPointerEnter     = 0x0249
	wmPointerLeave     = 0x024A
	wmPointerActivate  = 0x024B
	wmPointerCaptureCh = 0x024C
	wmPointerWheel     = 0x024E
	wmPointerHWheel    = 0x024F
	wmPointerRoutedTo  = 0x0251
	wmPointerRoutedAw  = 0x0252
	wmPointerRoutedRel = 0x0253
	wmDpiChanged       = 0x02E0
	wmApp              = 0x8000
	wmCommand          = wmApp + 1 // run the queued commands
	wmGuard            = wmApp + 2 // check the foreground window

	maNoActivate    = 3
	paNoActivate    = 3
	waInactive      = 0
	gaRootOwner     = 3
	eventForeground = 0x0003 // EVENT_SYSTEM_FOREGROUND
	wineventOut     = 0x0000 // WINEVENT_OUTOFCONTEXT
	ptMouse         = 4      // POINTER_INPUT_TYPE PT_MOUSE
	pointerInContac = 0x4    // POINTER_MESSAGE_FLAG_INCONTACT (HIWORD of wParam)

	wsPopup        = 0x80000000
	wsExTopmost    = 0x00000008
	wsExToolWindow = 0x00000080
	wsExLayered    = 0x00080000
	wsExNoActivate = 0x08000000
	lwaAlpha       = 0x2
	swShowNoActiv  = 4
	swpNoSize      = 0x0001
	swpNoMove      = 0x0002
	swpNoActivate  = 0x0010
	swpNoOwnerZOrd = 0x0200
	hwndTopmost    = ^uintptr(0) // (HWND)-1
	idcArrow       = 32512
	blackBrush     = 4
	errClassExists = 1410

	timerTick   = 1 // every second: topmost, foreground guard, retry
	timerRepeat = 2 // finger held: position again (page watchdog)

	// Background until the page paints: #0d1013 (COLORREF 0x00BBGGRR and
	// COREWEBVIEW2_COLOR A,R,G,B in memory order), like the app window.
	bgColorRef = 0x0013100D
	bgWebView  = 0xFF | 0x0D<<8 | 0x10<<16 | 0x13<<24

	// COREWEBVIEW2_PROCESS_FAILED_KIND
	kindBrowserExited      = 0
	kindRenderExited       = 1
	kindRenderUnresponsive = 2

	dpiPerMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (HANDLE)-4
)

// wndClassEx is WNDCLASSEXW, 80 bytes on 64-bit.
type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

// msg is MSG, 48 bytes on 64-bit.
type msg struct {
	Wnd     uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

// Window is one page window. Its methods may be called from any goroutine;
// a nil or closed Window ignores them.
type Window struct {
	opt  Options
	dll  string
	udf  string
	done chan struct{}

	hwnd      atomic.Uintptr // host window
	abandoned atomic.Bool    // Open gave up (timeout): never show it
	ready     chan error     // one value: nil once the page is asked for, or the error
	errMsg    atomic.Pointer[string]
	closeOnce sync.Once

	mu   sync.Mutex // cmds only; never held across a Win32 or COM call
	cmds []func()

	// Window thread only.
	input      uintptr // input window (owned by the host)
	readySent  bool
	starting   bool // a WebView2 is being created
	closing    bool
	env        uintptr
	ctrl       uintptr
	view       uintptr
	handlers   []*wv2.Handler
	nav        navState
	zoom       float64
	zoomFailed bool
	hook       uintptr // WinEvent hook (foreground)
	prevFg     uintptr // last foreground window that is not a page window
	penAtom    uintptr

	down    bool   // a contact is in progress
	byMouse bool   // ...made with the mouse
	ptrID   uint32 // its pointer (touch, pen)
	last    point  // its last position (screen)
	inRect  rect   // input window rectangle at its start (screen)
}

var (
	regOnce     sync.Once
	regErr      error
	hostClass   = syscall.StringToUTF16Ptr("GlassForgeWebPage")
	inputClass  = syscall.StringToUTF16Ptr("GlassForgeWebPageInput")
	penProp     = syscall.StringToUTF16Ptr("MicrosoftTabletPenServiceProperty")
	hostProcCb  uintptr
	inputProcCb uintptr
	winEventCb  uintptr

	// Lock-free lookups from the window procedures.
	hosts  sync.Map // host HWND → *Window
	inputs sync.Map // input HWND → *Window
	hooks  sync.Map // WinEvent hook → *Window
)

func register() error {
	regOnce.Do(func() {
		hostProcCb = syscall.NewCallback(hostProc)
		inputProcCb = syscall.NewCallback(inputProc)
		winEventCb = syscall.NewCallback(winEventProc)
		inst, _, _ := procGetModuleHandle.Call(0)
		cur, _, _ := procLoadCursor.Call(0, idcArrow)
		brush, _, _ := procCreateSolidBrush.Call(bgColorRef)
		black, _, _ := procGetStockObject.Call(blackBrush)
		for _, wc := range []wndClassEx{
			{WndProc: hostProcCb, Instance: inst, Cursor: cur, Background: brush, ClassName: hostClass},
			{WndProc: inputProcCb, Instance: inst, Cursor: cur, Background: black, ClassName: inputClass},
		} {
			wc.Size = uint32(unsafe.Sizeof(wc))
			if r, _, e := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
				if en, ok := e.(syscall.Errno); !ok || en != errClassExists {
					regErr = fmt.Errorf("webwin: RegisterClassExW: %v", e)
					return
				}
			}
		}
	})
	return regErr
}

// Available reports whether the WebView2 Runtime is installed.
func Available() bool { return wv2.Available() }

// Open creates the window on o.Rect and starts loading o.URL. It returns
// once WebView2 is ready (the page itself may still be loading, or BMS
// Glass absent: see Err), or with an error (at most 15 s later) when the
// runtime is missing or anything fails.
func Open(o Options) (*Window, error) {
	o, err := normalize(o)
	if err != nil {
		return nil, err
	}
	dll, v, err := wv2.FindRuntime()
	if err != nil {
		return nil, err
	}
	udf := o.DataDir
	if udf == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("webwin: no data folder: %v", err)
		}
		udf = filepath.Join(base, "GlassForge", "WebPages")
	}
	if err := os.MkdirAll(udf, 0o755); err != nil {
		return nil, fmt.Errorf("webwin: %v", err)
	}
	if _, err := wv2.CreateProc(dll, v); err != nil {
		return nil, err
	}
	w := &Window{opt: o, dll: dll, udf: udf, zoom: o.Zoom, done: make(chan struct{}), ready: make(chan error, 1)}
	w.nav.url = o.URL
	go w.run()
	t := time.NewTimer(openTimeout)
	defer t.Stop()
	select {
	case err := <-w.ready:
		if err != nil {
			return nil, err
		}
		return w, nil
	case <-t.C:
		w.abandoned.Store(true)
		w.post(w.destroy)
		return nil, errors.New("webwin: WebView2 did not start within 15 s")
	}
}

// run is the window thread: it owns both windows, the COM apartment and
// every WebView2 object.
func (w *Window) run() {
	// Locked until it ends: Go then discards the thread with its COM state.
	runtime.LockOSThread()
	defer close(w.done)
	// Physical pixels on this thread (window rectangles, WM_POINTER).
	if procSetThreadDpiAwareCtx.Find() == nil {
		procSetThreadDpiAwareCtx.Call(dpiPerMonitorV2)
	}
	if hr := wv2.CoInitialize(); wv2.Failed(hr) {
		w.signal(fmt.Errorf("webwin: CoInitializeEx: 0x%08X", uint32(hr)))
		return
	}
	defer wv2.CoUninitialize()
	if err := register(); err != nil {
		w.signal(err)
		return
	}
	inst, _, _ := procGetModuleHandle.Call(0)
	title, err := syscall.UTF16PtrFromString(w.opt.Title)
	if err != nil {
		title = syscall.StringToUTF16Ptr(defaultTitle)
	}
	r := w.opt.Rect
	// Hidden until WebView2 is ready (no WS_VISIBLE): ShowWindow
	// (SW_SHOWNOACTIVATE) shows them without activating them.
	h, _, e := procCreateWindowEx.Call(wsExNoActivate|wsExTopmost|wsExToolWindow,
		uintptr(unsafe.Pointer(hostClass)), uintptr(unsafe.Pointer(title)), wsPopup,
		uintptr(int32(r.Min.X)), uintptr(int32(r.Min.Y)), uintptr(r.Dx()), uintptr(r.Dy()),
		0, 0, inst, 0)
	if h == 0 {
		w.signal(fmt.Errorf("webwin: CreateWindowExW: %v", e))
		return
	}
	hosts.Store(h, w)
	w.hwnd.Store(h)
	defer hosts.Delete(h)

	// The input window: owned by the host, so always just above it.
	in, _, e := procCreateWindowEx.Call(wsExNoActivate|wsExTopmost|wsExToolWindow|wsExLayered,
		uintptr(unsafe.Pointer(inputClass)), uintptr(unsafe.Pointer(title)), wsPopup,
		uintptr(int32(r.Min.X)), uintptr(int32(r.Min.Y)), uintptr(r.Dx()), uintptr(r.Dy()),
		h, 0, inst, 0)
	if in == 0 {
		w.signal(fmt.Errorf("webwin: CreateWindowExW (input): %v", e))
		w.destroy()
	} else {
		inputs.Store(in, w)
		defer inputs.Delete(in)
		w.input = in
		w.setupInput()
		procSetTimer.Call(h, timerTick, 1000, 0)
		if procSetWinEventHook.Find() == nil {
			hk, _, _ := procSetWinEventHook.Call(eventForeground, eventForeground, 0, winEventCb, 0, 0, wineventOut)
			if hk != 0 {
				w.hook = hk
				hooks.Store(hk, w)
				defer hooks.Delete(hk)
			}
		}
		if fg, _, _ := procGetForegroundWindow.Call(); !w.isPageWindow(fg) {
			w.prevFg = fg
		}
		procPostMessage.Call(h, wmCommand, 0, 0) // commands queued before hwnd was known
		if err := w.startWebView(); err != nil {
			w.startFailed(err)
		}
	}

	var m msg
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	w.teardown()
	if w.hook != 0 { // window destroyed without destroy()
		procUnhookWinEvent.Call(w.hook)
		w.hook = 0
	}
	// The handlers stay pinned (WebView2 may still hold them) but no longer
	// keep this window alive.
	for _, hd := range w.handlers {
		hd.Detach()
	}
	w.signal(errors.New("webwin: window closed while starting"))
}

// setupInput (window thread): alpha 1/255 (invisible in practice, still
// hit-tested: alpha 0 would let the touches through to the WebView2), and
// no press-and-hold right click nor tap / flick feedback. Adapted from BMS
// Glass (FuchyBe/BMS-CPD) internal/overlay.
func (w *Window) setupInput() {
	if r, _, e := procSetLayeredAttribs.Call(w.input, 0, 1, lwaAlpha); r == 0 {
		log.Printf("webwin: SetLayeredWindowAttributes: %v", e)
	}
	w.penAtom, _, _ = procGlobalAddAtom.Call(uintptr(unsafe.Pointer(penProp)))
	procSetProp.Call(w.input, uintptr(unsafe.Pointer(penProp)),
		0x00000001|0x00000008|0x00000010|0x00000100|0x00010000)
}

// signal (window thread) answers Open once.
func (w *Window) signal(err error) {
	if w.readySent {
		return
	}
	w.readySent = true
	if err != nil && !w.abandoned.Load() {
		log.Printf("webwin %q: %v", w.opt.Title, err)
	}
	w.ready <- err
}

// ---- WebView2 ----

// startWebView (window thread) asks the runtime for an environment; the
// rest happens in the completion handlers.
func (w *Window) startWebView() error {
	w.starting = true
	envDone := wv2.NewHandler(wv2.IIDEnvCompletedHandler, w.environmentCreated)
	w.handlers = append(w.handlers, envDone)
	return wv2.CreateEnvironment(w.dll, w.udf, envDone)
}

// startFailed (window thread): before Open answered, the window goes and
// Open returns err; later (a rebuild), the next retry tries again.
func (w *Window) startFailed(err error) {
	w.starting = false
	w.teardown()
	if !w.readySent {
		w.signal(err)
		w.destroy()
		return
	}
	log.Printf("webwin %q: %v", w.opt.Title, err)
	w.nav.err = err.Error()
	w.publishErr()
}

func (w *Window) environmentCreated(code, env uintptr) uintptr {
	if w.closing || w.abandoned.Load() || w.hwnd.Load() == 0 {
		w.starting = false
		return wv2.SOK
	}
	if wv2.Failed(code) || env == 0 {
		w.startFailed(fmt.Errorf("WebView2 environment: HRESULT 0x%08X", uint32(code)))
		return wv2.SOK
	}
	// As the official loader does: hold the environment through its own
	// interface.
	if e := wv2.QueryInterface(env, &wv2.IIDEnvironment); e != 0 {
		w.env = e
	} else {
		wv2.Call(env, wv2.UnknownAddRef)
		w.env = env
	}
	ctrlDone := wv2.NewHandler(wv2.IIDCtrlCompletedHandler, w.controllerCreated)
	w.handlers = append(w.handlers, ctrlDone)
	if hr := wv2.Call(w.env, wv2.EnvCreateController, w.hwnd.Load(), ctrlDone.Ref()); wv2.Failed(hr) {
		w.startFailed(fmt.Errorf("WebView2 controller: HRESULT 0x%08X", uint32(hr)))
	}
	return wv2.SOK
}

func (w *Window) controllerCreated(code, ctrl uintptr) uintptr {
	if w.closing || w.abandoned.Load() || w.hwnd.Load() == 0 {
		w.starting = false
		if !wv2.Failed(code) && ctrl != 0 {
			wv2.Call(ctrl, wv2.CtrlClose)
		}
		return wv2.SOK
	}
	if wv2.Failed(code) || ctrl == 0 {
		w.startFailed(fmt.Errorf("WebView2 controller: HRESULT 0x%08X", uint32(code)))
		return wv2.SOK
	}
	wv2.Call(ctrl, wv2.UnknownAddRef)
	w.ctrl = ctrl
	if hr := wv2.Call(ctrl, wv2.CtrlGetCoreWebView2, uintptr(unsafe.Pointer(&w.view))); wv2.Failed(hr) || w.view == 0 {
		w.view = 0
		w.startFailed(fmt.Errorf("WebView2 view: HRESULT 0x%08X", uint32(hr)))
		return wv2.SOK
	}
	w.configure()
	if c2 := wv2.QueryInterface(ctrl, &wv2.IIDController2); c2 != 0 {
		wv2.Call(c2, wv2.Ctrl2PutBackgroundColor, bgWebView)
		wv2.Release(c2)
	}
	w.resize()
	wv2.Call(ctrl, wv2.CtrlPutIsVisible, 1)
	w.applyZoom()
	w.starting = false

	if !w.readySent {
		w.apply(w.nav.load(w.nav.url))
		h := w.hwnd.Load()
		procShowWindow.Call(h, swShowNoActiv)
		procShowWindow.Call(w.input, swShowNoActiv)
		w.raise()
		w.signal(nil)
	} else {
		log.Printf("webwin %q: WebView2 rebuilt", w.opt.Title)
		w.apply(w.nav.rebuilt())
	}
	w.publishErr()
	return wv2.SOK
}

// configure (window thread): settings, events and the touch bridge.
func (w *Window) configure() {
	var settings uintptr
	if hr := wv2.Call(w.view, wv2.ViewGetSettings, uintptr(unsafe.Pointer(&settings))); !wv2.Failed(hr) && settings != 0 {
		wv2.Call(settings, wv2.SettingsPutStatusBar, 0)
		wv2.Call(settings, wv2.SettingsPutDevTools, 0)
		wv2.Call(settings, wv2.SettingsPutContextMenus, 0)
		wv2.Call(settings, wv2.SettingsPutZoomControl, 0)
		wv2.Call(settings, wv2.SettingsPutBuiltInErrorPage, 0) // our waiting page instead
		// alert/confirm would open a modal window owned by the host, which
		// takes the focus: no default dialogs (they return at once).
		wv2.Call(settings, wv2.SettingsPutDefaultScriptDialogs, 0)
		wv2.Release(settings)
	}
	var token int64
	add := func(idx int, iid wv2.GUID, f func(a, b uintptr) uintptr) {
		h := wv2.NewHandler(iid, f)
		w.handlers = append(w.handlers, h)
		if hr := wv2.Call(w.view, idx, h.Ref(), uintptr(unsafe.Pointer(&token))); wv2.Failed(hr) {
			log.Printf("webwin: event %d: HRESULT 0x%08X", idx, uint32(hr))
		}
	}
	add(wv2.ViewAddNavCompleted, wv2.IIDNavCompletedHandler, w.navigationCompleted)
	add(wv2.ViewAddProcessFailed, wv2.IIDProcessFailedHandler, w.processFailed)
	// window.open / target=_blank would open a normal (activated) window:
	// refused.
	add(wv2.ViewAddNewWindow, wv2.IIDNewWindowHandler, func(sender, args uintptr) uintptr {
		wv2.Call(args, wv2.NewWindowArgsPutHandled, 1)
		return wv2.SOK
	})
	js, err := syscall.UTF16PtrFromString(bridgeJS)
	if err == nil {
		// No completion handler (allowed; go-webview2 does the same): the
		// script applies to the documents created after the call.
		if hr := wv2.Call(w.view, wv2.ViewAddScriptOnDocument, uintptr(unsafe.Pointer(js)), 0); wv2.Failed(hr) {
			log.Printf("webwin: touch bridge: HRESULT 0x%08X", uint32(hr))
		}
	}
}

func (w *Window) navigationCompleted(sender, args uintptr) uintptr {
	var ok, status int32
	wv2.Call(args, wv2.NavCompletedGetIsSuccess, uintptr(unsafe.Pointer(&ok)))
	if ok == 0 {
		wv2.Call(args, wv2.NavCompletedGetStatus, uintptr(unsafe.Pointer(&status)))
	}
	act := w.nav.completed(ok != 0, int(status), time.Now())
	if ok != 0 {
		w.applyZoom()
	}
	w.apply(act)
	w.publishErr()
	return wv2.SOK
}

// processFailed: a dead page process shows the waiting page (the next
// navigation starts a new one); a dead browser process, or a page that
// stopped answering, means a new WebView2. Done from a command, outside
// the event of the WebView2 being closed.
func (w *Window) processFailed(sender, args uintptr) uintptr {
	var kind int32
	wv2.Call(args, wv2.ProcessFailedGetKind, uintptr(unsafe.Pointer(&kind)))
	var act navAction
	switch kind {
	case kindBrowserExited, kindRenderUnresponsive:
		act = w.nav.failed(fmt.Sprintf("WebView2 process failed (kind %d)", kind), true, time.Now())
		w.post(w.teardown)
	case kindRenderExited:
		act = w.nav.failed("WebView2 page process ended", false, time.Now())
	default: // GPU or utility process: WebView2 restarts it itself
		log.Printf("webwin %q: a WebView2 process failed (kind %d)", w.opt.Title, kind)
		return wv2.SOK
	}
	log.Printf("webwin %q: %s", w.opt.Title, w.nav.err)
	w.publishErr()
	w.post(func() { w.apply(act) })
	return wv2.SOK
}

// apply (window thread) carries out a navigation decision.
func (w *Window) apply(act navAction) {
	switch act {
	case navLoad:
		if w.view == 0 {
			return
		}
		u, err := syscall.UTF16PtrFromString(w.nav.url)
		hr := uintptr(wv2.EFail)
		if err == nil {
			hr = wv2.Call(w.view, wv2.ViewNavigate, uintptr(unsafe.Pointer(u)))
		}
		if wv2.Failed(hr) {
			w.apply(w.nav.completed(false, 0, time.Now()))
		}
	case navShowWaiting:
		if w.view == 0 {
			return
		}
		if p, err := syscall.UTF16PtrFromString(waitingHTML(w.nav.url, w.nav.err)); err == nil {
			wv2.Call(w.view, wv2.ViewNavigateToString, uintptr(unsafe.Pointer(p)))
		}
	case navRebuild:
		if w.starting || w.closing {
			return
		}
		w.teardown()
		if err := w.startWebView(); err != nil {
			w.startFailed(err)
		}
	}
}

func (w *Window) publishErr() {
	s := w.nav.err
	w.errMsg.Store(&s)
}

// applyZoom (window thread) sets the zoom factor of the page.
func (w *Window) applyZoom() {
	if w.ctrl == 0 || w.zoomFailed {
		return
	}
	if hr := wv2.CallDouble(w.ctrl, wv2.CtrlPutZoomFactor, w.zoom); wv2.Failed(hr) {
		w.zoomFailed = true // logged once
		log.Printf("webwin %q: zoom not set: HRESULT 0x%08X", w.opt.Title, uint32(hr))
	}
}

// resize (window thread) fits the page to the client area.
func (w *Window) resize() {
	if w.ctrl == 0 {
		return
	}
	var cr wv2.Rect
	procGetClientRect.Call(w.hwnd.Load(), uintptr(unsafe.Pointer(&cr)))
	wv2.PutBounds(w.ctrl, cr)
}

// teardown (window thread) closes WebView2; it may run more than once.
func (w *Window) teardown() {
	if w.ctrl != 0 {
		wv2.Call(w.ctrl, wv2.CtrlClose)
	}
	wv2.Release(w.view)
	wv2.Release(w.ctrl)
	wv2.Release(w.env)
	w.view, w.ctrl, w.env = 0, 0, 0
}

// destroy (window thread) closes WebView2 and both windows; the message
// loop then ends.
func (w *Window) destroy() {
	if w.closing {
		return
	}
	w.closing = true
	w.endContact(false)
	w.teardown()
	h := w.hwnd.Load()
	if h != 0 {
		procKillTimer.Call(h, timerTick)
		procKillTimer.Call(h, timerRepeat)
	}
	if w.hook != 0 {
		procUnhookWinEvent.Call(w.hook)
		w.hook = 0
	}
	if w.input != 0 {
		procRemoveProp.Call(w.input, uintptr(unsafe.Pointer(penProp)))
		if w.penAtom != 0 {
			procGlobalDeleteAtom.Call(w.penAtom)
			w.penAtom = 0
		}
		procDestroyWindow.Call(w.input)
		w.input = 0
	}
	if h != 0 {
		if ok, _, _ := procIsWindow.Call(h); ok != 0 {
			procDestroyWindow.Call(h) // WM_DESTROY: PostQuitMessage
		}
	}
}

// ---- placement, foreground ----

// raise (window thread) puts both windows back on top, never activating
// them (BMS may put its own window topmost).
func (w *Window) raise() {
	procSetWindowPos.Call(w.hwnd.Load(), hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	if w.input != 0 {
		procSetWindowPos.Call(w.input, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	}
}

// moveTo (window thread) places both windows over r.
func (w *Window) moveTo(r rect) {
	w.endContact(true)
	x, y, cx, cy := uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top)
	procSetWindowPos.Call(w.hwnd.Load(), hwndTopmost, x, y, cx, cy, swpNoActivate)
	if w.input != 0 {
		procSetWindowPos.Call(w.input, hwndTopmost, x, y, cx, cy, swpNoActivate|swpNoOwnerZOrd)
	}
}

// isPageWindow reports whether h is, or is owned by, a window of this
// package (any page window, not only this one): WebView2 child windows have
// the host as root, its pop-ups have it as owner.
func (w *Window) isPageWindow(h uintptr) bool {
	if h == 0 {
		return false
	}
	root, _, _ := procGetAncestor.Call(h, gaRootOwner)
	for _, c := range []uintptr{h, root} {
		if c == 0 {
			continue
		}
		if _, ok := hosts.Load(c); ok {
			return true
		}
		if _, ok := inputs.Load(c); ok {
			return true
		}
	}
	return false
}

// guard (window thread): should a page window have become the foreground
// window, the previous one (BMS) gets it back.
func (w *Window) guard(fg uintptr) {
	if fg == 0 || w.closing {
		return
	}
	if !w.isPageWindow(fg) {
		w.prevFg = fg
		return
	}
	p := w.prevFg
	if p == 0 {
		return
	}
	if ok, _, _ := procIsWindow.Call(p); ok == 0 {
		w.prevFg = 0
		return
	}
	procSetForegroundWindow.Call(p)
}

func winEventProc(hook, event, hwnd, idObject, idChild, thread, ms uintptr) uintptr {
	if v, ok := hooks.Load(hook); ok && event == eventForeground {
		v.(*Window).guard(hwnd)
	}
	return 0
}

// ---- commands ----

// post queues f for the window thread (never waits).
func (w *Window) post(f func()) {
	w.mu.Lock()
	w.cmds = append(w.cmds, f)
	w.mu.Unlock()
	if h := w.hwnd.Load(); h != 0 {
		procPostMessage.Call(h, wmCommand, 0, 0)
	}
}

func (w *Window) runCommands() {
	w.mu.Lock()
	cmds := w.cmds
	w.cmds = nil
	w.mu.Unlock()
	for _, f := range cmds {
		if w.closing {
			return
		}
		f()
	}
}

// Move places the window over r (desktop pixels, physical).
func (w *Window) Move(r image.Rectangle) {
	if w == nil || w.Closed() {
		return
	}
	r = r.Canon()
	if r.Empty() {
		return
	}
	w.post(func() { w.moveTo(toRect(r)) })
}

// Navigate shows url (http or https) in the window; another URL is
// refused (Err tells).
func (w *Window) Navigate(url string) {
	if w == nil || w.Closed() {
		return
	}
	u, err := checkURL(url)
	w.post(func() {
		if err != nil {
			w.nav.err = err.Error()
			w.publishErr()
			return
		}
		w.opt.URL = u
		if w.view == 0 {
			// Starting or rebuilding: the new WebView2 loads it.
			w.nav.url = u
			return
		}
		w.apply(w.nav.load(u))
		w.publishErr()
	})
}

// SetZoom sets the zoom factor of the page (<=0 means 1).
func (w *Window) SetZoom(z float64) {
	if w == nil || w.Closed() {
		return
	}
	z = normZoom(z)
	w.post(func() {
		w.zoom = z
		w.zoomFailed = false
		w.applyZoom()
	})
}

// Close closes the window and waits (at most 5 s) for it to go. It may be
// called more than once.
func (w *Window) Close() {
	if w == nil {
		return
	}
	w.closeOnce.Do(func() {
		if w.Closed() {
			return
		}
		w.post(w.destroy)
		select {
		case <-w.done:
		case <-time.After(closeTimeout):
			log.Printf("webwin %q: window did not close within %v", w.opt.Title, closeTimeout)
		}
	})
}

// Closed reports whether the window is gone.
func (w *Window) Closed() bool {
	if w == nil {
		return true
	}
	select {
	case <-w.done:
		return true
	default:
		return false
	}
}

// Err is the last navigation or runtime error ("" when the page loaded),
// for instance while BMS Glass is not running.
func (w *Window) Err() string {
	if w == nil {
		return ""
	}
	if p := w.errMsg.Load(); p != nil {
		return *p
	}
	return ""
}

// ---- window procedures ----

func hostProc(hwnd, message, wParam, lParam uintptr) uintptr {
	v, ok := hosts.Load(hwnd)
	if !ok {
		r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
		return r
	}
	w := v.(*Window)
	switch message {
	case wmCommand:
		w.runCommands()
		return 0
	case wmMouseActivate:
		return maNoActivate
	case wmPointerActivate:
		return paNoActivate
	case wmActivate:
		if wParam&0xFFFF != waInactive {
			procPostMessage.Call(hwnd, wmGuard, 0, 0)
		}
	case wmGuard:
		fg, _, _ := procGetForegroundWindow.Call()
		w.guard(fg)
		return 0
	case wmSize:
		w.resize()
		return 0
	case wmMove:
		if w.ctrl != 0 {
			// Keeps <select> drop-downs and other pop-ups in place.
			wv2.Call(w.ctrl, wv2.CtrlNotifyParentMoved)
		}
		return 0
	case wmTimer:
		switch wParam {
		case timerTick:
			w.raise()
			fg, _, _ := procGetForegroundWindow.Call()
			w.guard(fg)
			w.apply(w.nav.tick(time.Now()))
			w.publishErr()
			return 0
		case timerRepeat:
			if w.down {
				w.emit(phaseMove, w.last)
			}
			return 0
		}
	case wmDpiChanged:
		// Rectangles are physical pixels: keep the one we were given
		// (WebView2 rescales the page itself).
		return 0
	case wmClose:
		return 0 // only Close ends the window
	case wmDestroy:
		w.closing = true
		w.teardown()
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

func inputProc(hwnd, message, wParam, lParam uintptr) uintptr {
	v, ok := inputs.Load(hwnd)
	if !ok {
		r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
		return r
	}
	w := v.(*Window)
	switch message {
	case wmMouseActivate:
		// A click (or touch) must not take the focus from BMS.
		return maNoActivate
	case wmPointerActivate:
		return paNoActivate
	case wmActivate:
		if wParam&0xFFFF != waInactive {
			procPostMessage.Call(w.hwnd.Load(), wmGuard, 0, 0)
		}
	case wmPointerDown, wmPointerUpdate, wmPointerUp, wmPointerEnter, wmPointerLeave, wmPointerCaptureCh,
		wmPointerWheel, wmPointerHWheel, wmPointerRoutedTo, wmPointerRoutedAw, wmPointerRoutedRel:
		if w.pointer(message, wParam, lParam) {
			return 0 // consumed: no DefWindowProc, so no promotion to mouse input
		}
	case wmLButtonDown, wmLButtonDblClk:
		w.mouseButton(hwnd, true, lParam)
		return 0
	case wmLButtonUp:
		w.mouseButton(hwnd, false, lParam)
		return 0
	case wmMouseMove:
		if w.down && w.byMouse && !isTouchSignature(extraInfo()) {
			w.last = clientToScreen(lParam, w.inRect)
			w.emit(phaseMove, w.last)
		}
		return 0
	case wmCaptureChanged:
		if w.down && w.byMouse {
			w.endContact(true) // capture lost: cancelled, not a click
		}
		return 0
	case wmRButtonDown, wmRButtonUp, wmRButtonDblClk, wmMButtonDown, wmMButtonUp, wmMButtonDblClk,
		wmXButtonDown, wmXButtonUp, wmXButtonDblClk, wmMouseWheel, wmMouseHWheel:
		return 0
	case wmDpiChanged:
		return 0
	case wmClose:
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

// ---- contacts (window thread) ----
// Adapted from BMS Glass (FuchyBe/BMS-CPD) internal/overlay (pointer,
// mouseButton): one contact at a time, the first finger.

func lparamPoint(lp uintptr) point {
	return point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
}

func clientToScreen(lp uintptr, r rect) point {
	p := lparamPoint(lp)
	return point{p.X + r.Left, p.Y + r.Top}
}

func extraInfo() uintptr {
	r, _, _ := procGetMessageExtraInfo.Call()
	return r
}

// begin starts a contact at p (screen).
func (w *Window) begin(p point, mouse bool, id uint32) {
	var wr rect
	if ok, _, _ := procGetWindowRect.Call(w.input, uintptr(unsafe.Pointer(&wr))); ok == 0 {
		return
	}
	w.inRect = wr
	w.down, w.byMouse, w.ptrID, w.last = true, mouse, id, p
	w.emit(phaseDown, p)
	procSetTimer.Call(w.hwnd.Load(), timerRepeat, uintptr(repeatEvery/time.Millisecond), 0)
}

// end ends the contact at p: a tap (click) on the page.
func (w *Window) end(p point) {
	w.last = p
	w.down = false
	procKillTimer.Call(w.hwnd.Load(), timerRepeat)
	w.emit(phaseUp, p)
}

// endContact drops a contact in progress (cancel: no click).
func (w *Window) endContact(send bool) {
	if !w.down {
		return
	}
	w.down = false
	procKillTimer.Call(w.hwnd.Load(), timerRepeat)
	if send {
		w.emit(phaseCancel, w.last)
	}
	if w.byMouse {
		w.byMouse = false
		procReleaseCapture.Call()
	}
}

// pointer handles WM_POINTER* for touch and pen; it returns false for mouse
// pointers (left to DefWindowProc, which turns them into mouse messages).
func (w *Window) pointer(m, wp, lp uintptr) bool {
	id := uint32(wp & 0xFFFF)
	if procGetPointerType.Find() == nil {
		var typ uint32
		if r, _, _ := procGetPointerType.Call(uintptr(id), uintptr(unsafe.Pointer(&typ))); r != 0 && typ == ptMouse {
			return false
		}
	}
	p := lparamPoint(lp) // screen coordinates
	flags := uint32(wp>>16) & 0xFFFF
	switch m {
	case wmPointerDown:
		if !w.down {
			w.begin(p, false, id)
		}
	case wmPointerUpdate:
		if w.down && !w.byMouse && id == w.ptrID && flags&pointerInContac != 0 {
			w.last = p
			w.emit(phaseMove, p)
		}
	case wmPointerUp:
		if w.down && !w.byMouse && id == w.ptrID {
			w.end(p)
		}
	case wmPointerCaptureCh:
		if w.down && !w.byMouse && id == w.ptrID {
			w.endContact(true)
		}
	}
	return true
}

// mouseButton handles real mouse clicks (left button).
func (w *Window) mouseButton(hwnd uintptr, down bool, lp uintptr) {
	if isTouchSignature(extraInfo()) {
		return // promoted touch: already handled as WM_POINTER
	}
	if down {
		if w.down {
			return
		}
		var wr rect
		procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
		w.begin(clientToScreen(lp, wr), true, 0)
		if w.down {
			procSetCapture.Call(hwnd)
		}
		return
	}
	if w.down && w.byMouse {
		p := clientToScreen(lp, w.inRect)
		w.byMouse = false // before ReleaseCapture: its WM_CAPTURECHANGED is no cancel
		procReleaseCapture.Call()
		w.end(p)
	}
}

// emit posts one contact to the page (touch bridge).
func (w *Window) emit(phase string, p point) {
	if w.view == 0 {
		return
	}
	x, y := normalizePt(p, w.inRect)
	if s, err := syscall.UTF16PtrFromString(touchJSON(phase, x, y)); err == nil {
		wv2.Call(w.view, wv2.ViewPostWebMessageAsJSON, uintptr(unsafe.Pointer(s)))
	}
}
