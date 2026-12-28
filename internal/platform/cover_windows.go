package platform

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The cover (see cover.m) on Windows: black layered windows the pointer goes through, which
// Windows itself leaves out of screen copies, and low-level hooks for the input. Chromium
// passes over windows of these styles when it decides whether its own are hidden.

var (
	magnification = windows.NewLazySystemDLL("magnification.dll")
	wtsapi32      = windows.NewLazySystemDLL("wtsapi32.dll")

	procSetLayeredWindowAttributes  = user32.NewProc("SetLayeredWindowAttributes")
	procLockWorkStation             = user32.NewProc("LockWorkStation")
	procUnhookWindowsHookEx         = user32.NewProc("UnhookWindowsHookEx")
	procSetTimer                    = user32.NewProc("SetTimer")
	procKillTimer                   = user32.NewProc("KillTimer")
	procSetWinEventHook             = user32.NewProc("SetWinEventHook")
	procUnhookWinEvent              = user32.NewProc("UnhookWinEvent")
	procGetStockObject              = gdi32.NewProc("GetStockObject")
	procSetThreadExecutionState     = kernel32.NewProc("SetThreadExecutionState")
	procMagInitialize               = magnification.NewProc("MagInitialize")
	procMagUninitialize             = magnification.NewProc("MagUninitialize")
	procMagSetFullscreenColorEffect = magnification.NewProc("MagSetFullscreenColorEffect")
	procMagShowSystemCursor         = magnification.NewProc("MagShowSystemCursor")
	procWTSQuerySessionInformationW = wtsapi32.NewProc("WTSQuerySessionInformationW")
	procWTSFreeMemory               = wtsapi32.NewProc("WTSFreeMemory")
	coverMouseHook, coverKeyHook    uintptr
	coverMouseProc                  = syscall.NewCallback(coverMouse)
	coverKeyProc                    = syscall.NewCallback(coverKey)
	coverWndProc                    = syscall.NewCallback(coverWindow)
	coverEventProc                  = syscall.NewCallback(coverEvent)
	coverClass                      *uint16
	coverTicks                      int // of the timer, on the cover's thread
	coverWindows                    []hwnd
	coverAffinity                   uintptr = wdaExcludeCapture // changed by cover_rehearsal_windows.go only
)

// coverState is read from other threads.
var coverState struct {
	thread           atomic.Uint32
	window           atomic.Uintptr // a cover window, for the cursors to stay below; 0 when there is none
	last             atomic.Int64   // Unix nanoseconds of the last input that is not UCU's
	known            atomic.Uint32  // GetTickCount at the last input UCU sent or the hooks saw
	escape, guarding atomic.Bool
	broken           atomic.Bool
}

const (
	wmCoverQuit  = 0x0400 + 77
	wmCoverDraw  = 0x0400 + 78
	wmCoverAlone = 0x0400 + 79

	coverFrameTimer = 2
	coverBlackTimer = 3
)

func tickCount() uint32 {
	t, _, _ := procGetTickCount.Call()
	return uint32(t)
}

// lastInput is when the last input of all was, UCU's too, as GetTickCount tells time.
func lastInput() uint32 {
	info := struct{ size, time uint32 }{size: 8}
	procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&info)))
	return info.time
}

// coverSending is held while UCU sends input and until that is noted.
var coverSending sync.Mutex

// coverBeforeSend looks for input no hook saw, as what UCU sends next would hide it, and
// returns what to do once that is sent.
func coverBeforeSend() (sent func()) {
	if coverState.thread.Load() == 0 {
		return func() {}
	}
	coverSending.Lock()
	coverLook()
	return func() {
		coverState.known.Store(lastInput())
		coverSending.Unlock()
	}
}

// coverLook looks for input that neither UCU sent nor a hook saw. With coverSending held.
func coverLook() {
	if at := lastInput(); int32(at-coverState.known.Load()) > 0 {
		coverState.known.Store(at)
		coverInput("input no hook saw")
	}
}

func coverInput(why string) {
	coverState.last.Store(time.Now().UnixNano())
	if coverState.guarding.Load() {
		coverBreak(why)
	}
}

func coverBreak(why string) {
	if !coverState.broken.Swap(true) {
		coverBroke(why)
	}
}

// CoverShow puts black windows over every display, keeps the computer and its displays
// awake and starts watching for input that is not UCU's own, with guarding
// as after CoverGuard.
func CoverShow(guarding bool) error {
	if !CanLock() {
		return errors.New("the policy of this computer does not let it be locked") // the cover would never end
	}
	screens, err := Screens()
	if err != nil {
		return err
	}
	coverState.escape.Store(false)
	coverState.guarding.Store(guarding)
	coverState.broken.Store(false)
	coverState.last.Store(time.Now().UnixNano())
	coverState.known.Store(tickCount())
	ready := make(chan error, 1)
	go coverThread(screens, ready)
	if err := <-ready; err != nil {
		return err
	}
	if now, err := Screens(); err != nil || !slices.Equal(now, screens) { // changed before the windows were there to be told
		coverBreak("the displays changed")
	}
	return nil
}

