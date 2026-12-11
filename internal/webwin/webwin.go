// Package webwin shows a web page — the CPD or Eagle PAD page served by BMS
// Glass (http://localhost:8740/, http://192.168.1.20:8740/…) — in a
// borderless window on a cockpit monitor, without ever taking the keyboard
// focus from Falcon BMS, while the builder can still touch or click the
// page (the OSBs of the CPD on a touch screen).
//
// # How "no focus but clickable" is done
//
// The page is a Microsoft Edge WebView2 (found and loaded like the app
// window, internal/wv2) hosted in a top-level WS_POPUP window that is
// WS_EX_NOACTIVATE | WS_EX_TOPMOST | WS_EX_TOOLWINDOW (no taskbar button,
// not in Alt+Tab), answers MA_NOACTIVATE and is put back on top every second
// with SWP_NOACTIVATE.
//
// That alone is not enough: the WebView2 renders into child windows of the
// browser process, and a click on them goes to Chromium, which calls
// SetFocus and may activate the host. So the WebView2 never receives real
// input. An input window of our own covers it exactly: owned by the host
// (always just above it), layered at alpha 1/255 (invisible, still
// hit-tested), no-activate too (MA_NOACTIVATE, PA_NOACTIVATE). It consumes
// touch as WM_POINTER messages (never promoted to mouse input, press-and-hold
// and tap feedback off) and real mouse clicks, and forwards each contact
// as {phase: down|move|up, x, y} (0..1 of the page) through
// PostWebMessageAsJson. A script injected in every document
// (AddScriptToExecuteOnDocumentCreated) replays them as synthetic touch
// PointerEvents and a click on the element under the finger, with implicit
// capture, sliders and scrolling. This is the touch overlay of BMS Glass
// (FuchyBe/BMS-CPD, internal/overlay, and its page side web/app/js/
// extdisplay.js), proven on cockpit touch screens, moved inside the window:
// no low-level mouse hook, no search for a browser window by its title.
//
// Safety net: a WinEvent hook (EVENT_SYSTEM_FOREGROUND) and the one-second
// timer watch the foreground window. Should a window of ours (host, input
// window, or a WebView2 window owned by them) ever become the foreground
// window, the previous foreground window (BMS) gets it back at once. Our
// process received the last input event, so Windows allows that
// SetForegroundWindow.
//
// Keyboard input to the page is not supported (not needed for the CPD/PAD).
//
// # Threads, errors, data
//
// Each window has its own UI thread (COM STA, message loop); the methods
// only post to it and never wait, except Close (at most 5 s). If the page
// cannot be loaded (BMS Glass not running), a dark built-in page "Waiting
// for BMS Glass at <url>…" is shown and the URL is tried again every 5 s;
// Err tells why. If the WebView2 browser process dies, the WebView2 is
// rebuilt 5 s later. Each window uses the user data folder it is given, so
// the pairing cookie and localStorage of the page persist between runs.
//
// Outside Windows, Available is false and Open returns an error. This file
// holds the parts that do not need Windows, tested everywhere.
package webwin

import (
	"errors"
	"fmt"
	"html"
	"image"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Options describes a page window.
type Options struct {
	Title   string          // window title (not shown, used in logs and Alt-Tab-less tools)
	URL     string          // http(s) page, e.g. http://localhost:8740/
	Rect    image.Rectangle // desktop pixels (physical), like internal/overlay
	DataDir string          // WebView2 user data folder ("" : %APPDATA%\GlassForge\WebPages)
	Zoom    float64         // page zoom factor, <=0 means 1
}

const (
	defaultTitle = "Glass Forge page"
	minZoom      = 0.25 // WebView2 (Chromium) zoom range
	maxZoom      = 5

	retryEvery   = 5 * time.Second        // waiting page: next try of the URL
	repeatEvery  = 500 * time.Millisecond // finger held still: position sent again
	openTimeout  = 15 * time.Second
	closeTimeout = 5 * time.Second
)

// checkURL accepts an absolute http or https URL.
func checkURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("webwin: bad URL %q", s)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return s, nil
	}
	return "", fmt.Errorf("webwin: not an http(s) URL: %q", s)
}

// normZoom: <=0 or not a number means 1; else clamped to what WebView2
// accepts.
func normZoom(z float64) float64 {
	if math.IsNaN(z) || z <= 0 {
		return 1
	}
	return math.Max(minZoom, math.Min(maxZoom, z))
}

