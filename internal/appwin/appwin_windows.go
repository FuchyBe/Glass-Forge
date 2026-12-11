package appwin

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

	"glassforge/internal/overlay"
	"glassforge/internal/wv2"
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	kernel = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassEx   = user32.NewProc("RegisterClassExW")
	procCreateWindowEx    = user32.NewProc("CreateWindowExW")
	procDestroyWindow     = user32.NewProc("DestroyWindow")
	procDefWindowProc     = user32.NewProc("DefWindowProcW")
	procGetMessage        = user32.NewProc("GetMessageW")
	procTranslateMessage  = user32.NewProc("TranslateMessage")
	procDispatchMessage   = user32.NewProc("DispatchMessageW")
	procPostMessage       = user32.NewProc("PostMessageW")
	procPostQuitMessage   = user32.NewProc("PostQuitMessage")
	procShowWindow        = user32.NewProc("ShowWindow")
	procSetForeground     = user32.NewProc("SetForegroundWindow")
	procBringWindowToTop  = user32.NewProc("BringWindowToTop")
	procIsIconic          = user32.NewProc("IsIconic")
	procIsZoomed          = user32.NewProc("IsZoomed")
	procIsWindow          = user32.NewProc("IsWindow")
	procGetWindowRect     = user32.NewProc("GetWindowRect")
	procGetClientRect     = user32.NewProc("GetClientRect")
	procSetWindowPos      = user32.NewProc("SetWindowPos")
	procSetWindowText     = user32.NewProc("SetWindowTextW")
	procLoadImage         = user32.NewProc("LoadImageW")
	procLoadIcon          = user32.NewProc("LoadIconW")
	procLoadCursor        = user32.NewProc("LoadCursorW")
	procGetSystemMetrics  = user32.NewProc("GetSystemMetrics")
	procGetDpiForWindow   = user32.NewProc("GetDpiForWindow")
	procGetDpiForSystem   = user32.NewProc("GetDpiForSystem")
	procMonitorFromWindow = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfo    = user32.NewProc("GetMonitorInfoW")
	procCreateSolidBrush  = gdi32.NewProc("CreateSolidBrush")
	procGetModuleHandle   = kernel.NewProc("GetModuleHandleW")
)

const (
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	wmSetFocus      = 0x0007
	wmClose         = 0x0010
	wmGetMinMaxInfo = 0x0024
	wmDpiChanged    = 0x02E0
	wmApp           = 0x8000
	wmCommand       = wmApp + 1 // run the queued commands

	sizeMinimized = 1

	wsOverlappedWindow = 0x00CF0000

	swShow       = 5
	swShowNormal = 1
	swRestore    = 9

	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010

	imageIcon      = 1
	smCxIcon       = 11
	smCyIcon       = 12
	smCxSmIcon     = 49
	smCySmIcon     = 50
	idiApplication = 32512
	idcArrow       = 32512

	monitorDefaultToNearest = 2

	errClassExists = 1410

	openTimeout  = 15 * time.Second
	closeTimeout = 5 * time.Second

	// Background behind the page until it paints (COLORREF 0x00BBGGRR and
	// COREWEBVIEW2_COLOR A,R,G,B in memory order): the app's --bg #0d1013,
	// the manual's #e9edf0.
	bgColorRef     = 0x0013100D
	bgWebViewDark  = 0xFF | 0x0D<<8 | 0x10<<16 | 0x13<<24
	bgWebViewLight = 0xFF | 0xE9<<8 | 0xED<<16 | 0xF0<<24
	hwndTopmost    = ^uintptr(0)     // (HWND)-1
	hwndNoTopmost  = ^uintptr(0) - 1 // (HWND)-2
)

type rect struct{ Left, Top, Right, Bottom int32 }

func (r rect) image() image.Rectangle {
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
}

type point struct{ X, Y int32 }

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

