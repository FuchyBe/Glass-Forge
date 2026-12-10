//go:build windows

package hwinput

// Windows source: Raw Input on a message-only window, HID reports decoded
// with hid.dll. Registration uses RIDEV_INPUTSINK (inputs received in the
// background) and RIDEV_DEVNOTIFY (hot plug), never RIDEV_NOLEGACY nor any
// exclusive mode: Falcon BMS (DirectInput), Helios and the rest keep
// receiving their inputs. Keyboards are registered the same way (never
// RIDEV_NOLEGACY, RIDEV_NOHOTKEYS nor RIDEV_CAPTUREMOUSE): every program keeps
// its keystrokes, Glass Forge only watches them.
//
// Threading: everything touching the window, Raw Input and the per-device
// decoding state runs on one goroutine locked to its OS thread. The device
// table is shared with Devices/State under s.mu.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modHID      = syscall.NewLazyDLL("hid.dll")

	procRegisterClassExW        = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW         = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow           = modUser32.NewProc("DestroyWindow")
	procDefWindowProcW          = modUser32.NewProc("DefWindowProcW")
	procGetMessageW             = modUser32.NewProc("GetMessageW")
	procDispatchMessageW        = modUser32.NewProc("DispatchMessageW")
	procPostMessageW            = modUser32.NewProc("PostMessageW")
	procPostQuitMessage         = modUser32.NewProc("PostQuitMessage")
	procRegisterRawInputDevices = modUser32.NewProc("RegisterRawInputDevices")
	procGetRawInputDeviceList   = modUser32.NewProc("GetRawInputDeviceList")
	procGetRawInputDeviceInfoW  = modUser32.NewProc("GetRawInputDeviceInfoW")
	procGetRawInputData         = modUser32.NewProc("GetRawInputData")
	procGetAsyncKeyState        = modUser32.NewProc("GetAsyncKeyState")
	procMapVirtualKeyW          = modUser32.NewProc("MapVirtualKeyW")
	procGetModuleHandleW        = modKernel32.NewProc("GetModuleHandleW")

	procHidPGetCaps               = modHID.NewProc("HidP_GetCaps")
	procHidPGetButtonCaps         = modHID.NewProc("HidP_GetButtonCaps")
	procHidPGetValueCaps          = modHID.NewProc("HidP_GetValueCaps")
	procHidPGetUsages             = modHID.NewProc("HidP_GetUsages")
	procHidPGetUsageValue         = modHID.NewProc("HidP_GetUsageValue")
	procHidPMaxUsageListLength    = modHID.NewProc("HidP_MaxUsageListLength")
	procHidDGetProductString      = modHID.NewProc("HidD_GetProductString")
	procHidDGetManufacturerString = modHID.NewProc("HidD_GetManufacturerString")
	procHidDGetSerialNumberString = modHID.NewProc("HidD_GetSerialNumberString")
)

const (
	wmDestroy           = 0x0002
	wmClose             = 0x0010
	wmInputDeviceChange = 0x00FE
	wmInput             = 0x00FF

	hwndMessage = ^uintptr(2) // HWND_MESSAGE = (HWND)-3

	ridevRemove     = 0x00000001
	ridevInputSink  = 0x00000100
	ridevDevNotify  = 0x00002000
	ridInput        = 0x10000003
	rimTypeKeyboard = 1
	rimTypeHID      = 2
	ridiPreparsed   = 0x20000005
	ridiDeviceName  = 0x20000007
	ridiDeviceInfo  = 0x2000000b
	gidcArrival     = 1
	gidcRemoval     = 2
	errInsuffBuffer = syscall.Errno(122)  // ERROR_INSUFFICIENT_BUFFER
	errClassExists  = syscall.Errno(1410) // ERROR_CLASS_ALREADY_EXISTS

	hidpStatusSuccess = 0x00110000
	hidpInput         = 0 // HIDP_REPORT_TYPE HidP_Input

	pageGenericDesktop = 0x01
	pageButton         = 0x09
	usageJoystick      = 0x04
	usageGamepad       = 0x05
	usageMultiAxis     = 0x08
	usageKeyboard      = 0x06
	usageX             = 0x30 // X..Wheel = 0x30..0x38: axes
	usageWheel         = 0x38
	usageHat           = 0x39

	vkShift         = 0x10
	vkControl       = 0x11
	vkMenu          = 0x12
	mapvkVKToVSCEx  = 4 // MapVirtualKey: VK -> scan code, 0xE0xx when extended
	rawKeyboardSize = 16
)

// ---- Win32 / HID structures (layouts checked below at compile time) ----

// RAWINPUTDEVICELIST: HANDLE hDevice; DWORD dwType. amd64: 16 bytes.
type rawInputDeviceList struct {
	hDevice uintptr
	dwType  uint32
}

// RAWINPUTDEVICE: USHORT usUsagePage; USHORT usUsage; DWORD dwFlags;
// HWND hwndTarget. amd64: 16 bytes (hwndTarget at 8).
type rawInputDevice struct {
	usagePage  uint16
	usage      uint16
	flags      uint32
	hwndTarget uintptr
}

