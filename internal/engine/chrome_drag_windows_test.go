package engine

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"ucu/internal/platform"
)

//go:embed testdata/drag.html
var dragPageHTML []byte

type dragEvent struct {
	Seq    int            `json:"seq"`
	MS     int            `json:"ms"`
	Kind   string         `json:"kind"`
	Detail map[string]any `json:"detail"`
}

type dragEventLog struct {
	mu  sync.Mutex
	all []dragEvent
}

func (l *dragEventLog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/drag-event" {
		b, _ := io.ReadAll(r.Body)
		var ev dragEvent
		if json.Unmarshal(b, &ev) == nil {
			l.mu.Lock()
			l.all = append(l.all, ev)
			l.mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(dragPageHTML)
}

func (l *dragEventLog) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.all)
}

func (l *dragEventLog) since(n int) []dragEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n >= len(l.all) {
		return nil
	}
	out := make([]dragEvent, len(l.all)-n)
	copy(out, l.all[n:])
	return out
}

func (l *dragEventLog) waitKind(from int, kind string, d time.Duration) bool {
	return within(d, func() bool {
		for _, ev := range l.since(from) {
			if ev.Kind == kind {
				return true
			}
		}
		return false
	})
}

type dragChrome struct {
	pid    int
	win    uint32
	events *dragEventLog
}

func startDragChrome(t *testing.T) dragChrome {
	t.Helper()
	info, found := platform.FindApp("chrome.exe")
	if !found {
		t.Skip("Chrome is not installed")
	}
	log := &dragEventLog{}
	srv := httptest.NewServer(log)
	t.Cleanup(srv.Close)

	profile := t.TempDir()
	cmd := exec.Command(info.Path,
		"--user-data-dir="+profile,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-sync",
		"--window-position=60,60",
		"--window-size=720,660",
		srv.URL+"/drag",
	)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait(); time.Sleep(time.Second) })

	var pid int
	var win uint32
	if !within(20*time.Second, func() bool {
		all, _ := platform.OpenWindows()
		for owner, wins := range all {
			for _, w := range wins {
				if strings.Contains(w.Title, "ucu Drag") {
					pid, win = owner, w.ID
					return true
				}
			}
		}
		return false
	}) {
		t.Fatalf("Chrome drag fixture window did not appear")
	}
	if pid != cmd.Process.Pid {
		t.Cleanup(func() {
			_ = platform.AXWindow(pid, win, "close", 0, 0, 0, 0)
			time.Sleep(time.Second)
		})
	}
	if !within(15*time.Second, func() bool {
		snap, err := platform.AXSnapshot(pid, win, maxNodes, 0, 0)
		return err == nil && platform.HasPage(snap.Nodes)
	}) {
		t.Fatal("Chrome drag fixture page never exposed accessibility elements")
	}
	_ = log.waitKind(0, "load", 5*time.Second)
	return dragChrome{pid: pid, win: win, events: log}
}

func findPageNode(t *testing.T, pid int, win uint32, label string) platform.Node {
	t.Helper()
	snap, err := platform.AXSnapshot(pid, win, maxNodes, 0, 0)
	if err != nil {
		t.Fatalf("AXSnapshot: %v", err)
	}
	for _, n := range snap.Nodes {
		if n.Web && n.Label == label && n.W > 0 && n.H > 0 {
			return n
		}
	}
	t.Fatalf("element %q not found in drag page (%d nodes)", label, len(snap.Nodes))
	return platform.Node{}
}

// Low-level Win32 helpers for controlled drag experiments.
var (
	dragUser32                 = windows.NewLazySystemDLL("user32.dll")
	dragPostMessageW           = dragUser32.NewProc("PostMessageW")
	dragSendMessageTimeoutW    = dragUser32.NewProc("SendMessageTimeoutW")
	dragScreenToClient         = dragUser32.NewProc("ScreenToClient")
	dragClientToScreen         = dragUser32.NewProc("ClientToScreen")
	dragChildWindowFromPointEx = dragUser32.NewProc("ChildWindowFromPointEx")
	dragGetWindowThreadProcID  = dragUser32.NewProc("GetWindowThreadProcessId")
	dragAttachThreadInput      = dragUser32.NewProc("AttachThreadInput")
	dragGetKeyboardState       = dragUser32.NewProc("GetKeyboardState")
	dragSetKeyboardState       = dragUser32.NewProc("SetKeyboardState")
)

