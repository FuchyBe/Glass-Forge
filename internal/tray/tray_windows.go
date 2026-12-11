package tray

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	user32  = syscall.NewLazyDLL("user32.dll")
	shell32 = syscall.NewLazyDLL("shell32.dll")
	kernel  = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procGetMessage       = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procPostMessage      = user32.NewProc("PostMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procRegisterWinMsg   = user32.NewProc("RegisterWindowMessageW")
	procChangeMsgFilter  = user32.NewProc("ChangeWindowMessageFilterEx")
	procLoadIcon         = user32.NewProc("LoadIconW")
	procLoadImage        = user32.NewProc("LoadImageW")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenu       = user32.NewProc("AppendMenuW")
	procSetMenuDefault   = user32.NewProc("SetMenuDefaultItem")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procSetForeground    = user32.NewProc("SetForegroundWindow")
	procSetTimer         = user32.NewProc("SetTimer")
	procKillTimer        = user32.NewProc("KillTimer")
	procShellNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandle  = kernel.NewProc("GetModuleHandleW")
)

const (
	wmNull          = 0x0000
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmContextMenu   = 0x007B
	wmTimer         = 0x0113
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmApp           = 0x8000
	wmTrayCallback  = wmApp + 1

	nimAdd    = 0
	nimModify = 1
	nimDelete = 2

	nifMessage = 0x1
	nifIcon    = 0x2
	nifTip     = 0x4

	mfString    = 0x0
	mfSeparator = 0x800

	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100
	tpmNoNotify    = 0x0080

	wsExToolWindow = 0x00000080
	wsPopup        = 0x80000000

	imageIcon      = 1
	smCxSmIcon     = 49
	smCySmIcon     = 50
	idiApplication = 32512
	msgfltAllow    = 1

	errClassExists = 1410

	cmdOpen = 1
	cmdQuit = 2

	retryTimer = 1
	retryEvery = 2000 // ms between attempts to add the icon
	retryMax   = 60   // two minutes: Explorer may start after us at logon
)

// notifyIconData is NOTIFYICONDATAW (Vista and later), 976 bytes on 64-bit.
type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	TimeoutVersion  uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUIDItem        [16]byte
	BalloonIcon     uintptr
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

// icon is one notification-area icon and its hidden window.
type icon struct {
	wnd     uintptr
	nid     notifyIconData
	added   bool
	retries int
	onOpen  func()
	onQuit  func()
}

var (
	regOnce    sync.Once
	regErr     error
	className  = syscall.StringToUTF16Ptr("GlassForgeTray")
	labelOpen  = syscall.StringToUTF16Ptr("Open Glass Forge")
	labelQuit  = syscall.StringToUTF16Ptr("Quit")
	wndProcPtr uintptr
	msgCreated uintptr // "TaskbarCreated", sent when Explorer (re)starts

	mu    sync.Mutex
	icons = map[uintptr]*icon{}
)

func register() error {
	regOnce.Do(func() {
		wndProcPtr = syscall.NewCallback(wndProc)
		msgCreated, _, _ = procRegisterWinMsg.Call(uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("TaskbarCreated"))))
		inst, _, _ := procGetModuleHandle.Call(0)
		wc := wndClassEx{WndProc: wndProcPtr, Instance: inst, ClassName: className}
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
func loadIcon() uintptr {
	inst, _, _ := procGetModuleHandle.Call(0)
	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	for _, name := range []uintptr{uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("APP"))), 1} {
		if h, _, _ := procLoadImage.Call(inst, name, imageIcon, cx, cy, 0); h != 0 {
			return h
		}
	}
	h, _, _ := procLoadIcon.Call(0, idiApplication)
	return h
}