// RAWINPUTHEADER: DWORD dwType; DWORD dwSize; HANDLE hDevice; WPARAM wParam.
// amd64: 24 bytes. In RAWINPUT the data union (alignment 4) follows at
// offset sizeof(RAWINPUTHEADER); RAWHID = DWORD dwSizeHid; DWORD dwCount;
// BYTE bRawData[dwSizeHid*dwCount].
type rawInputHeader struct {
	dwType  uint32
	dwSize  uint32
	hDevice uintptr
	wParam  uintptr
}

// RAWKEYBOARD: USHORT MakeCode; USHORT Flags; USHORT Reserved; USHORT VKey;
// UINT Message; ULONG ExtraInformation. 16 bytes on every arch, at offset
// sizeof(RAWINPUTHEADER) in RAWINPUT.
type rawKeyboard struct {
	MakeCode         uint16
	Flags            uint16
	Reserved         uint16
	VKey             uint16
	Message          uint32
	ExtraInformation uint32
}

// RID_DEVICE_INFO with the RID_DEVICE_INFO_HID member of the union:
// DWORD cbSize; DWORD dwType; { DWORD dwVendorId; DWORD dwProductId;
// DWORD dwVersionNumber; USHORT usUsagePage; USHORT usUsage; } — the union
// is 24 bytes (RID_DEVICE_INFO_KEYBOARD, 6 DWORDs), total 32 on every arch.
type ridDeviceInfoHID struct {
	cbSize    uint32
	dwType    uint32
	vendorID  uint32
	productID uint32
	version   uint32
	usagePage uint16
	usage     uint16
	_         [8]byte
}

// HIDP_CAPS: 5 USHORT, USHORT Reserved[17], 10 USHORT counts = 64 bytes.
type hidpCaps struct {
	Usage                     uint16
	UsagePage                 uint16
	InputReportByteLength     uint16
	OutputReportByteLength    uint16
	FeatureReportByteLength   uint16
	Reserved                  [17]uint16
	NumberLinkCollectionNodes uint16
	NumberInputButtonCaps     uint16
	NumberInputValueCaps      uint16
	NumberInputDataIndices    uint16
	NumberOutputButtonCaps    uint16
	NumberOutputValueCaps     uint16
	NumberOutputDataIndices   uint16
	NumberFeatureButtonCaps   uint16
	NumberFeatureValueCaps    uint16
	NumberFeatureDataIndices  uint16
}

// HIDP_BUTTON_CAPS, 72 bytes: ... ReportCount at 16, ULONG Reserved[9] at
// 20, then the Range/NotRange union at 56 (UsageMin = NotRange.Usage).
type hidpButtonCaps struct {
	UsagePage         uint16
	ReportID          uint8
	IsAlias           uint8
	BitField          uint16
	LinkCollection    uint16
	LinkUsage         uint16
	LinkUsagePage     uint16
	IsRange           uint8
	IsStringRange     uint8
	IsDesignatorRange uint8
	IsAbsolute        uint8
	ReportCount       uint16
	Reserved2         uint16
	Reserved          [9]uint32
	UsageMin          uint16 // NotRange.Usage
	UsageMax          uint16 // NotRange.Reserved1
	StringMin         uint16
	StringMax         uint16
	DesignatorMin     uint16
	DesignatorMax     uint16
	DataIndexMin      uint16
	DataIndexMax      uint16
}

// HIDP_VALUE_CAPS, 72 bytes: HasNull at 16, BitSize at 18, ReportCount at
// 20, USHORT Reserved2[5], ULONG UnitsExp at 32, Units, LONG LogicalMin at
// 40, LogicalMax, PhysicalMin, PhysicalMax, union at 56.
type hidpValueCaps struct {
	UsagePage         uint16
	ReportID          uint8
	IsAlias           uint8
	BitField          uint16
	LinkCollection    uint16
	LinkUsage         uint16
	LinkUsagePage     uint16
	IsRange           uint8
	IsStringRange     uint8
	IsDesignatorRange uint8
	IsAbsolute        uint8
	HasNull           uint8
	Reserved          uint8
	BitSize           uint16
	ReportCount       uint16
	Reserved2         [5]uint16
	UnitsExp          uint32
	Units             uint32
	LogicalMin        int32
	LogicalMax        int32
	PhysicalMin       int32
	PhysicalMax       int32
	UsageMin          uint16 // NotRange.Usage
	UsageMax          uint16 // NotRange.Reserved1
	StringMin         uint16
	StringMax         uint16
	DesignatorMin     uint16
	DesignatorMax     uint16
	DataIndexMin      uint16
	DataIndexMax      uint16
}

// WNDCLASSEXW. amd64: 80 bytes.
type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

// MSG (without the _MAC-only lPrivate). amd64: 48 bytes, time at 32.
type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
}

// Compile-time layout checks: a wrong size or offset makes the constant
// index non-zero (or overflow), which does not compile.
const ptrSize = unsafe.Sizeof(uintptr(0))

