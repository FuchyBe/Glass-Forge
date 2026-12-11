package wv2

// COM in pure Go: calls into WebView2 interfaces through their vtables, and
// the few COM objects WebView2 calls back (completion and event handlers,
// environment options), written as Go structs whose first word points to a
// vtable of syscall.NewCallback functions.
//
// Vtable indices come from WebView2.h (WebView2 SDK); they were checked
// against the generated bindings of webview2-rs and the vtables of
// go-webview2 (IUnknown = 0..2, then the methods in declaration order).
//
// (Moved from internal/appwin to internal/wv2; the indices and IIDs added
// for internal/webwin are marked "webwin".)

import (
	"log"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	ole32 = syscall.NewLazyDLL("ole32.dll")

	procCoInitializeEx = ole32.NewProc("CoInitializeEx")
	procCoUninitialize = ole32.NewProc("CoUninitialize")
	procCoTaskMemAlloc = ole32.NewProc("CoTaskMemAlloc")
	procCoTaskMemFree  = ole32.NewProc("CoTaskMemFree")
)

// HRESULTs.
const (
	SOK          = 0
	SFalse       = 1
	ENotImpl     = 0x80004001
	ENoInterface = 0x80004002
	EPointer     = 0x80004003
	EFail        = 0x80004005

	coinitApartmentThreaded = 0x2
)

// Interface IDs.
var (
	IIDUnknown              = MustGUID("{00000000-0000-0000-C000-000000000046}")
	IIDEnvironment          = MustGUID("{b96d755e-0319-4e92-a296-23436f46a1fc}")
	IIDEnvironmentOptions   = MustGUID("{2fde08a8-1e9a-4766-8c05-95a9ceb9d1c5}")
	IIDController2          = MustGUID("{c979903e-d4ca-4228-92eb-47ee3fa96eab}")
	IIDEnvCompletedHandler  = MustGUID("{4e8a3389-c9d8-4bd2-b6b5-124fee6cc14d}")
	IIDCtrlCompletedHandler = MustGUID("{6c4819f3-c9b7-4260-8127-c9f5bde7f68c}")
	IIDNewWindowHandler     = MustGUID("{d4c185fe-c81c-4989-97af-2d3fa7ab5651}")
	IIDNavStartingHandler   = MustGUID("{9adbe429-f36d-432b-9ddc-f8881fbd76e3}")
	IIDTitleChangedHandler  = MustGUID("{f5f2b923-953e-4042-9f95-f3a118e1afd4}")
	IIDProcessFailedHandler = MustGUID("{79e0aea4-990b-42d9-aa1d-0fcc2e5bc7f1}")
	// webwin. WebView2 calls the Invoke of its handlers without asking for
	// their interface (go-webview2 answers every QueryInterface with S_OK
	// and no object); the IID only serves QueryInterface.
	IIDNavCompletedHandler = MustGUID("{d33a35bf-1c49-4f98-93ab-006e0533fe1c}")
)

// targetCompatibleVersion is what the options report as
// TargetCompatibleBrowserVersion: the oldest runtime the calls below need.
const targetCompatibleVersion = MinRuntime

// Vtable indices (IUnknown: QueryInterface 0, AddRef 1, Release 2).
const (
	UnknownQ       = 0
	UnknownAddRef  = 1
	UnknownRelease = 2

	// ICoreWebView2Environment
	EnvCreateController = 3

	// ICoreWebView2Controller
	CtrlPutIsVisible        = 4
	CtrlPutBounds           = 6
	CtrlGetZoomFactor       = 7 // webwin
	CtrlPutZoomFactor       = 8 // webwin
	CtrlMoveFocus           = 12
	CtrlNotifyParentMoved   = 23
	CtrlClose               = 24
	CtrlGetCoreWebView2     = 25
	Ctrl2PutBackgroundColor = 27 // ICoreWebView2Controller2

	// ICoreWebView2
	ViewGetSettings          = 3
	ViewNavigate             = 5
	ViewNavigateToString     = 6 // webwin
	ViewAddNavStarting       = 7
	ViewAddNavCompleted      = 15 // webwin
	ViewAddProcessFailed     = 25
	ViewAddScriptOnDocument  = 27 // webwin: AddScriptToExecuteOnDocumentCreated
	ViewPostWebMessageAsJSON = 32 // webwin
	ViewAddNewWindow         = 44
	ViewAddTitleChanged      = 46
	ViewGetDocumentTitle     = 48

	// ICoreWebView2Settings
	SettingsPutDefaultScriptDialogs = 8 // webwin
	SettingsPutStatusBar            = 10
	SettingsPutDevTools             = 12
	SettingsPutContextMenus         = 14 // webwin
	SettingsPutZoomControl          = 18 // webwin
	SettingsPutBuiltInErrorPage     = 20 // webwin

	// Event arguments
	NewWindowArgsGetURI      = 3
	NewWindowArgsPutHandled  = 6
	NavStartingArgsGetURI    = 3
	NavStartingArgsPutCancel = 8
	NavCompletedGetIsSuccess = 3 // webwin: ICoreWebView2NavigationCompletedEventArgs
	NavCompletedGetStatus    = 4 // webwin: get_WebErrorStatus
	ProcessFailedGetKind     = 3 // webwin: ICoreWebView2ProcessFailedEventArgs

	MoveFocusProgrammatic = 0
)