// Start adds the icon on a thread of its own and returns at once. onOpen runs
// on a double-click and on "Open Glass Forge", onQuit on "Quit"; both run in
// a new goroutine. stop removes the icon and ends the thread; it may be
// called more than once.
func Start(tip string, onOpen, onQuit func()) (stop func(), err error) {
	ready := make(chan error, 1)
	done := make(chan struct{})
	var wnd uintptr
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		if err := register(); err != nil {
			ready <- err
			return
		}
		inst, _, _ := procGetModuleHandle.Call(0)
		// A hidden top-level tool window (not message-only: those never
		// receive the TaskbarCreated broadcast).
		h, _, e := procCreateWindowEx.Call(wsExToolWindow, uintptr(unsafe.Pointer(className)), 0, wsPopup,
			0, 0, 0, 0, 0, 0, inst, 0)
		if h == 0 {
			ready <- fmt.Errorf("CreateWindowExW: %v", e)
			return
		}
		// Let TaskbarCreated through if Glass Forge runs elevated.
		if procChangeMsgFilter.Find() == nil {
			procChangeMsgFilter.Call(h, msgCreated, msgfltAllow, 0)
		}
		ic := &icon{wnd: h, onOpen: onOpen, onQuit: onQuit}
		ic.nid.Size = uint32(unsafe.Sizeof(ic.nid))
		ic.nid.Wnd = h
		ic.nid.ID = 1
		ic.nid.Flags = nifMessage | nifIcon | nifTip
		ic.nid.CallbackMessage = wmTrayCallback
		ic.nid.Icon = loadIcon()
		copy(ic.nid.Tip[:], clip(utf16.Encode([]rune(tip))))
		mu.Lock()
		icons[h] = ic
		mu.Unlock()
		// Explorer may not be ready yet (start with Windows): retry on a
		// timer and on TaskbarCreated rather than failing.
		if !ic.add() {
			procSetTimer.Call(h, retryTimer, retryEvery, 0)
		}
		wnd = h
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
		mu.Lock()
		delete(icons, h)
		mu.Unlock()
	}()
	if err := <-ready; err != nil {
		return func() {}, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			procPostMessage.Call(wnd, wmClose, 0, 0)
			<-done
		})
	}, nil
}

func (ic *icon) add() bool {
	r, _, _ := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&ic.nid)))
	if r == 0 {
		// Already there (TaskbarCreated after a failed delete): update it.
		r, _, _ = procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&ic.nid)))
	}
	ic.added = r != 0
	return ic.added
}

func (ic *icon) menu() {
	m, _, _ := procCreatePopupMenu.Call()
	if m == 0 {
		return
	}
	defer procDestroyMenu.Call(m)
	procAppendMenu.Call(m, mfString, cmdOpen, uintptr(unsafe.Pointer(labelOpen)))
	procAppendMenu.Call(m, mfSeparator, 0, 0)
	procAppendMenu.Call(m, mfString, cmdQuit, uintptr(unsafe.Pointer(labelQuit)))
	procSetMenuDefault.Call(m, cmdOpen, 0)
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// Documented requirement: without it the menu does not close when the
	// user clicks elsewhere.
	procSetForeground.Call(ic.wnd)
	cmd, _, _ := procTrackPopupMenu.Call(m, tpmRightButton|tpmReturnCmd|tpmNoNotify,
		uintptr(pt.X), uintptr(pt.Y), 0, ic.wnd, 0)
	procPostMessage.Call(ic.wnd, wmNull, 0, 0)
	switch cmd {
	case cmdOpen:
		ic.fire(ic.onOpen)
	case cmdQuit:
		ic.fire(ic.onQuit)
	}
}

func (ic *icon) fire(f func()) {
	if f != nil {
		go f()
	}
}

func wndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	mu.Lock()
	ic := icons[hwnd]
	mu.Unlock()
	if ic == nil {
		r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
		return r
	}
	switch {
	case message == wmTrayCallback:
		switch lParam & 0xFFFF {
		case wmLButtonDblClk:
			ic.fire(ic.onOpen)
		case wmRButtonUp, wmContextMenu:
			ic.menu()
		}
		return 0
	case message == msgCreated && msgCreated != 0:
		ic.add()
		return 0
	case message == wmTimer && wParam == retryTimer:
		ic.retries++
		if ic.add() || ic.retries >= retryMax {
			procKillTimer.Call(hwnd, retryTimer)
		}
		return 0
	case message == wmClose:
		procKillTimer.Call(hwnd, retryTimer)
		// Always delete: an add reported as failed may still have worked.
		procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&ic.nid)))
		ic.added = false
		procDestroyWindow.Call(hwnd)
		return 0
	case message == wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

const (
	nifInfo  = 0x10
	niifInfo = 0x1
)

// Notify shows a Windows notification from the icon near the clock (title
// and text, clipped). Nothing happens when the icon is not shown.
func Notify(title, text string) {
	mu.Lock()
	defer mu.Unlock()
	for _, ic := range icons {
		if !ic.added {
			continue
		}
		n := ic.nid // copy: only the balloon changes
		n.Flags = nifInfo
		n.InfoFlags = niifInfo
		t := utf16.Encode([]rune(title))
		if len(t) > len(n.InfoTitle)-1 {
			t = t[:len(n.InfoTitle)-1]
		}
		copy(n.InfoTitle[:], t)
		b := utf16.Encode([]rune(text))
		if len(b) > len(n.Info)-1 {
			b = b[:len(n.Info)-1]
		}
		copy(n.Info[:], b)
		procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&n)))
	}
}