var (
	_ = [1]byte{}[unsafe.Sizeof(rawInputDeviceList{})-2*ptrSize]
	_ = [1]byte{}[unsafe.Sizeof(rawInputDevice{})-(8+ptrSize)]
	_ = [1]byte{}[unsafe.Sizeof(rawInputHeader{})-(8+2*ptrSize)]
	_ = [1]byte{}[unsafe.Sizeof(rawKeyboard{})-rawKeyboardSize]
	_ = [1]byte{}[unsafe.Offsetof(rawKeyboard{}.VKey)-6]
	_ = [1]byte{}[unsafe.Offsetof(rawKeyboard{}.ExtraInformation)-12]
	_ = [1]byte{}[unsafe.Sizeof(ridDeviceInfoHID{})-32]
	_ = [1]byte{}[unsafe.Sizeof(hidpCaps{})-64]
	_ = [1]byte{}[unsafe.Sizeof(hidpButtonCaps{})-72]
	_ = [1]byte{}[unsafe.Offsetof(hidpButtonCaps{}.ReportCount)-16]
	_ = [1]byte{}[unsafe.Offsetof(hidpButtonCaps{}.UsageMin)-56]
	_ = [1]byte{}[unsafe.Sizeof(hidpValueCaps{})-72]
	_ = [1]byte{}[unsafe.Offsetof(hidpValueCaps{}.BitSize)-18]
	_ = [1]byte{}[unsafe.Offsetof(hidpValueCaps{}.UnitsExp)-32]
	_ = [1]byte{}[unsafe.Offsetof(hidpValueCaps{}.LogicalMin)-40]
	_ = [1]byte{}[unsafe.Offsetof(hidpValueCaps{}.UsageMin)-56]
	_ = [1]byte{}[unsafe.Sizeof(wndClassExW{})-(16+8*ptrSize)]
	_ = [1]byte{}[unsafe.Offsetof(winMsg{}.time)-4*ptrSize]
)

// ---- source ----

type valueField struct {
	reportID uint8
	page     uint16
	usage    uint16
	link     uint16
	min, max int64
	bits     uint16
}

type hidLayout struct {
	buttons    int              // highest button usage
	buttonMask map[uint8][]bool // report ID → buttons carried by that report
	usesIDs    bool             // reports start with a report ID byte
	hats       []valueField     // in descriptor order
	axes       []valueField     // X, Y, Z, Rx, Ry, Rz, Slider, Dial, Wheel
	arrays     int              // value arrays skipped (not decoded)
	preparsed  []uint64         // RIDI_PREPARSEDDATA, 8-byte aligned
	usageBuf   []uint16         // HidP_GetUsages output
}

type rawDevice struct {
	dev      Device
	handle   uintptr
	layout   *hidLayout
	pressed  []bool // under rawSource.mu
	hatLast  []int  // window thread only
	axisLast []int  // window thread only
}

type rawSource struct {
	q          *eventQueue
	mu         sync.Mutex
	order      []*rawDevice
	byKey      map[string]*rawDevice // lower-cased path
	byHandle   map[uintptr]*rawDevice
	hwnd       uintptr
	threadDone chan struct{}
	closeOnce  sync.Once
	destroyed  bool        // window thread only
	buf        []uint64    // WM_INPUT buffer, window thread only
	keys       *keyTracker // under mu
	injected   *rawDevice  // keystrokes without a device, created on the first one
}

var (
	openMu   sync.Mutex
	isOpen   bool
	current  atomic.Pointer[rawSource] // for wndProc
	winClass = sync.OnceValues(registerWindowClass)
)

// Open starts reading the controllers. Only one source can be open at a time
// (Raw Input registrations are per process). The devices present at start
// are in Devices() when Open returns (no Connect event for them); devices
// plugged later emit Connect.
func Open() (Source, error) {
	for _, p := range []*syscall.LazyProc{procGetRawInputData, procHidPGetUsages, procGetModuleHandleW} {
		if err := p.Find(); err != nil {
			return nil, fmt.Errorf("input: %w", err)
		}
	}
	openMu.Lock()
	if isOpen {
		openMu.Unlock()
		return nil, errors.New("controller input is already open")
	}
	isOpen = true
	openMu.Unlock()

	s := &rawSource{
		q:          newEventQueue(EventBuffer),
		byKey:      map[string]*rawDevice{},
		byHandle:   map[uintptr]*rawDevice{},
		threadDone: make(chan struct{}),
		keys:       newKeyTracker(),
	}
	ready := make(chan error, 1)
	go s.run(ready)
	if err := <-ready; err != nil {
		<-s.threadDone
		return nil, err
	}
	return s, nil
}

func (s *rawSource) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func() {
		current.Store(nil)
		openMu.Lock()
		isOpen = false
		openMu.Unlock()
		s.q.close()
		close(s.threadDone)
	}()

	hwnd, err := createMessageWindow()
	if err != nil {
		ready <- err
		return
	}
	s.hwnd = hwnd
	current.Store(s)
	if err := registerRawInput(hwnd, ridevInputSink|ridevDevNotify); err != nil {
		procDestroyWindow.Call(hwnd)
		ready <- err
		return
	}
	if err := registerKeyboards(hwnd, ridevInputSink|ridevDevNotify); err != nil {
		log.Printf("input: keystrokes not read: %v", err) // controllers still work
	}
	s.enumerate()
	ready <- nil

	var m winMsg
	for {
		r, _, e := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(uint32(r)) == -1 {
			log.Printf("input: GetMessage failed: %v", e)
			break
		}
		if uint32(r) == 0 { // WM_QUIT
			break
		}
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	if !s.destroyed {
		s.shutdown()
	}
}

