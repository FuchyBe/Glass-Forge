package appwin

// COM in pure Go: calls into WebView2 interfaces through their vtables, and
// the few COM objects WebView2 calls back (completion and event handlers,
// environment options), written as Go structs whose first word points to a
// vtable of syscall.NewCallback functions.
//
// Vtable indices come from WebView2.h (WebView2 SDK); they were checked
// against the generated bindings of webview2-rs (IUnknown = 0..2, then the
// methods in declaration order).

import (
	"log"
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

const (
	sOK          = 0
	sFalse       = 1
	eNoInterface = 0x80004002
	eFail        = 0x80004005
	ePointer     = 0x80004003

	coinitApartmentThreaded = 0x2
)

// Interface IDs.
var (
	iidIUnknown             = mustGUID("{00000000-0000-0000-C000-000000000046}")
	iidEnvironment          = mustGUID("{b96d755e-0319-4e92-a296-23436f46a1fc}")
	iidEnvironmentOptions   = mustGUID("{2fde08a8-1e9a-4766-8c05-95a9ceb9d1c5}")
	iidController2          = mustGUID("{c979903e-d4ca-4228-92eb-47ee3fa96eab}")
	iidEnvCompletedHandler  = mustGUID("{4e8a3389-c9d8-4bd2-b6b5-124fee6cc14d}")
	iidCtrlCompletedHandler = mustGUID("{6c4819f3-c9b7-4260-8127-c9f5bde7f68c}")
	iidNewWindowHandler     = mustGUID("{d4c185fe-c81c-4989-97af-2d3fa7ab5651}")
	iidNavStartingHandler   = mustGUID("{9adbe429-f36d-432b-9ddc-f8881fbd76e3}")
	iidTitleChangedHandler  = mustGUID("{f5f2b923-953e-4042-9f95-f3a118e1afd4}")
	iidProcessFailedHandler = mustGUID("{79e0aea4-990b-42d9-aa1d-0fcc2e5bc7f1}")
)

// targetCompatibleVersion is what the options report as
// TargetCompatibleBrowserVersion: the oldest runtime the calls below need.
const targetCompatibleVersion = minRuntime

// Vtable indices (IUnknown: QueryInterface 0, AddRef 1, Release 2).
const (
	unknownQ       = 0
	unknownAddRef  = 1
	unknownRelease = 2

	// ICoreWebView2Environment
	envCreateController = 3

	// ICoreWebView2Controller
	ctrlPutIsVisible        = 4
	ctrlPutBounds           = 6
	ctrlMoveFocus           = 12
	ctrlNotifyParentMoved   = 23
	ctrlClose               = 24
	ctrlGetCoreWebView2     = 25
	ctrl2PutBackgroundColor = 27 // ICoreWebView2Controller2

	// ICoreWebView2
	viewGetSettings          = 3
	viewNavigate             = 5
	viewAddNavStarting       = 7
	viewAddProcessFailed     = 25
	viewAddNewWindow         = 44
	viewAddTitleChanged      = 46
	viewGetDocumentTitle     = 48
	settingsPutStatusBar     = 10
	settingsPutDevTools      = 12
	newWindowArgsGetURI      = 3
	newWindowArgsPutHandled  = 6
	navStartingArgsGetURI    = 3
	navStartingArgsPutCancel = 8

	moveFocusProgrammatic = 0
)

func failed(hr uintptr) bool { return int32(uint32(hr)) < 0 }

// ptr turns an address returned by Windows into a pointer (memory not
// managed by Go, or a pinned Go object).
func ptr(a uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&a)) }

// comCall calls method idx of the COM object obj with args after "this".
//
//go:uintptrescapes
func comCall(obj uintptr, idx int, args ...uintptr) uintptr {
	if obj == 0 {
		return ePointer
	}
	vt := *(*uintptr)(ptr(obj))
	fn := *(*uintptr)(ptr(vt + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	a := make([]uintptr, 0, len(args)+1)
	a = append(a, obj)
	a = append(a, args...)
	r, _, _ := syscall.SyscallN(fn, a...)
	return r
}

func release(obj uintptr) {
	if obj != 0 {
		comCall(obj, unknownRelease)
	}
}

// queryInterface returns obj as iid (a new reference), or 0.
func queryInterface(obj uintptr, iid *guid) uintptr {
	var out uintptr
	if hr := comCall(obj, unknownQ, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))); failed(hr) {
		return 0
	}
	return out
}