type dragPoint struct{ X, Y int32 }

func dragDeepestChild(root uintptr, x, y int32) uintptr {
	cur := root
	for range 16 {
		p := dragPoint{x, y}
		dragScreenToClient.Call(cur, uintptr(unsafe.Pointer(&p)))
		c, _, _ := dragChildWindowFromPointEx.Call(cur, uintptr(uint32(p.X))|uintptr(uint32(p.Y))<<32, 0x7)
		if c == 0 || c == cur {
			break
		}
		cur = c
	}
	return cur
}

func dragClientLParam(h uintptr, x, y float64) uintptr {
	var o dragPoint
	dragClientToScreen.Call(h, uintptr(unsafe.Pointer(&o)))
	cx := int16(math.Round(x - float64(o.X)))
	cy := int16(math.Round(y - float64(o.Y)))
	return uintptr(uint16(cx)) | uintptr(uint16(cy))<<16
}

func dragFlush(h uintptr, n int) {
	var res uintptr
	for range n + 1 {
		dragSendMessageTimeoutW.Call(h, 0, 0, 0, 0x3, 250, uintptr(unsafe.Pointer(&res)))
	}
}

// runRawDrag sends a linear drag from (x1,y1) to (x2,y2) using one of the diagnostic strategies:
//   - "posted": initial WM_MOUSEMOVE + 40ms + WM_LBUTTONDOWN + moves + WM_LBUTTONUP (matches Press)
//   - "no_init_move": WM_LBUTTONDOWN + moves + WM_LBUTTONUP (no move before down)
//   - "lbutton_state": AttachThreadInput + SetKeyboardState(VK_LBUTTON) held during drag, cleared before up
//   - "lbutton_hold": like lbutton_state, plus 100ms hold at end before clearing VK_LBUTTON and up
func runRawDrag(root uint32, x1, y1, x2, y2 float64, mode string) {
	const (
		wmMouseMove   = 0x0200
		wmLButtonDown = 0x0201
		wmLButtonUp   = 0x0202
		mkLButton     = 0x0001
	)
	h := dragDeepestChild(uintptr(root), int32(math.Round(x1)), int32(math.Round(y1)))

	const steps = 14
	const total = 280 * time.Millisecond

	if mode == "posted" {
		dragPostMessageW.Call(h, wmMouseMove, 0, dragClientLParam(h, x1, y1))
		dragFlush(h, 1)
		time.Sleep(40 * time.Millisecond)
	}

	holdLButton := mode == "lbutton_state" || mode == "lbutton_hold"
	var restoreKeys func()
	if holdLButton {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		var pid uint32
		tid, _, _ := dragGetWindowThreadProcID.Call(h, uintptr(unsafe.Pointer(&pid)))
		self := windows.GetCurrentThreadId()
		if tid != 0 && uint32(tid) != self {
			if r, _, _ := dragAttachThreadInput.Call(uintptr(self), tid, 1); r != 0 {
				var before [256]byte
				dragGetKeyboardState.Call(uintptr(unsafe.Pointer(&before[0])))
				now := before
				now[0x01] |= 0x80 // VK_LBUTTON
				dragSetKeyboardState.Call(uintptr(unsafe.Pointer(&now[0])))
				restored := false
				restoreKeys = func() {
					if restored {
						return
					}
					restored = true
					dragSetKeyboardState.Call(uintptr(unsafe.Pointer(&before[0])))
					dragAttachThreadInput.Call(uintptr(self), tid, 0)
				}
				defer restoreKeys()
			}
		}
	}

	dragPostMessageW.Call(h, wmLButtonDown, mkLButton, dragClientLParam(h, x1, y1))
	dragFlush(h, 1)
	for i := 1; i <= steps; i++ {
		time.Sleep(total / steps)
		f := float64(i) / float64(steps)
		x := x1 + (x2-x1)*f
		y := y1 + (y2-y1)*f
		dragPostMessageW.Call(h, wmMouseMove, mkLButton, dragClientLParam(h, x, y))
	}
	if mode == "lbutton_hold" {
		dragFlush(h, 1)
		time.Sleep(100 * time.Millisecond)
	}
	if restoreKeys != nil {
		restoreKeys()
	}
	dragPostMessageW.Call(h, wmLButtonUp, 0, dragClientLParam(h, x2, y2))
	dragFlush(h, 1)
}

