package overlay

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	kernel = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procGetMessage       = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procPostMessage      = user32.NewProc("PostMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procShowWindow       = user32.NewProc("ShowWindow")
	procSetWindowPos     = user32.NewProc("SetWindowPos")
	procInvalidateRect   = user32.NewProc("InvalidateRect")
	procBeginPaint       = user32.NewProc("BeginPaint")
	procEndPaint         = user32.NewProc("EndPaint")
	procGetClientRect    = user32.NewProc("GetClientRect")
	procLoadCursor       = user32.NewProc("LoadCursorW")
	procSetTimer         = user32.NewProc("SetTimer")
	procKillTimer        = user32.NewProc("KillTimer")
	procEnumMonitors     = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfo   = user32.NewProc("GetMonitorInfoW")
	procSetDpiContext    = user32.NewProc("SetProcessDpiAwarenessContext")
	procCreateCompatDC   = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC         = gdi32.NewProc("DeleteDC")
	procCreateDIBSection = gdi32.NewProc("CreateDIBSection")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procBitBlt           = gdi32.NewProc("BitBlt")
	procStretchBlt       = gdi32.NewProc("StretchBlt")
	procSetStretchMode   = gdi32.NewProc("SetStretchBltMode")
	procGdiFlush         = gdi32.NewProc("GdiFlush")
	procGetModuleHandle  = kernel.NewProc("GetModuleHandleW")
)

const (
	wmDestroy       = 0x0002
	wmPaint         = 0x000F
	wmClose         = 0x0010
	wmEraseBkgnd    = 0x0014
	wmMouseActivate = 0x0021
	wmTimer         = 0x0113
	wmDpiChanged    = 0x02E0
	wmApp           = 0x8000
	wmFrame         = wmApp + 1 // a new frame waits in pending
	wmMove          = wmApp + 2 // apply w.rect
	wmVisible       = wmApp + 3 // apply w.visible

	maNoActivate = 3

	wsPopup         = 0x80000000
	wsExTopmost     = 0x00000008
	wsExToolWindow  = 0x00000080
	wsExNoActivate  = 0x08000000
	swHide          = 0
	swShowNoActivat = 4

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoActivate   = 0x0010
	swpNoOwnerZOrd  = 0x0200
	hwndTopmost     = ^uintptr(0) // (HWND)-1
	idcArrow        = 32512
	errClassExists  = 1410
	srcCopy         = 0x00CC0020
	colorOnColor    = 3
	dibRGBColors    = 0
	biRGB           = 0
	monitorPrimary  = 1
	topmostTimer    = 1
	topmostEvery    = 1000        // ms: BMS may put its own window topmost
	dpiPerMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (HANDLE)-4
)

type rect struct{ Left, Top, Right, Bottom int32 }

type point struct{ X, Y int32 }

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

// paintStruct is PAINTSTRUCT, 72 bytes on 64-bit.
type paintStruct struct {
	Hdc       uintptr
	Erase     int32
	Paint     rect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

// bitmapInfoHeader is BITMAPINFOHEADER, 40 bytes.
type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// bitmapInfo is BITMAPINFO with its one-entry colour table.
type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

// monitorInfoEx is MONITORINFOEXW, 104 bytes.
type monitorInfoEx struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
	Device  [32]uint16
}

// EnableDPI makes the process per-monitor DPI aware (v2) so that window
// rectangles and Monitors are real pixels. Call it once, early in main,
// before any window exists. It fails silently on Windows older than 10
// (1703) or when the manifest already chose a mode.
func EnableDPI() {
	if procSetDpiContext.Find() == nil {
		procSetDpiContext.Call(dpiPerMonitorV2)
	}
}

// Monitors lists the displays of the virtual desktop.
func Monitors() []Monitor {
	if procEnumMonitors.Find() != nil {
		return nil
	}
	enumOnce.Do(func() { enumCB = syscall.NewCallback(monitorProc) })
	enumMu.Lock()
	defer enumMu.Unlock()
	enumBuf = nil
	procEnumMonitors.Call(0, 0, enumCB, 0)
	out := enumBuf
	enumBuf = nil
	return out
}

var (
	enumOnce sync.Once
	enumCB   uintptr
	enumMu   sync.Mutex
	enumBuf  []Monitor
)

func monitorProc(hmon, hdc, rc, lparam uintptr) uintptr {
	var mi monitorInfoEx
	mi.Size = uint32(unsafe.Sizeof(mi))
	if r, _, _ := procGetMonitorInfo.Call(hmon, uintptr(unsafe.Pointer(&mi))); r != 0 {
		enumBuf = append(enumBuf, Monitor{
			Name:    syscall.UTF16ToString(mi.Device[:]),
			Rect:    mi.Monitor.image(),
			Work:    mi.Work.image(),
			Primary: mi.Flags&monitorPrimary != 0,
		})
	}
	return 1 // continue
}

func (r rect) image() image.Rectangle {
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
}