// shutdown runs on the window thread: unregister, destroy the window.
func (s *rawSource) shutdown() {
	if s.destroyed {
		return
	}
	s.destroyed = true
	if err := registerRawInput(0, ridevRemove); err != nil {
		log.Printf("input: %v", err)
	}
	if err := registerKeyboards(0, ridevRemove); err != nil {
		log.Printf("input: %v", err)
	}
	procDestroyWindow.Call(s.hwnd)
}

func registerWindowClass() (*uint16, error) {
	name, err := syscall.UTF16PtrFromString("GlassForgeHWInput")
	if err != nil {
		return nil, err
	}
	hinst, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassExW{
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     hinst,
		lpszClassName: name,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	r, _, e := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if r == 0 && e != errClassExists {
		return nil, fmt.Errorf("input: RegisterClassEx: %v", e)
	}
	return name, nil
}

func createMessageWindow() (uintptr, error) {
	class, err := winClass()
	if err != nil {
		return 0, err
	}
	hinst, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, e := procCreateWindowExW.Call(
		0,                              // dwExStyle
		uintptr(unsafe.Pointer(class)), // lpClassName
		0,                              // lpWindowName
		0,                              // dwStyle
		0, 0, 0, 0,                     // x, y, w, h
		hwndMessage, // message-only window
		0,           // hMenu
		hinst,       // hInstance
		0)           // lpParam
	if hwnd == 0 {
		return 0, fmt.Errorf("input: CreateWindowEx: %v", e)
	}
	return hwnd, nil
}

// registerRawInput registers (or with ridevRemove, hwnd 0, unregisters)
// joysticks, gamepads and multi-axis controllers.
func registerRawInput(hwnd uintptr, flags uint32) error {
	var rids [3]rawInputDevice
	for i, u := range []uint16{usageJoystick, usageGamepad, usageMultiAxis} {
		rids[i] = rawInputDevice{usagePage: pageGenericDesktop, usage: u, flags: flags, hwndTarget: hwnd}
	}
	r, _, e := procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&rids[0])), uintptr(len(rids)), unsafe.Sizeof(rids[0]))
	if int32(uint32(r)) == 0 {
		return fmt.Errorf("input: RegisterRawInputDevices(flags 0x%X): %v", flags, e)
	}
	return nil
}

// registerKeyboards registers (or with ridevRemove, hwnd 0, unregisters)
// the keyboards. Only INPUTSINK/DEVNOTIFY/REMOVE are ever passed: no
// NOLEGACY, NOHOTKEYS nor CAPTUREMOUSE, the keystrokes still reach BMS.
func registerKeyboards(hwnd uintptr, flags uint32) error {
	rid := rawInputDevice{usagePage: pageGenericDesktop, usage: usageKeyboard, flags: flags, hwndTarget: hwnd}
	r, _, e := procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&rid)), 1, unsafe.Sizeof(rid))
	if int32(uint32(r)) == 0 {
		return fmt.Errorf("input: RegisterRawInputDevices(keyboard, flags 0x%X): %v", flags, e)
	}
	return nil
}

func wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if s := current.Load(); s != nil && s.hwnd == hwnd {
		switch msg {
		case wmInput:
			s.safely(func() { s.onInput(lParam) })
			// DefWindowProc below lets the system clean up the input.
		case wmInputDeviceChange:
			s.safely(func() { s.onDeviceChange(wParam, lParam) })
			return 0
		case wmClose:
			s.shutdown()
			return 0
		case wmDestroy:
			procPostQuitMessage.Call(0)
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

// safely keeps a bug in the decoding from crashing the process (a panic
// cannot cross the Win32 callback).
func (s *rawSource) safely(f func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("input: internal error: %v", r)
		}
	}()
	f()
}

// ---- devices ----

func (s *rawSource) enumerate() {
	list, err := rawDeviceList()
	if err != nil {
		log.Printf("input: %v", err)
		return
	}
	n, k := 0, 0
	for _, d := range list {
		switch {
		case d.dwType == rimTypeHID && s.addDevice(d.hDevice, false) != nil:
			n++
		case d.dwType == rimTypeKeyboard && s.addDevice(d.hDevice, false) != nil:
			k++
		}
	}
	log.Printf("input: %d controller(s), %d keyboard(s) found", n, k)
}

func rawDeviceList() ([]rawInputDeviceList, error) {
	size := unsafe.Sizeof(rawInputDeviceList{})
	for try := 0; try < 5; try++ {
		var n uint32
		r, _, e := procGetRawInputDeviceList.Call(0, uintptr(unsafe.Pointer(&n)), size)
		if uint32(r) == 0xFFFFFFFF {
			return nil, fmt.Errorf("GetRawInputDeviceList: %v", e)
		}
		if n == 0 {
			return nil, nil
		}
		n += 4 // room for a device arriving meanwhile
		list := make([]rawInputDeviceList, n)
		r, _, e = procGetRawInputDeviceList.Call(uintptr(unsafe.Pointer(&list[0])), uintptr(unsafe.Pointer(&n)), size)
		if uint32(r) == 0xFFFFFFFF {
			if e == errInsuffBuffer {
				continue
			}
			return nil, fmt.Errorf("GetRawInputDeviceList: %v", e)
		}
		return list[:uint32(r)], nil
	}
	return nil, errors.New("GetRawInputDeviceList: device list keeps changing")
}