// minMaxInfo is MINMAXINFO, 40 bytes.
type minMaxInfo struct {
	Reserved     point
	MaxSize      point
	MaxPosition  point
	MinTrackSize point
	MaxTrackSize point
}

// monitorInfo is MONITORINFO, 40 bytes.
type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

// Window is one app window. Its methods may be called from any goroutine;
// a nil or closed Window ignores them.
type Window struct {
	opt  Options
	dll  string
	udf  string
	done chan struct{}

	hwnd      atomic.Uintptr
	abandoned atomic.Bool // Open gave up (timeout): never show it
	ready     chan error  // one value: nil once the page loads, or the error
	closeOnce sync.Once

	mu      sync.Mutex
	cmds    []func()
	normal  image.Rectangle
	child   *Window // the window opened by the page (manual)
	closing bool    // Close was called

	childMu sync.Mutex // one child opening at a time

	// Window thread only.
	readySent bool
	env       uintptr
	ctrl      uintptr
	view      uintptr
	handlers  []*wv2.Handler
}

var (
	regOnce    sync.Once
	regErr     error
	className  = syscall.StringToUTF16Ptr("GlassForgeWindow")
	wndProcPtr uintptr

	winMu   sync.Mutex
	windows = map[uintptr]*Window{}
)

func register() error {
	regOnce.Do(func() {
		wndProcPtr = syscall.NewCallback(wndProc)
		inst, _, _ := procGetModuleHandle.Call(0)
		cur, _, _ := procLoadCursor.Call(0, idcArrow)
		brush, _, _ := procCreateSolidBrush.Call(bgColorRef)
		wc := wndClassEx{
			WndProc:    wndProcPtr,
			Instance:   inst,
			Icon:       loadIcon(smCxIcon, smCyIcon),
			Cursor:     cur,
			Background: brush,
			ClassName:  className,
			IconSm:     loadIcon(smCxSmIcon, smCySmIcon),
		}
		wc.Size = uint32(unsafe.Sizeof(wc))
		if r, _, e := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			if en, ok := e.(syscall.Errno); !ok || en != errClassExists {
				regErr = fmt.Errorf("RegisterClassExW: %v", e)
			}
		}
	})
	return regErr
}

// loadIcon takes the exe's own icon when one is embedded (named "APP" by
// go-winres, or resource 1), else the standard application icon.
func loadIcon(mx, my uintptr) uintptr {
	inst, _, _ := procGetModuleHandle.Call(0)
	cx, _, _ := procGetSystemMetrics.Call(mx)
	cy, _, _ := procGetSystemMetrics.Call(my)
	for _, name := range []uintptr{uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("APP"))), 1} {
		if h, _, _ := procLoadImage.Call(inst, name, imageIcon, cx, cy, 0); h != 0 {
			return h
		}
	}
	h, _, _ := procLoadIcon.Call(0, idiApplication)
	return h
}

func systemDPI() int {
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d != 0 {
			return int(d)
		}
	}
	return 96
}

func windowDPI(hwnd uintptr) int {
	if procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(hwnd); d != 0 {
			return int(d)
		}
	}
	return systemDPI()
}

// monitorWork is the work area of the monitor showing hwnd.
func monitorWork(hwnd uintptr) image.Rectangle {
	m, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if m == 0 {
		return image.Rectangle{}
	}
	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	if r, _, _ := procGetMonitorInfo.Call(m, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return image.Rectangle{}
	}
	return mi.Work.image()
}

// Available reports whether the WebView2 Runtime (Evergreen, per-machine
// or per-user) is installed.
func Available() bool { return wv2.Available() }

