//go:build darwin

package platform

/*
#include <stdlib.h>
#include "bridge.h"
*/
import "C"

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// CoverShow puts black windows over every display, keeps the computer and its displays
// awake and starts watching for input that is not UCU's own, with guarding
// as after CoverGuard.
func CoverShow(guarding bool) error {
	var cerr *C.char
	if C.ucu_cover_show(cbool(guarding), &cerr) == 0 {
		return takeError(cerr, "the screen could not be covered")
	}
	return nil
}

// CoverGuard has the next input that is not UCU's own reported to CoverBroken, once.
func CoverGuard() { C.ucu_cover_guard() }

// CoverQuiet is how long there has been no such input, and whether Escape was pressed since
// the cover went up.
func CoverQuiet() (quiet time.Duration, escape bool) {
	var esc C.int
	s := C.ucu_cover_quiet(&esc)
	return time.Duration(float64(s) * float64(time.Second)), esc != 0
}

// CoverHide takes the cover away and lets the computer sleep again.
func CoverHide() { C.ucu_cover_hide() }

// CanLock reports whether this macOS has the lock LockScreen calls.
func CanLock() bool { return C.ucu_can_lock() != 0 }

// LockScreen locks the screen at once.
func LockScreen() error {
	if C.ucu_lock_screen() == 0 {
		return errors.New("macOS did not lock the screen")
	}
	return nil
}

// StartApart starts a program that does not end with this one.
func StartApart(in *os.File, exe string, args ...string) (*exec.Cmd, error) {
	cmd := exec.Command(exe, args...)
	cmd.Stdin, cmd.SysProcAttr = in, &syscall.SysProcAttr{Setsid: true}
	return cmd, cmd.Start()
}

// CoverDraw shows the time and the agents on the cover.
func CoverDraw(agents []CoverAgent, now time.Time) {
	screens, err := Screens()
	if err != nil || len(screens) == 0 {
		return
	}
	b, _ := json.Marshal(layCover(screens[0], agents, now))
	c, free := cstr(string(b))
	defer free()
	C.ucu_cover_draw(c)
}

// CoverAlone: the other process that covered the screen too has gone.
func CoverAlone() {}

// AwaitExit waits up to limit for a process, this one's child or not, and reports whether it
// has gone.
func AwaitExit(pid int, limit time.Duration) bool {
	for end := time.Now().Add(limit); ; time.Sleep(20 * time.Millisecond) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
		if !time.Now().Before(end) {
			return false
		}
	}
}