func deviceInfo(h uintptr) (ridDeviceInfoHID, bool) {
	var info ridDeviceInfoHID
	info.cbSize = uint32(unsafe.Sizeof(info))
	n := info.cbSize
	r, _, _ := procGetRawInputDeviceInfoW.Call(h, ridiDeviceInfo, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&n)))
	return info, int32(uint32(r)) > 0
}

func deviceName(h uintptr) (string, error) {
	var n uint32 // in characters for RIDI_DEVICENAME
	r, _, e := procGetRawInputDeviceInfoW.Call(h, ridiDeviceName, 0, uintptr(unsafe.Pointer(&n)))
	if uint32(r) != 0 || n == 0 {
		return "", fmt.Errorf("GetRawInputDeviceInfo(name): %v", e)
	}
	buf := make([]uint16, n+1)
	r, _, e = procGetRawInputDeviceInfoW.Call(h, ridiDeviceName, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if int32(uint32(r)) <= 0 {
		return "", fmt.Errorf("GetRawInputDeviceInfo(name): %v", e)
	}
	return syscall.UTF16ToString(buf), nil
}

func preparsedData(h uintptr) ([]uint64, error) {
	var n uint32 // in bytes
	r, _, e := procGetRawInputDeviceInfoW.Call(h, ridiPreparsed, 0, uintptr(unsafe.Pointer(&n)))
	if uint32(r) != 0 || n == 0 {
		return nil, fmt.Errorf("GetRawInputDeviceInfo(preparsed): %v", e)
	}
	buf := make([]uint64, (n+7)/8) // 8-byte aligned
	r, _, e = procGetRawInputDeviceInfoW.Call(h, ridiPreparsed, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if int32(uint32(r)) <= 0 {
		return nil, fmt.Errorf("GetRawInputDeviceInfo(preparsed): %v", e)
	}
	return buf, nil
}

// hidStrings opens the device without any access right (no read, no
// write: nothing is taken from other programs) only to read its strings.
// A string the board does not have is "".
func hidStrings(path string) (product, manufacturer, serial string) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	h, err := syscall.CreateFile(p, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return
	}
	defer syscall.CloseHandle(h)
	get := func(proc *syscall.LazyProc) string {
		var buf [256]uint16
		// Length in bytes, one character short so the string stays terminated.
		r, _, _ := proc.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf)-2)
		if byte(r) == 0 { // BOOLEAN FALSE
			return ""
		}
		return strings.TrimSpace(syscall.UTF16ToString(buf[:]))
	}
	return get(procHidDGetProductString), get(procHidDGetManufacturerString), get(procHidDGetSerialNumberString)
}

func hidOK(r uintptr) bool { return uint32(r) == hidpStatusSuccess }

// readLayout reads the input capabilities: buttons (page 0x09), hats (0x39)
// and axes (0x30..0x38) of page 0x01.
func readLayout(pp []uint64) (*hidLayout, error) {
	ppp := uintptr(unsafe.Pointer(&pp[0]))
	var caps hidpCaps
	if r, _, _ := procHidPGetCaps.Call(ppp, uintptr(unsafe.Pointer(&caps))); !hidOK(r) {
		return nil, fmt.Errorf("HidP_GetCaps: status 0x%08X", uint32(r))
	}
	l := &hidLayout{buttonMask: map[uint8][]bool{}, preparsed: pp}
	type span struct {
		report uint8
		lo, hi uint16
	}
	var spans []span
	if n := caps.NumberInputButtonCaps; n > 0 {
		bc := make([]hidpButtonCaps, n)
		r, _, _ := procHidPGetButtonCaps.Call(hidpInput, uintptr(unsafe.Pointer(&bc[0])), uintptr(unsafe.Pointer(&n)), ppp)
		if !hidOK(r) {
			return nil, fmt.Errorf("HidP_GetButtonCaps: status 0x%08X", uint32(r))
		}
		for _, c := range bc[:n] {
			if c.ReportID != 0 {
				l.usesIDs = true
			}
			if c.UsagePage != pageButton {
				continue
			}
			lo, hi := c.UsageMin, c.UsageMin
			if c.IsRange != 0 {
				hi = c.UsageMax
			}
			if lo == 0 {
				lo = 1 // usage 0 = "no button"
			}
			if hi < lo {
				continue
			}
			spans = append(spans, span{c.ReportID, lo, hi})
			l.buttons = max(l.buttons, int(hi))
		}
	}
	for _, sp := range spans {
		m := l.buttonMask[sp.report]
		if m == nil {
			m = make([]bool, l.buttons)
			l.buttonMask[sp.report] = m
		}
		for u := int(sp.lo); u <= int(sp.hi); u++ {
			m[u-1] = true
		}
	}
	if n := caps.NumberInputValueCaps; n > 0 {
		vc := make([]hidpValueCaps, n)
		r, _, _ := procHidPGetValueCaps.Call(hidpInput, uintptr(unsafe.Pointer(&vc[0])), uintptr(unsafe.Pointer(&n)), ppp)
		if !hidOK(r) {
			return nil, fmt.Errorf("HidP_GetValueCaps: status 0x%08X", uint32(r))
		}
		for _, c := range vc[:n] {
			if c.ReportID != 0 {
				l.usesIDs = true
			}
			if c.UsagePage != pageGenericDesktop {
				continue
			}
			lo, hi := c.UsageMin, c.UsageMin
			if c.IsRange != 0 {
				hi = c.UsageMax
			} else if c.ReportCount > 1 {
				// One usage over several fields: needs HidP_GetUsageValueArray.
				l.arrays++
				continue
			}
			lmin, lmax := logicalRange(c.LogicalMin, c.LogicalMax, c.BitSize)
			for u := int(lo); u <= int(hi); u++ {
				f := valueField{reportID: c.ReportID, page: c.UsagePage, usage: uint16(u), link: c.LinkCollection, min: lmin, max: lmax, bits: c.BitSize}
				switch {
				case u == usageHat:
					l.hats = append(l.hats, f)
				case u >= usageX && u <= usageWheel:
					l.axes = append(l.axes, f)
				}
			}
		}
	}
	// DirectInput order: X, Y, Z, Rx, Ry, Rz, sliders, dial, wheel.
	sort.SliceStable(l.axes, func(i, j int) bool { return l.axes[i].usage < l.axes[j].usage })
	if l.buttons > 0 {
		r, _, _ := procHidPMaxUsageListLength.Call(hidpInput, pageButton, ppp)
		l.usageBuf = make([]uint16, max(uint32(r), uint32(l.buttons)))
	}
	return l, nil
}