// Open creates the window and shows it once WebView2 has started loading
// o.URL. It returns an error (at most 15 s later) when the runtime is
// missing or anything fails; the caller then uses the default browser.
func Open(o Options) (*Window, error) {
	if o.URL == "" {
		return nil, errors.New("appwin: no URL")
	}
	if o.origin == "" {
		o.origin = o.URL
	}
	if o.Title == "" {
		o.Title = "Glass Forge"
	}
	dll, v, err := wv2.FindRuntime()
	if err != nil {
		return nil, err
	}
	udf := o.DataDir
	if udf == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("appwin: no data folder: %v", err)
		}
		udf = filepath.Join(base, "GlassForge", "WebView2")
	}
	if err := os.MkdirAll(udf, 0o755); err != nil {
		return nil, fmt.Errorf("appwin: %v", err)
	}
	if _, err := wv2.CreateProc(dll, v); err != nil {
		return nil, err
	}
	w := &Window{opt: o, dll: dll, udf: udf, done: make(chan struct{}), ready: make(chan error, 1)}
	r := placeRect(o.Rect, overlay.Monitors(), systemDPI())
	go w.run(r)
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
		return nil, errors.New("appwin: WebView2 did not start within 15 s")
	}
}

// run is the window thread: it owns the window, the COM apartment and
// every WebView2 object.
func (w *Window) run(r image.Rectangle) {
	// The thread stays locked until it ends: Go then discards it with its
	// COM state.
	runtime.LockOSThread()
	defer close(w.done)
	if hr := wv2.CoInitialize(); wv2.Failed(hr) {
		w.signal(fmt.Errorf("appwin: CoInitializeEx: 0x%08X", uint32(hr)))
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
		title = syscall.StringToUTF16Ptr("Glass Forge")
	}
	// Hidden until the page loads: a failure shows nothing before the
	// browser opens instead.
	h, _, e := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)),
		wsOverlappedWindow, uintptr(int32(r.Min.X)), uintptr(int32(r.Min.Y)), uintptr(r.Dx()), uintptr(r.Dy()),
		0, 0, inst, 0)
	if h == 0 {
		w.signal(fmt.Errorf("appwin: CreateWindowExW: %v", e))
		return
	}
	winMu.Lock()
	windows[h] = w
	winMu.Unlock()
	w.hwnd.Store(h)
	w.trackNormal()
	procPostMessage.Call(h, wmCommand, 0, 0) // commands queued before hwnd was known

	if err := w.startWebView(); err != nil {
		w.signal(err)
		w.destroy()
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
	winMu.Lock()
	delete(windows, h)
	winMu.Unlock()
	// The handlers stay pinned (WebView2 may still hold them) but no
	// longer keep this window alive.
	for _, hd := range w.handlers {
		hd.Detach()
	}
	w.signal(errors.New("appwin: window closed while starting"))
}

// signal (window thread) answers Open once.
func (w *Window) signal(err error) {
	if w.readySent {
		return
	}
	w.readySent = true
	if err != nil && !w.abandoned.Load() {
		log.Printf("appwin: %v", err)
	}
	w.ready <- err
}

// startWebView (window thread) asks the runtime for an environment; the
// rest happens in the completion handlers.
func (w *Window) startWebView() error {
	envDone := wv2.NewHandler(wv2.IIDEnvCompletedHandler, w.environmentCreated)
	w.handlers = append(w.handlers, envDone)
	return wv2.CreateEnvironment(w.dll, w.udf, envDone)
}