// Failed reports a failure HRESULT.
func Failed(hr uintptr) bool { return int32(uint32(hr)) < 0 }

// Ptr turns an address returned by Windows into a pointer (memory not
// managed by Go, or a pinned Go object).
func Ptr(a uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&a)) }

// CoInitialize makes the calling (locked) thread a COM single-threaded
// apartment, as WebView2 requires.
func CoInitialize() uintptr {
	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	return hr
}

// CoUninitialize ends COM on the calling thread.
func CoUninitialize() { procCoUninitialize.Call() }

// Call calls method idx of the COM object obj with args after "this".
//
//go:uintptrescapes
func Call(obj uintptr, idx int, args ...uintptr) uintptr {
	if obj == 0 {
		return EPointer
	}
	vt := *(*uintptr)(Ptr(obj))
	fn := *(*uintptr)(Ptr(vt + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	a := make([]uintptr, 0, len(args)+1)
	a = append(a, obj)
	a = append(a, args...)
	r, _, _ := syscall.SyscallN(fn, a...)
	return r
}

// CallDouble calls method idx of obj with one double after "this" (a
// setter such as put_ZoomFactor). amd64: Go's stdcall also loads the first
// four arguments into XMM0-3, so the bits travel in XMM1 as the Windows x64
// convention wants. 386: the double is two words on the stack. arm64: a
// double goes in D0, which Go's stdcall never sets: E_NOTIMPL.
func CallDouble(obj uintptr, idx int, v float64) uintptr {
	b := math.Float64bits(v)
	switch runtime.GOARCH {
	case "amd64":
		return Call(obj, idx, uintptr(b))
	case "386":
		return Call(obj, idx, uintptr(uint32(b)), uintptr(uint32(b>>32)))
	}
	return ENotImpl
}

// Release releases obj (0 ignored).
func Release(obj uintptr) {
	if obj != 0 {
		Call(obj, UnknownRelease)
	}
}

// QueryInterface returns obj as iid (a new reference), or 0.
func QueryInterface(obj uintptr, iid *GUID) uintptr {
	var out uintptr
	if hr := Call(obj, UnknownQ, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))); Failed(hr) {
		return 0
	}
	return out
}