func isController(info ridDeviceInfoHID) bool {
	if info.dwType != rimTypeHID || info.usagePage != pageGenericDesktop {
		return false
	}
	return info.usage == usageJoystick || info.usage == usageGamepad || info.usage == usageMultiAxis
}

// addDevice registers a device handle (window thread). Returns nil when the
// handle is not a controller or cannot be read.
func (s *rawSource) addDevice(h uintptr, notify bool) *rawDevice {
	s.mu.Lock()
	if d := s.byHandle[h]; d != nil && d.dev.Connected {
		s.mu.Unlock()
		return d // already known (arrival sent for devices present at registration)
	}
	s.mu.Unlock()

	info, ok := deviceInfo(h)
	if ok && info.dwType == rimTypeKeyboard {
		return s.addKeyboard(h, notify)
	}
	if !ok || !isController(info) {
		return nil
	}
	path, err := deviceName(h)
	if err != nil {
		log.Printf("input: %v", err)
		return nil
	}
	pp, err := preparsedData(h)
	if err != nil {
		log.Printf("input: %s: %v", path, err)
		return nil
	}
	layout, err := readLayout(pp)
	if err != nil {
		log.Printf("input: %s: %v", path, err)
		return nil
	}
	product, manufacturer, serial := hidStrings(path)

	key := strings.ToLower(path)
	s.mu.Lock()
	d := s.byKey[key]
	if d == nil {
		d = &rawDevice{dev: Device{ID: path}} // a re-plugged device keeps its first ID
		s.byKey[key] = d
		s.order = append(s.order, d)
	} else if d.handle != 0 {
		delete(s.byHandle, d.handle) // stale handle, removal missed
	}
	d.handle = h
	d.layout = layout
	d.dev.Path = path
	d.dev.VID = uint16(info.vendorID)
	d.dev.PID = uint16(info.productID)
	d.dev.Product = product
	d.dev.Manufacturer = manufacturer
	d.dev.Serial = serial
	d.dev.Buttons = layout.buttons
	d.dev.Hats = len(layout.hats)
	d.dev.Axes = len(layout.axes)
	us := make([]uint16, len(layout.axes))
	for i, f := range layout.axes {
		us[i] = f.usage
	}
	d.dev.AxisSlots = DIAxisSlots(us)
	d.dev.Connected = true
	d.pressed = make([]bool, layout.buttons)
	s.byHandle[h] = d
	dev := d.dev
	s.mu.Unlock()

	d.hatLast = make([]int, len(layout.hats))
	for i := range d.hatLast {
		d.hatLast[i] = -1 // centred until a report says otherwise
	}
	d.axisLast = make([]int, len(layout.axes))
	for i := range d.axisLast {
		d.axisLast[i] = -1 // unknown: the first report is always emitted
	}

	name := dev.Product
	if name == "" {
		name = "(no product string)"
	}
	if dev.Manufacturer != "" {
		name += " [" + dev.Manufacturer + "]"
	}
	ser := "no serial"
	if dev.Serial != "" {
		ser = "serial " + dev.Serial
	}
	log.Printf("input: %s %04X:%04X, %s, %d buttons, %d hats, %d axes", name, dev.VID, dev.PID, ser, dev.Buttons, dev.Hats, dev.Axes)
	if layout.arrays > 0 {
		log.Printf("input: %s: %d value array(s) not decoded", name, layout.arrays)
	}
	if notify {
		s.q.push(Event{Time: time.Now(), DeviceID: dev.ID, Kind: Connect})
	}
	return d
}

func (s *rawSource) onDeviceChange(change, h uintptr) {
	switch change {
	case gidcArrival:
		s.addDevice(h, true)
	case gidcRemoval:
		s.mu.Lock()
		d := s.byHandle[h]
		if d == nil || !d.dev.Connected {
			s.mu.Unlock()
			return
		}
		delete(s.byHandle, h)
		d.handle = 0
		d.dev.Connected = false
		for i := range d.pressed {
			d.pressed[i] = false
		}
		if d.dev.Keyboard {
			s.keys.reset(d.dev.ID) // its keys and modifiers are up
		}
		dev := d.dev
		s.mu.Unlock()
		log.Printf("input: %s %04X:%04X disconnected", dev.Product, dev.VID, dev.PID)
		s.q.push(Event{Time: time.Now(), DeviceID: dev.ID, Kind: Disconnect})
	}
}