func (w *Window) environmentCreated(code, env uintptr) uintptr {
	hwnd := w.hwnd.Load()
	if w.abandoned.Load() || hwnd == 0 {
		w.destroy()
		return wv2.SOK
	}
	if wv2.Failed(code) || env == 0 {
		w.signal(fmt.Errorf("WebView2 environment: HRESULT 0x%08X", uint32(code)))
		w.destroy()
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
	if hr := wv2.Call(w.env, wv2.EnvCreateController, hwnd, ctrlDone.Ref()); wv2.Failed(hr) {
		w.signal(fmt.Errorf("WebView2 controller: HRESULT 0x%08X", uint32(hr)))
		w.destroy()
	}
	return wv2.SOK
}

func (w *Window) controllerCreated(code, ctrl uintptr) uintptr {
	if wv2.Failed(code) || ctrl == 0 {
		w.signal(fmt.Errorf("WebView2 controller: HRESULT 0x%08X", uint32(code)))
		w.destroy()
		return wv2.SOK
	}
	wv2.Call(ctrl, wv2.UnknownAddRef)
	w.ctrl = ctrl
	if w.abandoned.Load() || w.hwnd.Load() == 0 {
		w.destroy()
		return wv2.SOK
	}
	if hr := wv2.Call(ctrl, wv2.CtrlGetCoreWebView2, uintptr(unsafe.Pointer(&w.view))); wv2.Failed(hr) || w.view == 0 {
		w.view = 0
		w.signal(fmt.Errorf("WebView2 view: HRESULT 0x%08X", uint32(hr)))
		w.destroy()
		return wv2.SOK
	}
	w.configure()

	// Background until the page paints (ICoreWebView2Controller2, runtime
	// 86+; ignored if missing).
	if c2 := wv2.QueryInterface(ctrl, &wv2.IIDController2); c2 != 0 {
		bg := uintptr(bgWebViewDark)
		if w.opt.child {
			bg = bgWebViewLight
		}
		wv2.Call(c2, wv2.Ctrl2PutBackgroundColor, bg)
		wv2.Release(c2)
	}
	w.resize()
	wv2.Call(ctrl, wv2.CtrlPutIsVisible, 1)

	u, err := syscall.UTF16PtrFromString(w.opt.URL)
	if err != nil {
		w.signal(fmt.Errorf("appwin: bad URL: %v", err))
		w.destroy()
		return wv2.SOK
	}
	if hr := wv2.Call(w.view, wv2.ViewNavigate, uintptr(unsafe.Pointer(u))); wv2.Failed(hr) {
		w.signal(fmt.Errorf("WebView2 Navigate: HRESULT 0x%08X", uint32(hr)))
		w.destroy()
		return wv2.SOK
	}
	h := w.hwnd.Load()
	procShowWindow.Call(h, swShowNormal)
	w.toFront()
	w.signal(nil)
	return wv2.SOK
}

// configure (window thread) sets the settings and the event handlers.
func (w *Window) configure() {
	var settings uintptr
	if hr := wv2.Call(w.view, wv2.ViewGetSettings, uintptr(unsafe.Pointer(&settings))); !wv2.Failed(hr) && settings != 0 {
		wv2.Call(settings, wv2.SettingsPutStatusBar, 0)
		dev := uintptr(0)
		if w.opt.DevTools {
			dev = 1
		}
		wv2.Call(settings, wv2.SettingsPutDevTools, dev)
		// Default context menus, script dialogs (alert/confirm), file
		// pickers and downloads stay as WebView2 provides them.
		wv2.Release(settings)
	}
	var token int64
	add := func(idx int, iid wv2.GUID, f func(a, b uintptr) uintptr) {
		h := wv2.NewHandler(iid, f)
		w.handlers = append(w.handlers, h)
		if hr := wv2.Call(w.view, idx, h.Ref(), uintptr(unsafe.Pointer(&token))); wv2.Failed(hr) {
			log.Printf("appwin: event %d: HRESULT 0x%08X", idx, uint32(hr))
		}
	}
	add(wv2.ViewAddNewWindow, wv2.IIDNewWindowHandler, w.newWindowRequested)
	add(wv2.ViewAddNavStarting, wv2.IIDNavStartingHandler, w.navigationStarting)
	add(wv2.ViewAddProcessFailed, wv2.IIDProcessFailedHandler, func(sender, args uintptr) uintptr {
		log.Printf("appwin: a WebView2 process failed")
		return wv2.SOK
	})
	if w.opt.child {
		add(wv2.ViewAddTitleChanged, wv2.IIDTitleChangedHandler, w.titleChanged)
	}
}

// newWindowRequested: window.open and target=_blank links. The app's own
// pages (the manual) open in a second app window, other sites in the
// user's browser (OnExternal).
func (w *Window) newWindowRequested(sender, args uintptr) uintptr {
	uri := wv2.GetString(args, wv2.NewWindowArgsGetURI)
	switch classify(w.opt.origin, uri) {
	case linkInternal:
		wv2.Call(args, wv2.NewWindowArgsPutHandled, 1)
		go w.openChild(uri)
	case linkExternal:
		if f := w.opt.OnExternal; f != nil {
			wv2.Call(args, wv2.NewWindowArgsPutHandled, 1)
			go f(uri)
		}
	}
	return wv2.SOK
}

// navigationStarting keeps the app window on the app: a link to another
// site, followed in place, goes to the browser instead.
func (w *Window) navigationStarting(sender, args uintptr) uintptr {
	uri := wv2.GetString(args, wv2.NavStartingArgsGetURI)
	if classify(w.opt.origin, uri) == linkExternal {
		if f := w.opt.OnExternal; f != nil {
			wv2.Call(args, wv2.NavStartingArgsPutCancel, 1)
			go f(uri)
		}
	}
	return wv2.SOK
}

func (w *Window) titleChanged(sender, args uintptr) uintptr {
	if t := wv2.GetString(sender, wv2.ViewGetDocumentTitle); t != "" {
		if p, err := syscall.UTF16PtrFromString(t); err == nil {
			procSetWindowText.Call(w.hwnd.Load(), uintptr(unsafe.Pointer(p)))
		}
	}
	return wv2.SOK
}

// openChild shows u in the window opened by the page, opening it if
// needed. If it cannot open, u goes to the browser.
func (w *Window) openChild(u string) {
	w.childMu.Lock()
	defer w.childMu.Unlock()
	w.mu.Lock()
	c := w.child
	w.mu.Unlock()
	if c != nil && !c.Closed() {
		c.Navigate(u)
		c.Show()
		return
	}
	o := Options{
		Title:      w.opt.Title,
		URL:        u,
		DataDir:    w.udf,
		OnExternal: w.opt.OnExternal,
		DevTools:   w.opt.DevTools,
		child:      true,
		origin:     w.opt.origin,
	}
	c, err := Open(o)
	if err != nil {
		if f := w.opt.OnExternal; f != nil {
			f(u)
		}
		return
	}
	w.mu.Lock()
	closing := w.closing
	if !closing {
		w.child = c
	}
	w.mu.Unlock()
	if closing {
		c.Close()
	}
}

// resize (window thread) fits the page to the client area.
func (w *Window) resize() {
	if w.ctrl == 0 {
		return
	}
	var cr rect
	procGetClientRect.Call(w.hwnd.Load(), uintptr(unsafe.Pointer(&cr)))
	wv2.PutBounds(w.ctrl, wv2.Rect(cr))
}

// trackNormal (window thread) remembers the rectangle of the window when
// it is neither minimised nor maximised.
func (w *Window) trackNormal() {
	h := w.hwnd.Load()
	if ic, _, _ := procIsIconic.Call(h); ic != 0 {
		return
	}
	if z, _, _ := procIsZoomed.Call(h); z != 0 {
		return
	}
	var r rect
	if ok, _, _ := procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return
	}
	w.mu.Lock()
	w.normal = r.image()
	w.mu.Unlock()
}