// normalize checks o and fills the defaults (DataDir is left to Open).
func normalize(o Options) (Options, error) {
	u, err := checkURL(o.URL)
	if err != nil {
		return o, err
	}
	o.URL = u
	o.Rect = o.Rect.Canon()
	if o.Rect.Empty() {
		return o, errors.New("webwin: empty rectangle")
	}
	o.Title = strings.TrimSpace(o.Title)
	if o.Title == "" {
		o.Title = defaultTitle
	}
	o.Zoom = normZoom(o.Zoom)
	return o, nil
}

// ---- waiting page ----

// waitingHTML is the page shown while u cannot be loaded; why is the last
// error (may be empty).
func waitingHTML(u, why string) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>Waiting for BMS Glass</title><style>` +
		`html,body{margin:0;height:100%;background:#0d1013;color:#9aa6b0;font:16px "Segoe UI",Arial,sans-serif;overflow:hidden;cursor:default;user-select:none}` +
		`body{display:flex;align-items:center;justify-content:center;text-align:center}` +
		`.u{color:#d8e0e6;word-break:break-all}.e{color:#c08a5a;font-size:13px}.h{font-size:13px;opacity:.7}` +
		`</style></head><body><div><p>Waiting for BMS Glass at <span class="u">`)
	b.WriteString(html.EscapeString(u))
	b.WriteString(`</span>…</p>`)
	if why != "" {
		b.WriteString(`<p class="e">`)
		b.WriteString(html.EscapeString(why))
		b.WriteString(`</p>`)
	}
	b.WriteString(`<p class="h">Start BMS Glass on this PC or on the PC that serves the page; retrying every 5 s.</p></div></body></html>`)
	return b.String()
}

// ---- navigation state (window thread) ----

type navAction int

const (
	navNone        navAction = iota
	navLoad                  // Navigate to s.url
	navShowWaiting           // NavigateToString(waitingHTML(s.url, s.err))
	navRebuild               // the browser process died: create a new WebView2, then load
)

// COREWEBVIEW2_WEB_ERROR_STATUS (WebView2.h).
const statusCanceled = 14 // OPERATION_CANCELED: replaced by another navigation

var statusNames = map[int]string{
	0:  "unknown error",
	1:  "certificate name mismatch",
	2:  "certificate expired",
	3:  "client certificate error",
	4:  "certificate revoked",
	5:  "invalid certificate",
	6:  "server unreachable",
	7:  "timeout",
	8:  "invalid HTTP response",
	9:  "connection aborted",
	10: "connection reset",
	11: "disconnected",
	12: "cannot connect",
	13: "host name not resolved",
	15: "redirect failed",
	16: "unexpected error",
	17: "authentication required",
	18: "proxy authentication required",
}

func statusText(st int) string {
	if s, ok := statusNames[st]; ok {
		return fmt.Sprintf("page not loaded: %s (WebView2 status %d)", s, st)
	}
	return fmt.Sprintf("page not loaded (WebView2 status %d)", st)
}

// navState decides what to show. It is owned by the window thread.
//
// While the waiting page is shown (waiting), navigation completions are
// those of the waiting page and are ignored; tick loads the URL again once
// retryAt has passed. A navigation replaced by another (canceled) is not an
// error.
type navState struct {
	url     string
	waiting bool
	rebuild bool // the retry must first create a new WebView2
	retryAt time.Time
	err     string
}

// load starts showing u.
func (s *navState) load(u string) navAction {
	s.url, s.waiting = u, false
	if s.rebuild {
		// Still without a WebView2: the rebuild loads the new URL.
		s.waiting = true
		return navNone
	}
	return navLoad
}

// completed handles NavigationCompleted.
func (s *navState) completed(ok bool, status int, now time.Time) navAction {
	switch {
	case s.waiting || s.rebuild:
		return navNone
	case ok:
		s.err = ""
		return navNone
	case status == statusCanceled:
		return navNone
	}
	s.err = statusText(status)
	s.waiting, s.retryAt = true, now.Add(retryEvery)
	return navShowWaiting
}