// CoverGuard has the next input that is not UCU's own reported to CoverBroken, once.
func CoverGuard() { coverState.guarding.Store(true) }

// CoverQuiet is how long there has been no such input, and whether Escape was pressed since
// the cover went up.
func CoverQuiet() (quiet time.Duration, escape bool) {
	return time.Since(time.Unix(0, coverState.last.Load())), coverState.escape.Load()
}

// CoverHide takes the cover away and lets the computer sleep again.
func CoverHide() {
	coverState.guarding.Store(false)
	if t := coverState.thread.Load(); t != 0 {
		procPostThreadMessageW.Call(uintptr(t), wmCoverQuit, 0, 0)
	}
	for coverState.thread.Load() != 0 {
		time.Sleep(10 * time.Millisecond)
	}
}

func coverThread(screens []Screen, ready chan error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer coverState.thread.Store(0) // last of all: CoverHide waits for it, and the next cover may follow at once
	const (
		esContinuous, esSystem, esDisplay = 0x80000000, 1, 2
		whKeyboardLL, whMouseLL           = 13, 14
		eventForeground, eventShow        = 0x0003, 0x8002
		outOfContext                      = 0
	)
	mod, _, _ := procGetModuleHandleW.Call(0)
	coverKeyHook, _, _ = procSetWindowsHookExW.Call(whKeyboardLL, coverKeyProc, mod, 0)
	coverMouseHook, _, _ = procSetWindowsHookExW.Call(whMouseLL, coverMouseProc, mod, 0)
	unhook := func() {
		procUnhookWindowsHookEx.Call(coverKeyHook)
		procUnhookWindowsHookEx.Call(coverMouseHook)
	}
	if coverKeyHook == 0 || coverMouseHook == 0 {
		unhook()
		ready <- errors.New("Windows does not let UCU watch the keyboard and mouse")
		return
	}
	defer unhook()
	procSetThreadExecutionState.Call(esContinuous | esSystem | esDisplay)
	defer procSetThreadExecutionState.Call(esContinuous)
	procMagInitialize.Call()
	defer procMagUninitialize.Call()
	coverTicks, coverWindows = 0, nil
	defer func() {
		procMagShowSystemCursor.Call(1)
		coverUndraw()
		for _, h := range coverWindows {
			procDestroyWindow.Call(uintptr(h))
		}
		blackout(false) // last: the drawings show their own colors without it
	}()
	black := blackout(true)
	if !black && !coverState.guarding.Load() { // a cover taken over gets it when the other process ends: see CoverAlone
		ready <- errors.New("Windows did not turn the picture black")
		return
	}
	for _, s := range screens {
		h := coverPanel(s)
		if h == 0 {
			ready <- errors.New("a display could not be covered")
			return
		}
		coverWindows = append(coverWindows, h)
	}
	if timer, _, _ := procSetTimer.Call(uintptr(coverWindows[0]), 1, 100, 0); timer == 0 {
		ready <- errors.New("Windows gave the cover no timer")
		return
	}
	if !black {
		procSetTimer.Call(uintptr(coverWindows[0]), coverBlackTimer, 10, 0)
	}
	procMagShowSystemCursor.Call(0)
	for _, e := range []uintptr{eventForeground, eventShow} {
		if hook, _, _ := procSetWinEventHook.Call(e, e, 0, coverEventProc, 0, 0, outOfContext); hook != 0 {
			defer procUnhookWinEvent.Call(hook)
		}
	}
	coverState.window.Store(uintptr(coverWindows[0]))
	defer coverState.window.Store(0)
	coverState.thread.Store(windows.GetCurrentThreadId())
	ready <- nil
	var msg struct {
		h       hwnd
		message uint32
		rest    [40]byte
	}
	for {
		if r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0); int32(r) <= 0 || msg.message == wmCoverQuit {
			return
		}
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// coverPanel is the cover of one display, 0 when Windows refuses it.
func coverPanel(s Screen) hwnd {
	const blackBrush, lwaAlpha = 4, 2
	if coverClass == nil {
		coverClass = utf16Ptr("UCUCover")
		brush, _, _ := procGetStockObject.Call(blackBrush)
		wc := wndClassEx{proc: coverWndProc, className: coverClass, bg: brush}
		wc.size = uint32(unsafe.Sizeof(wc))
		wc.instance, _, _ = procGetModuleHandleW.Call(0)
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	}
	h, _, _ := procCreateWindowExW.Call(wsExLayered|wsExTransparent|wsExNoActivate|wsExToolWindow|wsExTopmost,
		uintptr(unsafe.Pointer(coverClass)), 0, wsPopup, uintptr(int32(s.X)), uintptr(int32(s.Y)), uintptr(int32(s.W)), uintptr(int32(s.H)), 0, 0, 0, 0)
	if h == 0 {
		return 0
	}
	if ok, _, _ := procSetLayeredWindowAttributes.Call(h, 0, 255, lwaAlpha); ok == 0 { // it would never show
		procDestroyWindow.Call(h)
		return 0
	}
	procSetWindowDisplayAffinity.Call(h, coverAffinity)
	procShowWindow.Call(h, swShowNoActivate)
	return hwnd(h)
}

func coverWindow(h, msg, w, l uintptr) uintptr {
	const wmDisplayChange, wmTimer = 0x007E, 0x0113
	switch msg {
	case wmDisplayChange:
		coverBreak("the displays changed") // before the guard too: a new one has no cover
	case wmTimer:
		switch w {
		case coverFrameTimer:
			coverFrame()
		case coverBlackTimer:
			coverBlacken(h)
		default:
			coverTick()
		}
		return 0
	case wmCoverDraw:
		coverRedraw()
		return 0
	case wmCoverAlone:
		for end := time.Now().Add(time.Second); !coverBlacken(h); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				coverBreak("Windows did not turn the picture black")
				break
			}
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(h, msg, w, l)
	return r
}

// coverBlacken turns the picture black for a cover taken over, once Windows lets it.
func coverBlacken(h uintptr) bool {
	if !blackout(true) {
		return false
	}
	procKillTimer.Call(h, coverBlackTimer)
	procMagShowSystemCursor.Call(0)
	return true
}

// coverTick looks, ten times a second, for what tells nobody.
func coverTick() {
	stayOnTop()
	if ScreenLocked() && !SessionLocked() {
		coverInput("Windows asks for an administrator") // in plain sight, for anyone to answer
	}
	// Input for a window of higher integrity, and touch, reach no hook of UCU's; the time of
	// the last input tells of them all. Nothing keeps such input from the window: a key typed
	// while an administrator's program was in front went into it, and the lock came after
	// (2026-12-28).
	coverTicks++
	if !coverSending.TryLock() { // what UCU sends looks first; waiting here could hold up its SendInput, which waits for the hooks of this thread
		return
	}
	defer coverSending.Unlock()
	coverLook()
	// Keeping the display on stops neither the screen saver nor the lock a company sets
	// after some idle time; input does.
	if coverTicks >= 300 && UserIdleSeconds() > 20 {
		coverTicks = 0
		sendInputs(mouseEvent(mouseMove, 0))
		coverState.known.Store(lastInput())
	}
}

func coverEvent(hook uintptr, event uint32, h hwnd, object, child int32, thread, at uint32) uintptr {
	if object == 0 {
		stayOnTop()
	}
	return 0
}

// stayOnTop keeps the cover above windows that came up since, for the clock and the marks to
// show. Those of a higher band (notifications, the Start menu) stay above any window UCU can
// make; blackout hides them.
func stayOnTop() {
	left, drawings := len(coverWindows), coverDrawings()
	for _, h := range allTopWindows() {
		if slices.Contains(coverWindows, h) {
			if left--; left == 0 {
				return
			}
		} else if r := h.rect(); !slices.Contains(drawings, h) && h.visible() && !h.cloaked() && r.Right-r.Left > 1 && r.Bottom-r.Top > 1 {
			break
		}
	}
	after := ^uintptr(0)                                  // topmost
	for _, h := range append(drawings, coverWindows...) { // each below the last: the black never comes over the drawings
		procSetWindowPos.Call(uintptr(h), after, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoActivate)
		after = uintptr(h)
	}
}

// keyGain is how much brighter a pixel gets for each step its color is nearer to magenta.
const keyGain = 4

// blackout turns everything on every display black, whatever its band, except what the cover
// draws: only full magenta gets through, as white, and what is near it, as grey (keyed).
// It is on for as long as the cover is. Turned on only once a notification had come up, it
// was up to 90 ms late, and the text could be read (2026-12-28). Copies of the screen are
// black too, those of one window are not.
func blackout(on bool) bool {
	var m [25]float32 // a row for each of red, green, blue, alpha and 1; a column for what they add to
	m[18], m[24] = 1, 1
	for c := range 3 {
		if on { // keyGain * (red - green + blue - 2) + 1
			m[c], m[5+c], m[10+c], m[20+c] = keyGain, -keyGain, keyGain, 1-2*keyGain
		} else {
			m[6*c] = 1
		}
	}
	ok, _, _ := procMagSetFullscreenColorEffect.Call(uintptr(unsafe.Pointer(&m[0])))
	return ok != 0
}

// keyed is the green of the color, with red and blue full, that blackout shows as grey v.
func keyed(v byte) byte { return byte((255 - int(v) + keyGain - 1) / keyGain) }

type mouseLLHook struct {
	at          point
	data, flags uint32
	time        uint32
	extra       uintptr
}

func coverMouse(code int, wParam uintptr, m *mouseLLHook) uintptr {
	const wmLButtonUp, wmRButtonUp, wmMButtonUp, wmXButtonUp = 0x0202, 0x0205, 0x0208, 0x020C
	if code >= 0 {
		coverState.known.Store(tickCount())
		if m.extra != inputMark {
			coverInput("mouse input")
			switch wParam { // releases go on, as on the Mac
			case wmLButtonUp, wmRButtonUp, wmMButtonUp, wmXButtonUp:
			default:
				return 1
			}
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, uintptr(code), wParam, uintptr(unsafe.Pointer(m)))
	return r
}

func coverKey(code int, wParam uintptr, k *kbdLLHook) uintptr {
	const vkEscape, up = 0x1B, 0x80 // LLKHF_UP
	if code >= 0 {
		coverState.known.Store(tickCount())
		if k.extra != inputMark {
			if k.vk == vkEscape && k.flags&up == 0 {
				coverState.escape.Store(true)
			}
			coverInput("keyboard input")
			if k.flags&up == 0 {
				return 1
			}
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, uintptr(code), wParam, uintptr(unsafe.Pointer(k)))
	return r
}

// LockScreen locks the screen at once.
func LockScreen() error {
	if r, _, err := procLockWorkStation.Call(); r == 0 {
		return err
	}
	return nil
}

// SessionLocked reports whether the user has to sign in again. Unlike ScreenLocked it is
// false for the secure desktop of an administrator prompt.
func SessionLocked() bool {
	const currentSession, infoEx, locked = 0xFFFFFFFF, 25, 0
	var info *struct {
		level   uint32
		_       uint32 // the union holds 64-bit times
		session uint32
		state   uint32
		flags   int32
	}
	var n uint32
	if r, _, _ := procWTSQuerySessionInformationW.Call(0, currentSession, infoEx, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&n))); r == 0 {
		return false
	}
	defer procWTSFreeMemory.Call(uintptr(unsafe.Pointer(info)))
	return info.level == 1 && info.flags == locked
}

// CanLock is false under the policy that takes Lock away; LockWorkStation fails then.
func CanLock() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Policies\System`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer key.Close()
	v, _, err := key.GetIntegerValue("DisableLockWorkstation")
	return err != nil || v == 0
}

// StartApart starts a program that does not end with this one: outside the job of the
// terminal UCU may have been started from, as a child of the shell where the job allows no
// leaving.
func StartApart(in *os.File, exe string, args ...string) (*exec.Cmd, error) {
	const flags = windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP
	ways := []*syscall.SysProcAttr{{CreationFlags: flags | windows.CREATE_BREAKAWAY_FROM_JOB}}
	if shell, err := ShellProcess(); err == nil {
		defer windows.CloseHandle(shell)
		ways = append(ways, &syscall.SysProcAttr{CreationFlags: flags, ParentProcess: syscall.Handle(shell)})
	}
	var err error
	for _, way := range ways {
		cmd := exec.Command(exe, args...)
		cmd.Stdin, cmd.SysProcAttr = in, way
		if err = cmd.Start(); err == nil {
			return cmd, nil
		}
	}
	return nil, err
}

// ShellProcess opens the shell of the user's session (File Explorer), to start a process as
// its child, which takes its rights.
func ShellProcess() (windows.Handle, error) {
	win := windows.GetShellWindow()
	if win == 0 {
		return 0, errors.New("no shell is running")
	}
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(win, &pid); err != nil {
		return 0, err
	}
	return windows.OpenProcess(windows.PROCESS_CREATE_PROCESS|windows.PROCESS_DUP_HANDLE, false, pid)
}

// CoverAlone: the other process that covered the screen too has gone. While it had the
// picture black Windows let no other process do so (Windows 11, 2026-12-28); now it has to,
// or the screen is locked.
func CoverAlone() {
	if h := coverState.window.Load(); h != 0 {
		if ok, _, _ := procPostMessageW.Call(h, wmCoverAlone, 0, 0); ok == 0 {
			coverBreak("the cover could not be told to turn the picture black")
		}
	}
}

// AwaitExit waits up to limit for a process, this one's child or not, and reports whether it
// has gone.
func AwaitExit(pid int, limit time.Duration) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return !errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(h)
	r, _ := windows.WaitForSingleObject(h, uint32(limit.Milliseconds()))
	return r == windows.WAIT_OBJECT_0
}