// toFront (window thread) brings the window to the front and gives the
// keyboard to the page. When Windows refuses the foreground (another app
// is active), the window still comes on top.
func (w *Window) toFront() {
	h := w.hwnd.Load()
	procBringWindowToTop.Call(h)
	if ok, _, _ := procSetForeground.Call(h); ok == 0 {
		procSetWindowPos.Call(h, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
		procSetWindowPos.Call(h, hwndNoTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	}
	if w.ctrl != 0 {
		wv2.Call(w.ctrl, wv2.CtrlMoveFocus, wv2.MoveFocusProgrammatic)
	}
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

// destroy (window thread) closes WebView2 and the window; the message loop
// then ends.
func (w *Window) destroy() {
	w.teardown()
	if h := w.hwnd.Load(); h != 0 {
		if ok, _, _ := procIsWindow.Call(h); ok != 0 {
			procDestroyWindow.Call(h)
		}
	}
}

// post queues f for the window thread.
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
		f()
	}
}

// Show restores the window if minimised and brings it to the front (from
// the tray, or when Glass Forge is launched a second time).
func (w *Window) Show() {
	if w == nil || w.Closed() {
		return
	}
	w.post(func() {
		h := w.hwnd.Load()
		if ic, _, _ := procIsIconic.Call(h); ic != 0 {
			procShowWindow.Call(h, swRestore)
		} else {
			procShowWindow.Call(h, swShow)
		}
		w.toFront()
	})
}

// Navigate shows url in the window.
func (w *Window) Navigate(url string) {
	if w == nil || w.Closed() {
		return
	}
	w.post(func() {
		if w.view == 0 {
			return
		}
		if u, err := syscall.UTF16PtrFromString(url); err == nil {
			wv2.Call(w.view, wv2.ViewNavigate, uintptr(unsafe.Pointer(u)))
		}
	})
}

// Close closes the window (and the one the page opened) without calling
// OnClose, and waits for it to go. It may be called more than once.
func (w *Window) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	c := w.child
	w.closing = true
	w.mu.Unlock()
	c.Close()
	w.closeOnce.Do(func() {
		if w.Closed() {
			return
		}
		w.post(w.destroy)
		select {
		case <-w.done:
		case <-time.After(closeTimeout):
			log.Printf("appwin: window did not close within %v", closeTimeout)
		}
	})
}