// GetString calls a getter returning a CoTaskMem string and frees it.
func GetString(obj uintptr, idx int) string {
	var p uintptr
	if hr := Call(obj, idx, uintptr(unsafe.Pointer(&p))); Failed(hr) || p == 0 {
		return ""
	}
	defer procCoTaskMemFree.Call(p)
	var u []uint16
	for i := uintptr(0); i < 1<<20; i += 2 {
		c := *(*uint16)(Ptr(p + i))
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

// coString allocates s as a CoTaskMem string for the caller to free.
func coString(s string) uintptr {
	u := append(utf16.Encode([]rune(s)), 0)
	p, _, _ := procCoTaskMemAlloc.Call(uintptr(len(u) * 2))
	if p != 0 {
		copy(unsafe.Slice((*uint16)(Ptr(p)), len(u)), u)
	}
	return p
}

// Rect is a Win32 RECT.
type Rect struct{ Left, Top, Right, Bottom int32 }

// PutBounds is ICoreWebView2Controller::put_Bounds(RECT), a 16-byte
// structure passed by value: by address on amd64, in two registers on
// arm64, as four words on the stack on 386.
func PutBounds(ctrl uintptr, r Rect) {
	switch runtime.GOARCH {
	case "386":
		Call(ctrl, CtrlPutBounds, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
	case "arm64":
		w := (*[2]uint64)(unsafe.Pointer(&r))
		Call(ctrl, CtrlPutBounds, uintptr(w[0]), uintptr(w[1]))
	default:
		Call(ctrl, CtrlPutBounds, uintptr(unsafe.Pointer(&r)))
	}
}

// ---- Go COM objects ----

// Handler is a COM completion or event handler: IUnknown + Invoke(a, b).
// WebView2 keeps pointers to it, so it is pinned and kept in objs for the
// life of the process (a few per window).
type Handler struct {
	vtbl   *[4]uintptr // must stay first
	refs   int32
	iid    GUID
	invoke func(a, b uintptr) uintptr
}

// envOptions is ICoreWebView2EnvironmentOptions with the default values.
type envOptions struct {
	vtbl *[11]uintptr // must stay first
	refs int32
}

var (
	vtblOnce    sync.Once
	handlerVtbl [4]uintptr
	optionsVtbl [11]uintptr

	objMu  sync.Mutex
	objs   = map[uintptr]*Handler{}
	pinner runtime.Pinner

	options *envOptions
)

func initVtables() {
	vtblOnce.Do(func() {
		handlerVtbl = [4]uintptr{
			syscall.NewCallback(handlerQueryInterface),
			syscall.NewCallback(handlerAddRef),
			syscall.NewCallback(handlerRelease),
			syscall.NewCallback(handlerInvoke),
		}
		set := syscall.NewCallback(optionsSet)
		optionsVtbl = [11]uintptr{
			syscall.NewCallback(optionsQueryInterface),
			syscall.NewCallback(optionsAddRef),
			syscall.NewCallback(optionsRelease),
			syscall.NewCallback(optionsAdditionalArgs), set, // AdditionalBrowserArguments
			syscall.NewCallback(optionsLanguage), set, // Language
			syscall.NewCallback(optionsTargetVersion), set, // TargetCompatibleBrowserVersion
			syscall.NewCallback(optionsSSO), set, // AllowSingleSignOnUsingOSPrimaryAccount
		}
		options = &envOptions{vtbl: &optionsVtbl, refs: 1}
		pinner.Pin(options)
	})
}

// NewHandler returns a pinned handler for interface iid whose Invoke calls
// f (on the thread WebView2 calls it from: the window thread).
func NewHandler(iid GUID, f func(a, b uintptr) uintptr) *Handler {
	initVtables()
	h := &Handler{vtbl: &handlerVtbl, refs: 1, iid: iid, invoke: f}
	objMu.Lock()
	pinner.Pin(h)
	objs[uintptr(unsafe.Pointer(h))] = h
	objMu.Unlock()
	return h
}

// Ref is the COM pointer of h.
func (h *Handler) Ref() uintptr { return uintptr(unsafe.Pointer(h)) }

// Detach makes Invoke a no-op (the handler stays pinned: WebView2 may still
// hold it). Call it on the thread that receives the calls.
func (h *Handler) Detach() { h.invoke = nil }

func lookup(this uintptr) *Handler {
	objMu.Lock()
	defer objMu.Unlock()
	return objs[this]
}

func handlerQueryInterface(this, riid, ppv uintptr) uintptr {
	if ppv == 0 {
		return EPointer
	}
	h := lookup(this)
	if h != nil && riid != 0 {
		iid := *(*GUID)(Ptr(riid))
		if iid == IIDUnknown || iid == h.iid {
			atomic.AddInt32(&h.refs, 1)
			*(*uintptr)(Ptr(ppv)) = this
			return SOK
		}
	}
	*(*uintptr)(Ptr(ppv)) = 0
	return ENoInterface
}

func handlerAddRef(this uintptr) uintptr {
	if h := lookup(this); h != nil {
		return uintptr(atomic.AddInt32(&h.refs, 1))
	}
	return 1
}

// handlerRelease counts but never frees: the object stays pinned.
func handlerRelease(this uintptr) uintptr {
	if h := lookup(this); h != nil {
		if n := atomic.AddInt32(&h.refs, -1); n > 0 {
			return uintptr(n)
		}
	}
	return 0
}

func handlerInvoke(this, a, b uintptr) (r uintptr) {
	h := lookup(this)
	if h == nil || h.invoke == nil {
		return SOK
	}
	// A panic must not cross into WebView2.
	defer func() {
		if p := recover(); p != nil {
			log.Printf("wv2: internal error: %v", p)
			r = EFail
		}
	}()
	return h.invoke(a, b)
}

func optionsQueryInterface(this, riid, ppv uintptr) uintptr {
	if ppv == 0 {
		return EPointer
	}
	if riid != 0 {
		iid := *(*GUID)(Ptr(riid))
		if iid == IIDUnknown || iid == IIDEnvironmentOptions {
			atomic.AddInt32(&options.refs, 1)
			*(*uintptr)(Ptr(ppv)) = this
			return SOK
		}
	}
	*(*uintptr)(Ptr(ppv)) = 0
	return ENoInterface
}

func optionsAddRef(this uintptr) uintptr { return uintptr(atomic.AddInt32(&options.refs, 1)) }

func optionsRelease(this uintptr) uintptr {
	if n := atomic.AddInt32(&options.refs, -1); n > 0 {
		return uintptr(n)
	}
	return 0
}

func optionsString(out uintptr, s string) uintptr {
	if out == 0 {
		return EPointer
	}
	*(*uintptr)(Ptr(out)) = coString(s)
	return SOK
}

func optionsAdditionalArgs(this, out uintptr) uintptr { return optionsString(out, "") }
func optionsLanguage(this, out uintptr) uintptr       { return optionsString(out, "") }
func optionsTargetVersion(this, out uintptr) uintptr {
	return optionsString(out, targetCompatibleVersion)
}

func optionsSSO(this, out uintptr) uintptr {
	if out == 0 {
		return EPointer
	}
	*(*int32)(Ptr(out)) = 0
	return SOK
}

// optionsSet ignores the setters: the options are fixed.
func optionsSet(this, v uintptr) uintptr { return SFalse }

func (o *envOptions) ref() uintptr { return uintptr(unsafe.Pointer(o)) }