// Window is one overlay window. Its methods may be called from any
// goroutine; a nil or closed Window ignores them.
type Window struct {
	hwnd uintptr
	done chan struct{}
	once sync.Once

	showMu sync.Mutex // serialises Show callers
	back   []byte     // Show scales into it, then swaps it with pending

	mu      sync.Mutex
	rect    image.Rectangle
	visible bool
	closed  bool
	pending []byte // latest frame, BGRA top-down, pw × ph
	pw, ph  int
	dirty   bool

	posted atomic.Bool // a wmFrame is on its way: later frames just replace pending

	// Owned by the window thread.
	memDC  uintptr
	dib    uintptr
	oldBmp uintptr
	bits   []byte
	bw, bh int
}

var (
	regOnce    sync.Once
	regErr     error
	className  = syscall.StringToUTF16Ptr("GlassForgeOverlay")
	wndProcPtr uintptr

	winMu   sync.Mutex
	windows = map[uintptr]*Window{}
)

func register() error {
	regOnce.Do(func() {
		wndProcPtr = syscall.NewCallback(wndProc)
		inst, _, _ := procGetModuleHandle.Call(0)
		cur, _, _ := procLoadCursor.Call(0, idcArrow)
		wc := wndClassEx{WndProc: wndProcPtr, Instance: inst, Cursor: cur, ClassName: className}
		wc.Size = uint32(unsafe.Sizeof(wc))
		if r, _, e := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			if en, ok := e.(syscall.Errno); !ok || en != errClassExists {
				regErr = fmt.Errorf("RegisterClassExW: %v", e)
			}
		}
	})
	return regErr
}

// New opens a visible, black overlay window over rect (virtual-desktop
// pixels), always on top and never activated, without a taskbar button.
func New(title string, r image.Rectangle) (*Window, error) {
	r = fit(r)
	if r.Empty() {
		return nil, errors.New("overlay: empty rectangle")
	}
	t, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		t = syscall.StringToUTF16Ptr("Glass Forge")
	}
	w := &Window{rect: r, visible: true, done: make(chan struct{})}
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(w.done)
		if err := register(); err != nil {
			ready <- err
			return
		}
		inst, _, _ := procGetModuleHandle.Call(0)
		// No WS_VISIBLE: ShowWindow(SW_SHOWNOACTIVATE) below shows it
		// without ever activating it.
		h, _, e := procCreateWindowEx.Call(wsExNoActivate|wsExTopmost|wsExToolWindow,
			uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(t)), wsPopup,
			uintptr(int32(r.Min.X)), uintptr(int32(r.Min.Y)), uintptr(r.Dx()), uintptr(r.Dy()),
			0, 0, inst, 0)
		if h == 0 {
			ready <- fmt.Errorf("CreateWindowExW: %v", e)
			return
		}
		w.hwnd = h
		if err := w.resizeDIB(r.Dx(), r.Dy()); err != nil {
			procDestroyWindow.Call(h)
			ready <- err
			return
		}
		winMu.Lock()
		windows[h] = w
		winMu.Unlock()
		procShowWindow.Call(h, swShowNoActivat)
		procSetTimer.Call(h, topmostTimer, topmostEvery, 0)
		ready <- nil

		var m msg
		for {
			r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
		winMu.Lock()
		delete(windows, h)
		winMu.Unlock()
	}()
	if err := <-ready; err != nil {
		return nil, err
	}
	return w, nil
}

// Show copies img, scaled to the window size if needed, and presents it.
// Only the latest frame counts: frames sent faster than the screen draws
// them are dropped. img may be reused as soon as Show returns.
func (w *Window) Show(img *image.RGBA) {
	if w == nil || img == nil {
		return
	}
	w.showMu.Lock()
	w.mu.Lock()
	closed, tw, th := w.closed, w.rect.Dx(), w.rect.Dy()
	w.mu.Unlock()
	if closed {
		w.showMu.Unlock()
		return
	}
	if n := tw * th * 4; cap(w.back) < n {
		w.back = make([]byte, n)
	} else {
		w.back = w.back[:n]
	}
	scaleBGRA(w.back, tw, th, img)
	w.mu.Lock()
	w.back, w.pending = w.pending, w.back
	w.pw, w.ph, w.dirty = tw, th, true
	w.mu.Unlock()
	w.showMu.Unlock()
	if w.posted.CompareAndSwap(false, true) {
		if r, _, _ := procPostMessage.Call(w.hwnd, wmFrame, 0, 0); r == 0 {
			w.posted.Store(false)
		}
	}
}

// Move places the window over r (virtual-desktop pixels). The next frame
// is scaled to the new size; until then the last one is stretched.
func (w *Window) Move(r image.Rectangle) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.rect = fit(r)
	w.mu.Unlock()
	procPostMessage.Call(w.hwnd, wmMove, 0, 0)
}

// SetVisible shows or hides the window, never activating it.
func (w *Window) SetVisible(on bool) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.visible = on
	w.mu.Unlock()
	procPostMessage.Call(w.hwnd, wmVisible, 0, 0)
}