// ---- reports ----

func (s *rawSource) onInput(hRaw uintptr) {
	hdrSize := unsafe.Sizeof(rawInputHeader{})
	var size uint32
	r, _, _ := procGetRawInputData.Call(hRaw, ridInput, 0, uintptr(unsafe.Pointer(&size)), hdrSize)
	if uint32(r) != 0 || size == 0 {
		return
	}
	if need := int(size+7) / 8; len(s.buf) < need {
		s.buf = make([]uint64, need)
	}
	r, _, _ = procGetRawInputData.Call(hRaw, ridInput, uintptr(unsafe.Pointer(&s.buf[0])), uintptr(unsafe.Pointer(&size)), hdrSize)
	if int32(uint32(r)) <= 0 {
		return
	}
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&s.buf[0])), len(s.buf)*8)[:uint32(r)]
	hdr := (*rawInputHeader)(unsafe.Pointer(&s.buf[0]))
	if hdr.dwType == rimTypeKeyboard {
		if uintptr(len(buf)) >= hdrSize+rawKeyboardSize {
			s.onKey(hdr.hDevice, (*rawKeyboard)(unsafe.Pointer(&buf[hdrSize])))
		}
		return
	}
	if hdr.dwType != rimTypeHID || uintptr(len(buf)) < hdrSize+8 {
		return
	}
	sizeHid := int(binary.LittleEndian.Uint32(buf[hdrSize:]))
	count := int(binary.LittleEndian.Uint32(buf[hdrSize+4:]))
	data := buf[hdrSize+8:]
	if sizeHid <= 0 || count <= 0 {
		return
	}
	if count*sizeHid > len(data) {
		count = len(data) / sizeHid
	}

	s.mu.Lock()
	d := s.byHandle[hdr.hDevice]
	s.mu.Unlock()
	if d == nil {
		if d = s.addDevice(hdr.hDevice, true); d == nil {
			return
		}
	}
	for i := 0; i < count; i++ {
		s.decodeReport(d, data[i*sizeHid:(i+1)*sizeHid])
	}
}

func (s *rawSource) decodeReport(d *rawDevice, rep []byte) {
	l := d.layout
	if len(rep) == 0 || l == nil {
		return
	}
	var reportID uint8
	if l.usesIDs {
		reportID = rep[0]
	}
	pp := uintptr(unsafe.Pointer(&l.preparsed[0]))
	now := time.Now()
	id := d.dev.ID // ID never changes once set

	if mask, ok := l.buttonMask[reportID]; ok && len(l.usageBuf) > 0 {
		n := uint32(len(l.usageBuf))
		r, _, _ := procHidPGetUsages.Call(hidpInput, pageButton, 0,
			uintptr(unsafe.Pointer(&l.usageBuf[0])), uintptr(unsafe.Pointer(&n)),
			pp, uintptr(unsafe.Pointer(&rep[0])), uintptr(len(rep)))
		if hidOK(r) {
			s.mu.Lock()
			changes := applyButtonUsages(d.pressed, l.usageBuf[:min(n, uint32(len(l.usageBuf)))], mask)
			s.mu.Unlock()
			for _, c := range changes {
				v := 0
				if c.Pressed {
					v = 1
				}
				s.q.push(Event{Time: now, DeviceID: id, Kind: Button, Index: c.Index, Value: v})
			}
		}
	}
	for i, f := range l.hats {
		if f.reportID != reportID {
			continue
		}
		raw, ok := usageValue(f, pp, rep)
		if !ok {
			continue
		}
		a := HatAngle(rawToLogical(raw, f.min, f.bits), f.min, f.max)
		if a != d.hatLast[i] {
			d.hatLast[i] = a
			s.q.push(Event{Time: now, DeviceID: id, Kind: Hat, Index: i, Value: a})
		}
	}
	for i, f := range l.axes {
		if f.reportID != reportID {
			continue
		}
		raw, ok := usageValue(f, pp, rep)
		if !ok {
			continue
		}
		v := ScaleAxis(rawToLogical(raw, f.min, f.bits), f.min, f.max)
		if axisMoved(d.axisLast[i], v) {
			d.axisLast[i] = v
			s.q.push(Event{Time: now, DeviceID: id, Kind: Axis, Index: i, Value: v})
		}
	}
}

func usageValue(f valueField, pp uintptr, rep []byte) (uint32, bool) {
	var v uint32
	r, _, _ := procHidPGetUsageValue.Call(hidpInput, uintptr(f.page), uintptr(f.link), uintptr(f.usage),
		uintptr(unsafe.Pointer(&v)), pp, uintptr(unsafe.Pointer(&rep[0])), uintptr(len(rep)))
	return v, hidOK(r)
}

// ---- keyboards ----