// failed handles a dead WebView2 process; browser is true when the browser
// process itself (and so the whole WebView2) is gone.
func (s *navState) failed(msg string, browser bool, now time.Time) navAction {
	s.err = msg
	s.retryAt = now.Add(retryEvery)
	if browser {
		s.rebuild, s.waiting = true, true
		return navNone
	}
	s.waiting = true
	return navShowWaiting
}

// rebuilt: the new WebView2 is ready.
func (s *navState) rebuilt() navAction {
	s.rebuild, s.waiting = false, false
	return navLoad
}

// tick runs every second.
func (s *navState) tick(now time.Time) navAction {
	if !s.waiting || now.Before(s.retryAt) {
		return navNone
	}
	if s.rebuild {
		s.retryAt = now.Add(retryEvery) // next attempt if this one fails
		return navRebuild
	}
	s.waiting = false
	return navLoad
}

// ---- touches ----

// Touch phases, as the injected script expects them.
const (
	phaseDown   = "down"
	phaseMove   = "move"
	phaseUp     = "up"
	phaseCancel = "cancel" // contact dropped (window moved, capture lost): no click
)

type point struct{ X, Y int32 }

type rect struct{ Left, Top, Right, Bottom int32 }

func (r rect) empty() bool { return r.Right <= r.Left || r.Bottom <= r.Top }

func toRect(r image.Rectangle) rect {
	return rect{int32(r.Min.X), int32(r.Min.Y), int32(r.Max.X), int32(r.Max.Y)}
}

// normalizePt converts a screen point into 0..1 coordinates of r (pixel
// centres, clamped, rounded to 1e-4). Adapted from BMS Glass
// (FuchyBe/BMS-CPD) internal/overlay Normalize.
func normalizePt(p point, r rect) (x, y float64) {
	if r.empty() {
		return 0, 0
	}
	f := func(v, lo, hi int32) float64 {
		t := (float64(v-lo) + 0.5) / float64(hi-lo)
		t = math.Max(0, math.Min(1, t))
		return math.Round(t*1e4) / 1e4
	}
	return f(p.X, r.Left, r.Right), f(p.Y, r.Top, r.Bottom)
}

// touchJSON is the web message for one contact.
func touchJSON(phase string, x, y float64) string {
	return `{"glassForgeTouch":{"phase":"` + phase + `","x":` + strconv.FormatFloat(x, 'f', 4, 64) +
		`,"y":` + strconv.FormatFloat(y, 'f', 4, 64) + `}}`
}

// touchSignature: mouse input promoted from touch or pen carries
// MI_WP_SIGNATURE in GetMessageExtraInfo (low byte = flags).
func isTouchSignature(extra uintptr) bool { return uint32(extra)&0xFFFFFF00 == 0xFF515700 }