// Closed reports whether the window is gone (closed by the user or by
// Close). A closed window cannot be shown again: call Open.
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

// Rect is the last normal rectangle of the window, to remember.
func (w *Window) Rect() image.Rectangle {
	if w == nil {
		return image.Rectangle{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.normal
}

func wndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	if message == wmGetMinMaxInfo {
		// Also sent during CreateWindowEx, before the window is known.
		mi := (*minMaxInfo)(wv2.Ptr(lParam))
		p := minTrack(windowDPI(hwnd), monitorWork(hwnd))
		mi.MinTrackSize = point{int32(p.X), int32(p.Y)}
		return 0
	}
	winMu.Lock()
	w := windows[hwnd]
	winMu.Unlock()
	if w == nil {
		r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
		return r
	}
	switch message {
	case wmCommand:
		w.runCommands()
		return 0
	case wmSize:
		if w.ctrl != 0 {
			if wParam == sizeMinimized {
				wv2.Call(w.ctrl, wv2.CtrlPutIsVisible, 0) // saves CPU while minimised
			} else {
				wv2.Call(w.ctrl, wv2.CtrlPutIsVisible, 1)
				w.resize()
			}
		}
		w.trackNormal()
		return 0
	case wmMove:
		if w.ctrl != 0 {
			// Keeps <select> drop-downs and other pop-ups in place.
			wv2.Call(w.ctrl, wv2.CtrlNotifyParentMoved)
		}
		w.trackNormal()
		return 0
	case wmSetFocus:
		if w.ctrl != 0 {
			wv2.Call(w.ctrl, wv2.CtrlMoveFocus, wv2.MoveFocusProgrammatic)
		}
		return 0
	case wmDpiChanged:
		// Per-monitor DPI: take the size Windows suggests for the new
		// monitor; WebView2 rescales the page itself.
		r := (*rect)(wv2.Ptr(lParam))
		procSetWindowPos.Call(hwnd, 0, uintptr(r.Left), uintptr(r.Top),
			uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), swpNoZOrder|swpNoActivate)
		return 0
	case wmClose:
		// Closed by the user (close button, Alt+F4): the app keeps running.
		r := w.Rect()
		w.destroy()
		if f := w.opt.OnClose; f != nil && !w.abandoned.Load() {
			go f(r)
		}
		return 0
	case wmDestroy:
		w.teardown()
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}