// Close destroys the window and waits for its thread to end. It may be
// called more than once.
func (w *Window) Close() {
	if w == nil {
		return
	}
	w.once.Do(func() {
		w.mu.Lock()
		w.closed = true
		w.mu.Unlock()
		procPostMessage.Call(w.hwnd, wmClose, 0, 0)
		<-w.done
	})
}

// resizeDIB (window thread) replaces the DIB section with a black one of
// width × height pixels.
func (w *Window) resizeDIB(width, height int) error {
	if w.memDC == 0 {
		dc, _, e := procCreateCompatDC.Call(0)
		if dc == 0 {
			return fmt.Errorf("CreateCompatibleDC: %v", e)
		}
		w.memDC = dc
	}
	bi := bitmapInfo{Header: bitmapInfoHeader{
		Width: int32(width), Height: -int32(height), // negative: top-down
		Planes: 1, BitCount: 32, Compression: biRGB,
	}}
	bi.Header.Size = uint32(unsafe.Sizeof(bi.Header))
	var bits unsafe.Pointer
	h, _, e := procCreateDIBSection.Call(w.memDC, uintptr(unsafe.Pointer(&bi)), dibRGBColors,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if h == 0 || bits == nil {
		return fmt.Errorf("CreateDIBSection %d×%d: %v", width, height, e)
	}
	old, _, _ := procSelectObject.Call(w.memDC, h)
	if w.dib != 0 {
		procDeleteObject.Call(w.dib) // old is the previous DIB
	} else {
		w.oldBmp = old
	}
	w.dib = h
	w.bits = unsafe.Slice((*byte)(bits), width*height*4)
	w.bw, w.bh = width, height
	return nil
}

// freeDIB (window thread) releases the GDI objects.
func (w *Window) freeDIB() {
	if w.memDC != 0 {
		if w.oldBmp != 0 {
			procSelectObject.Call(w.memDC, w.oldBmp)
		}
		if w.dib != 0 {
			procDeleteObject.Call(w.dib)
		}
		procDeleteDC.Call(w.memDC)
	}
	w.memDC, w.dib, w.oldBmp, w.bits = 0, 0, 0, nil
}

// takeFrame (window thread) copies the pending frame into the DIB.
func (w *Window) takeFrame() {
	w.posted.Store(false) // before reading: a later Show posts again
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.dirty {
		return
	}
	w.dirty = false
	if w.pw != w.bw || w.ph != w.bh {
		if w.resizeDIB(w.pw, w.ph) != nil {
			return
		}
	}
	procGdiFlush.Call() // documented: finish GDI work before touching the bits
	copy(w.bits, w.pending[:w.pw*w.ph*4])
	procInvalidateRect.Call(w.hwnd, 0, 0)
}

func (w *Window) paint() {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(w.hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procEndPaint.Call(w.hwnd, uintptr(unsafe.Pointer(&ps)))
	if w.memDC == 0 {
		return
	}
	var cr rect
	procGetClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&cr)))
	cw, ch := int(cr.Right-cr.Left), int(cr.Bottom-cr.Top)
	if cw == w.bw && ch == w.bh {
		procBitBlt.Call(hdc, 0, 0, uintptr(cw), uintptr(ch), w.memDC, 0, 0, srcCopy)
		return
	}
	// Between a Move and the next frame.
	procSetStretchMode.Call(hdc, colorOnColor)
	procStretchBlt.Call(hdc, 0, 0, uintptr(cw), uintptr(ch), w.memDC, 0, 0, uintptr(w.bw), uintptr(w.bh), srcCopy)
}

func wndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	winMu.Lock()
	w := windows[hwnd]
	winMu.Unlock()
	if w == nil {
		r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
		return r
	}
	switch message {
	case wmMouseActivate:
		// A click (or touch) on the overlay must not take the focus
		// from BMS.
		return maNoActivate
	case wmEraseBkgnd:
		return 1 // the whole client area is painted
	case wmPaint:
		w.paint()
		return 0
	case wmFrame:
		w.takeFrame()
		return 0
	case wmMove:
		w.mu.Lock()
		r := w.rect
		w.mu.Unlock()
		procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(int32(r.Min.X)), uintptr(int32(r.Min.Y)),
			uintptr(r.Dx()), uintptr(r.Dy()), swpNoActivate|swpNoOwnerZOrd)
		procInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmVisible:
		w.mu.Lock()
		on := w.visible
		w.mu.Unlock()
		if on {
			procShowWindow.Call(hwnd, swShowNoActivat)
		} else {
			procShowWindow.Call(hwnd, swHide)
		}
		return 0
	case wmTimer:
		if wParam == topmostTimer {
			procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0,
				swpNoMove|swpNoSize|swpNoActivate|swpNoOwnerZOrd)
			return 0
		}
	case wmDpiChanged:
		// Rectangles are physical pixels: keep the size we were given
		// instead of the one Windows suggests.
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procKillTimer.Call(hwnd, topmostTimer)
		w.freeDIB()
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}