// bridgeJS is injected in every document. It replays the contacts posted by
// the input window as synthetic touch PointerEvents.
//
// Adapted from BMS Glass (FuchyBe/BMS-CPD) web/app/js/extdisplay.js (touch
// overlay bridge, GPL-3.0, same author): same replay, fed by
// window.chrome.webview messages instead of server-sent events, plus a
// "cancel" phase (contact dropped, no click). While a
// finger is down the window repeats its position every 0.5 s: after 2 s of
// silence the press is cancelled (never a repeating button left pressed).
const bridgeJS = `(() => {
  'use strict';
  if (window.top !== window || window.__glassForgeTouch) return;
  const wv = window.chrome && window.chrome.webview;
  if (!wv || typeof PointerEvent === 'undefined') return;
  window.__glassForgeTouch = true;
  const SYNTH_ID = 1;
  let synthDown = false;
  const touch = { target: null, x0: 0, y0: 0, x: 0, y: 0, dragged: false, scroller: null, range: null, watchdog: 0 };

  for (const name of ['setPointerCapture', 'releasePointerCapture']) {
    const orig = Element.prototype[name];
    if (typeof orig !== 'function') continue;
    Element.prototype[name] = function (id) {
      if (synthDown && id === SYNTH_ID) return undefined;
      return orig.call(this, id);
    };
  }
  const has = Element.prototype.hasPointerCapture;
  if (typeof has === 'function') {
    Element.prototype.hasPointerCapture = function (id) {
      if (synthDown && id === SYNTH_ID) return this === touch.target;
      return has.call(this, id);
    };
  }

  function firePointer(type, el, x, y, pressed) {
    const init = {
      bubbles: type !== 'pointerenter' && type !== 'pointerleave', cancelable: true, composed: true,
      pointerId: SYNTH_ID, pointerType: 'touch', isPrimary: true,
      clientX: x, clientY: y, screenX: x + (window.screenX || 0), screenY: y + (window.screenY || 0),
      button: type === 'pointerdown' || type === 'pointerup' ? 0 : -1, buttons: pressed ? 1 : 0,
      pressure: pressed ? 0.5 : 0, width: 1, height: 1, view: window,
    };
    return el.dispatchEvent(new PointerEvent(type, init));
  }

  function scrollableParent(el) {
    for (let e = el; e && e !== document.documentElement; e = e.parentElement) {
      const cs = getComputedStyle(e);
      if (cs.touchAction === 'none') return null;
      const oy = cs.overflowY, ox = cs.overflowX;
      if ((oy === 'auto' || oy === 'scroll') && e.scrollHeight > e.clientHeight + 1) return e;
      if ((ox === 'auto' || ox === 'scroll') && e.scrollWidth > e.clientWidth + 1) return e;
    }
    return null;
  }

  function setRange(input, x) {
    const r = input.getBoundingClientRect();
    if (r.width <= 0) return;
    const min = Number(input.min || 0), max = Number(input.max || 100), step = Number(input.step) || 1;
    let v = min + Math.max(0, Math.min(1, (x - r.left) / r.width)) * (max - min);
    v = Math.round((v - min) / step) * step + min;
    if (String(v) === input.value) return;
    input.value = String(v);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  }

  function touchEnd(cancel) {
    clearTimeout(touch.watchdog);
    const el = touch.target;
    if (!el) return;
    touch.target = null;
    firePointer(cancel ? 'pointercancel' : 'pointerup', el, touch.x, touch.y, false);
    if (touch.range) touch.range.dispatchEvent(new Event('change', { bubbles: true }));
    else if (!cancel && !touch.dragged) {
      const at = document.elementFromPoint(touch.x, touch.y);
      if (at && el.isConnected && (el.contains(at) || at.contains(el))) {
        el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, composed: true, view: window,
          clientX: touch.x, clientY: touch.y, detail: 1 }));
      }
    }
    firePointer('pointerout', el, touch.x, touch.y, false);
    synthDown = false;
    touch.range = touch.scroller = null;
  }

  function armWatchdog() {
    clearTimeout(touch.watchdog);
    touch.watchdog = setTimeout(() => touchEnd(true), 2000);
  }

  function onTouch(d) {
    const x = Math.max(0, Math.min(1, +d.x || 0)) * window.innerWidth;
    const y = Math.max(0, Math.min(1, +d.y || 0)) * window.innerHeight;
    if (d.phase === 'down') {
      if (touch.target) touchEnd(true);
      const el = document.elementFromPoint(x, y) || document.body || document.documentElement;
      if (!el) return;
      Object.assign(touch, { target: el, x0: x, y0: y, x, y, dragged: false, scroller: scrollableParent(el), range: null });
      synthDown = true;
      firePointer('pointerover', el, x, y, false);
      const ok = firePointer('pointerdown', el, x, y, true);
      if (el instanceof HTMLInputElement && el.type === 'range' && ok) { touch.range = el; setRange(el, x); }
      armWatchdog();
    } else if (d.phase === 'move') {
      if (!touch.target) return;
      const dx = x - touch.x, dy = y - touch.y;
      touch.x = x; touch.y = y;
      if (Math.hypot(x - touch.x0, y - touch.y0) > 12) touch.dragged = true;
      firePointer('pointermove', touch.target, x, y, true);
      if (touch.range) setRange(touch.range, x);
      else if (touch.dragged && touch.scroller) { touch.scroller.scrollTop -= dy; touch.scroller.scrollLeft -= dx; }
      armWatchdog();
    } else if (d.phase === 'up') {
      if (!touch.target) return;
      touch.x = x; touch.y = y;
      touchEnd(false);
    } else if (d.phase === 'cancel') {
      if (touch.target) touchEnd(true);
    }
  }

  wv.addEventListener('message', ev => {
    const d = ev && ev.data && ev.data.glassForgeTouch;
    if (d && typeof d === 'object') onTouch(d);
  });
  window.addEventListener('pagehide', () => { if (touch.target) touchEnd(true); });
})();`