// addKeyboard registers a keyboard handle (window thread). Product is the
// HID product string when the keyboard has one (read on its HID interface),
// else a generic name.
func (s *rawSource) addKeyboard(h uintptr, notify bool) *rawDevice {
	path, err := deviceName(h)
	if err != nil {
		log.Printf("input: %v", err)
		return nil
	}
	vid, pid := vidPIDFromPath(path)
	var product, manufacturer, serial string
	if hp := hidInterfacePath(path); hp != "" {
		product, manufacturer, serial = hidStrings(hp)
	}
	if product == "" && manufacturer == "" && serial == "" {
		product, manufacturer, serial = hidStrings(path)
	}
	if product == "" {
		product = keyboardName(path, vid, pid)
	}

	key := strings.ToLower(path)
	s.mu.Lock()
	d := s.byKey[key]
	if d == nil {
		d = &rawDevice{dev: Device{ID: path}}
		s.byKey[key] = d
		s.order = append(s.order, d)
	} else if d.handle != 0 {
		delete(s.byHandle, d.handle)
	}
	d.handle = h
	d.dev.Path = path
	d.dev.VID, d.dev.PID = vid, pid
	d.dev.Product, d.dev.Manufacturer, d.dev.Serial = product, manufacturer, serial
	d.dev.Keyboard = true
	d.dev.Connected = true
	s.byHandle[h] = d
	dev := d.dev
	s.mu.Unlock()

	log.Printf("input: keyboard %s %04X:%04X %s", dev.Product, dev.VID, dev.PID, dev.Path)
	if notify {
		s.q.push(Event{Time: time.Now(), DeviceID: dev.ID, Kind: Connect})
	}
	return d
}

// injectedDevice returns the pseudo-device of the keystrokes without a
// device handle (window thread), emitting Connect when it is created.
func (s *rawSource) injectedDevice() *rawDevice {
	if s.injected != nil {
		return s.injected
	}
	d := &rawDevice{dev: Device{ID: InjectedKeyboardID, Product: "Keystrokes sent by software (SIOC, scripts…)", Keyboard: true, Connected: true}}
	s.mu.Lock()
	s.byKey[strings.ToLower(d.dev.ID)] = d
	s.order = append(s.order, d)
	s.mu.Unlock()
	s.injected = d
	log.Printf("input: keystrokes injected by software seen")
	s.q.push(Event{Time: time.Now(), DeviceID: d.dev.ID, Kind: Connect})
	return d
}

func vkToScan(vk uint16) uint32 {
	r, _, _ := procMapVirtualKeyW.Call(uintptr(vk), mapvkVKToVSCEx)
	return uint32(r)
}

func asyncDown(vk uint16) bool {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return uint16(r)&0x8000 != 0
}

// onKey handles one RAWKEYBOARD record (window thread).
func (s *rawSource) onKey(h uintptr, rk *rawKeyboard) {
	if rk.ExtraInformation == OwnKeystrokeTag {
		return
	}
	scan, ok := rawKeyToDIK(rk.MakeCode, rk.Flags, rk.VKey, vkToScan)
	if !ok {
		return
	}
	var d *rawDevice
	if h == 0 {
		d = s.injectedDevice()
	} else {
		s.mu.Lock()
		d = s.byHandle[h]
		s.mu.Unlock()
		if d == nil {
			d = s.addDevice(h, true)
		}
	}
	if d == nil || !d.dev.Keyboard {
		return
	}
	down := rk.Flags&riKeyBreak == 0

	s.mu.Lock()
	// A modifier release missed on the secure desktop (Ctrl+Alt+Del, UAC,
	// lock screen) would stick: on each key down, ask Windows. Its answer is
	// trusted only when it sees the key being pressed (it can be blind to
	// some foreground programs).
	if down && ModifierBit(scan) == 0 && s.keys.mods() != 0 && rk.VKey != 0 && rk.VKey != vkFake && asyncDown(rk.VKey) {
		held := func(bit int) bool {
			switch bit {
			case ModShift:
				return asyncDown(vkShift)
			case ModCtrl:
				return asyncDown(vkControl)
			}
			return asyncDown(vkMenu)
		}
		if dropped := s.keys.resync(held); dropped != 0 {
			log.Printf("input: modifiers %d released (release missed)", dropped)
		}
	}
	emit, mods := s.keys.set(d.dev.ID, scan, down)
	s.mu.Unlock()
	if !emit {
		return // auto-repeat
	}
	v := 0
	if down {
		v = 1
	}
	s.q.push(Event{Time: time.Now(), DeviceID: d.dev.ID, Kind: Key, Index: scan, Value: v, Mods: mods})
}

// ---- Source ----

func (s *rawSource) Devices() []Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Device, len(s.order))
	for i, d := range s.order {
		out[i] = d.dev
	}
	return out
}

func (s *rawSource) Events() <-chan Event { return s.q.ch }

func (s *rawSource) State(deviceID string) []bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.byKey[strings.ToLower(deviceID)]
	if d == nil {
		return nil
	}
	if d.dev.Keyboard {
		return keyState(s.keys, d.dev.ID)
	}
	return append([]bool(nil), d.pressed...)
}

// Close unregisters Raw Input, destroys the window, ends its thread and
// closes Events. Later calls do nothing.
func (s *rawSource) Close() error {
	s.closeOnce.Do(func() {
		s.q.stop() // release a push waiting for the reader
		if r, _, e := procPostMessageW.Call(s.hwnd, wmClose, 0, 0); r == 0 {
			log.Printf("input: PostMessage(WM_CLOSE): %v", e)
		}
		select {
		case <-s.threadDone:
		case <-time.After(5 * time.Second):
			log.Printf("input: window thread did not stop in time")
			s.q.close()
		}
	})
	return nil
}