// getString calls a getter returning a CoTaskMem string and frees it.
func getString(obj uintptr, idx int) string {
	var p uintptr
	if hr := comCall(obj, idx, uintptr(unsafe.Pointer(&p))); failed(hr) || p == 0 {
		return ""
	}
	defer procCoTaskMemFree.Call(p)
	var u []uint16
	for i := uintptr(0); i < 1<<20; i += 2 {
		c := *(*uint16)(ptr(p + i))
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
		copy(unsafe.Slice((*uint16)(ptr(p)), len(u)), u)
	}
	return p
}

// putBounds is ICoreWebView2Controller::put_Bounds(RECT), a 16-byte
// structure passed by value: by address on amd64, in two registers on
// arm64, as four words on the stack on 386.
func putBounds(ctrl uintptr, r rect) {
	switch runtime.GOARCH {
	case "386":
		comCall(ctrl, ctrlPutBounds, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
	case "arm64":
		w := (*[2]uint64)(unsafe.Pointer(&r))
		comCall(ctrl, ctrlPutBounds, uintptr(w[0]), uintptr(w[1]))
	default:
		comCall(ctrl, ctrlPutBounds, uintptr(unsafe.Pointer(&r)))
	}
}

// ---- Go COM objects ----

// handler is a COM completion or event handler: IUnknown + Invoke(a, b).
// WebView2 keeps pointers to it, so it is pinned and kept in objs for the
// life of the process (a few per window).
type handler struct {
	vtbl   *[4]uintptr // must stay first
	refs   int32
	iid    guid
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
	objs   = map[uintptr]*handler{}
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

func newHandler(iid guid, f func(a, b uintptr) uintptr) *handler {
	initVtables()
	h := &handler{vtbl: &handlerVtbl, refs: 1, iid: iid, invoke: f}
	objMu.Lock()
	pinner.Pin(h)
	objs[uintptr(unsafe.Pointer(h))] = h
	objMu.Unlock()
	return h
}

func (h *handler) ref() uintptr { return uintptr(unsafe.Pointer(h)) }

func lookup(this uintptr) *handler {
	objMu.Lock()
	defer objMu.Unlock()
	return objs[this]
}

func handlerQueryInterface(this, riid, ppv uintptr) uintptr {
	if ppv == 0 {
		return ePointer
	}
	h := lookup(this)
	if h != nil && riid != 0 {
		iid := *(*guid)(ptr(riid))
		if iid == iidIUnknown || iid == h.iid {
			atomic.AddInt32(&h.refs, 1)
			*(*uintptr)(ptr(ppv)) = this
			return sOK
		}
	}
	*(*uintptr)(ptr(ppv)) = 0
	return eNoInterface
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
		return sOK
	}
	// A panic must not cross into WebView2.
	defer func() {
		if p := recover(); p != nil {
			log.Printf("appwin: internal error: %v", p)
			r = eFail
		}
	}()
	return h.invoke(a, b)
}

func optionsQueryInterface(this, riid, ppv uintptr) uintptr {
	if ppv == 0 {
		return ePointer
	}
	if riid != 0 {
		iid := *(*guid)(ptr(riid))
		if iid == iidIUnknown || iid == iidEnvironmentOptions {
			atomic.AddInt32(&options.refs, 1)
			*(*uintptr)(ptr(ppv)) = this
			return sOK
		}
	}
	*(*uintptr)(ptr(ppv)) = 0
	return eNoInterface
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
		return ePointer
	}
	*(*uintptr)(ptr(out)) = coString(s)
	return sOK
}

func optionsAdditionalArgs(this, out uintptr) uintptr { return optionsString(out, "") }
func optionsLanguage(this, out uintptr) uintptr       { return optionsString(out, "") }
func optionsTargetVersion(this, out uintptr) uintptr {
	return optionsString(out, targetCompatibleVersion)
}

func optionsSSO(this, out uintptr) uintptr {
	if out == 0 {
		return ePointer
	}
	*(*int32)(ptr(out)) = 0
	return sOK
}

// optionsSet ignores the setters: the options are fixed.
func optionsSet(this, v uintptr) uintptr { return sFalse }

func (o *envOptions) ref() uintptr { return uintptr(unsafe.Pointer(o)) }