// TestChromeBackgroundDrag verifies item 1: whether UCU's background window drag
// (which waits 40 ms after the initial WM_MOUSEMOVE) moves Chrome's native range
// slider and pointer-capture handle all the way to the end instead of stopping around
// 0.1 s (value ~58). If either slider stops early, it also runs a small diagnostic
// comparison of message strategies and prints the full event timeline.
func TestChromeBackgroundDrag(t *testing.T) {
	_, call := testEngine(t)
	origX, origY := platform.MouseLocation()
	origPID, origWin := platform.FrontmostPID(), platform.KeyboardWindow()
	t.Cleanup(func() {
		platform.WarpMouse(origX, origY)
		_ = platform.Activate(origPID, origWin)
	})

	other := startForm(t)
	_ = platform.AXWindow(other.pid, other.window, "move", 820, 60, 0, 0)
	dc := startDragChrome(t)
	_ = platform.AXWindow(dc.pid, dc.win, "move", 60, 60, 0, 0)
	time.Sleep(300 * time.Millisecond)

	otherWin := windowSize(other.pid, other.window)
	platform.WarpMouse(otherWin.X+otherWin.W/2, otherWin.Y+otherWin.H/2)
	bringFront(t, other.pid, other.window)

	reset := func() {
		btn := findPageNode(t, dc.pid, dc.win, "Reset")
		n := dc.events.count()
		call("click", onWindow(dc.pid, dc.win, map[string]any{"element": btn.ID}))
		_ = dc.events.waitKind(n, "reset", 2*time.Second)
		bringFront(t, other.pid, other.window)
		platform.WarpMouse(otherWin.X+otherWin.W/2, otherWin.Y+otherWin.H/2)
	}

	win := windowSize(dc.pid, dc.win)
	view := NewView(win.X, win.Y, win.W, win.H)

	// 1. Native <input type="range"> dragged from left (0) to right (100).
	reset()
	rangeNode := findPageNode(t, dc.pid, dc.win, "Range")
	rx1, ry := view.ToPixel(rangeNode.X+8, rangeNode.Y+rangeNode.H/2)
	rx2, _ := view.ToPixel(rangeNode.X+rangeNode.W-8, rangeNode.Y+rangeNode.H/2)
	from := dc.events.count()
	fronts, stop := watchFront()
	call("drag", onWindow(dc.pid, dc.win, map[string]any{
		"from_x": rx1, "from_y": ry, "to_x": rx2, "to_y": ry,
	}))
	stop()
	time.Sleep(150 * time.Millisecond)
	rangeEvs := dc.events.since(from)
	lastRange := 0
	for _, ev := range rangeEvs {
		if ev.Kind == "range_input" || ev.Kind == "range_up" {
			if s, ok := ev.Detail["value"].(string); ok {
				if v, err := strconv.Atoi(s); err == nil {
					lastRange = v
				}
			}
		}
	}
	t.Logf("UCU drag Range: final=%d events=%s", lastRange, formatDragEvents(rangeEvs))
	neverInFront(t, *fronts, dc.win)

	// 2. Pointer-capture #handle dragged from left (0) to right (272 CSS px).
	// #track and #range share the same 300 CSS px width, so rangeNode.W scales with DPI.
	reset()
	handleNode := findPageNode(t, dc.pid, dc.win, "Handle")
	trackSpan := rangeNode.W - handleNode.W
	if trackSpan <= 0 {
		trackSpan = 260
	}
	hx1, hy := view.ToPixel(handleNode.X+handleNode.W/2, handleNode.Y+handleNode.H/2)
	hx2, _ := view.ToPixel(handleNode.X+handleNode.W/2+trackSpan, handleNode.Y+handleNode.H/2)
	from = dc.events.count()
	fronts, stop = watchFront()
	call("drag", onWindow(dc.pid, dc.win, map[string]any{
		"from_x": hx1, "from_y": hy, "to_x": hx2, "to_y": hy,
	}))
	stop()
	time.Sleep(150 * time.Millisecond)
	handleEvs := dc.events.since(from)
	lastLeft := 0
	for _, ev := range handleEvs {
		if ev.Kind == "handle_move" || ev.Kind == "handle_up" {
			if v, ok := ev.Detail["left"].(float64); ok {
				lastLeft = int(v)
			}
		}
	}
	t.Logf("UCU drag Handle: final_left=%d events=%s", lastLeft, formatDragEvents(handleEvs))
	neverInFront(t, *fronts, dc.win)

	// 3. Long press (0.7s hold on a 0.5s button).
	reset()
	longNode := findPageNode(t, dc.pid, dc.win, "Long press")
	from = dc.events.count()
	call("click", onWindow(dc.pid, dc.win, map[string]any{"element": longNode.ID, "hold": 0.7}))
	longFired := dc.events.waitKind(from, "longpress", 1500*time.Millisecond)
	t.Logf("UCU hold Long press: fired=%v events=%s", longFired, formatDragEvents(dc.events.since(from)))

	// If either slider stopped early, run raw diagnostic strategies so one Windows run
	// gives all the data needed to fix Press.
	if lastRange < 85 || lastLeft < 200 {
		t.Log("--- Slider stopped early; running diagnostic strategies ---")
		for _, mode := range []string{"posted", "no_init_move", "lbutton_state", "lbutton_hold"} {
			reset()
			bringFront(t, other.pid, other.window)
			rn := findPageNode(t, dc.pid, dc.win, "Range")
			f := dc.events.count()
			runRawDrag(dc.win, rn.X+8, rn.Y+rn.H/2, rn.X+rn.W-8, rn.Y+rn.H/2, mode)
			time.Sleep(150 * time.Millisecond)
			evs := dc.events.since(f)
			val := 0
			for _, ev := range evs {
				if ev.Kind == "range_input" || ev.Kind == "range_up" {
					if s, ok := ev.Detail["value"].(string); ok {
						if v, err := strconv.Atoi(s); err == nil {
							val = v
						}
					}
				}
			}
			t.Logf("DIAG range  mode=%-13s final=%-3d events=%s", mode, val, formatDragEvents(evs))

			reset()
			bringFront(t, other.pid, other.window)
			hn := findPageNode(t, dc.pid, dc.win, "Handle")
			f = dc.events.count()
			runRawDrag(dc.win, hn.X+hn.W/2, hn.Y+hn.H/2, hn.X+hn.W/2+trackSpan, hn.Y+hn.H/2, mode)
			time.Sleep(150 * time.Millisecond)
			evs = dc.events.since(f)
			left := 0
			for _, ev := range evs {
				if ev.Kind == "handle_move" || ev.Kind == "handle_up" {
					if v, ok := ev.Detail["left"].(float64); ok {
						left = int(v)
					}
				}
			}
			t.Logf("DIAG handle mode=%-13s final=%-3d events=%s", mode, left, formatDragEvents(evs))
		}
	}

	if lastRange < 85 {
		t.Errorf("background drag on Range reached %d, want >= 85 (100)", lastRange)
	}
	if lastLeft < 200 {
		t.Errorf("background drag on Handle reached left=%d, want >= 200 (272)", lastLeft)
	}
	if !longFired {
		t.Errorf("background long press (0.7s) did not trigger longpress")
	}
}

func formatDragEvents(evs []dragEvent) string {
	if len(evs) == 0 {
		return "[]"
	}
	var parts []string
	t0 := evs[0].MS
	moves := 0
	for _, ev := range evs {
		if ev.Kind == "handle_move" {
			moves++
			if moves > 2 && moves%5 != 0 {
				continue
			}
		}
		extra := ""
		if len(ev.Detail) > 0 {
			b, _ := json.Marshal(ev.Detail)
			extra = string(b)
		}
		parts = append(parts, fmt.Sprintf("+%dms:%s%s", ev.MS-t0, ev.Kind, extra))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}
