//go:build darwin

package update

/*
#include <stdio.h>
#include <errno.h>
#include <stdlib.h>
static int ucu_swap(const char *a, const char *b) { return renamex_np(a, b, RENAME_SWAP) == 0 ? 0 : errno; }
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// errChecking: an automatic install leaves a check or download going on alone.
var errChecking = errors.New("a check for updates is running; the install is tried again later")

// ErrRolledBack means the original app is back in place and its bundled files can be read again.
var ErrRolledBack = errors.New("the old version is back")

func (u *Updater) runningAt(target string) bool {
	exe, err := os.Stat(filepath.Join(target, "Contents", "MacOS", "ucu"))
	return err == nil && u.running != nil && os.SameFile(exe, u.running)
}

// Install puts the downloaded app in place of target (the running UCU.app) and calls start,
// which hands over to the new app, of that version, and fails if it does not take over in
// time. A check going on may replace the downloaded app: wait has Install wait for it, as
// when the user asked; else it gives up, since agents may be at work by then. The app is
// first copied beside target and checked there, then the two are exchanged in one step, so
// target is always a whole app: the old one if the copy fails, the old one again if start
// fails (and that version is not installed again on its own).
func (u *Updater) Install(target string, wait bool, start func(version string) error) error {
	if wait {
		u.opMu.Lock()
	} else if !u.opMu.TryLock() {
		return errChecking
	}
	defer u.opMu.Unlock()
	v := u.Ready()
	if v == "" {
		return errors.New("no update is ready")
	}
	beside := recoveryCopy(target)
	keepRecovery := func() {
		if _, reason := u.manualRecord(); reason != "recovery" {
			u.requireManual(v, "recovery")
		}
	}
	if filepath.Clean(target) == beside {
		keepRecovery()
		return fmt.Errorf("running from the recovery copy at %s", beside)
	}
	if _, err := os.Lstat(beside); err == nil {
		// The original process can still be running from beside after an unsuccessful swap back.
		if !u.runningAt(target) {
			keepRecovery()
			return fmt.Errorf("the running app is not at %s; kept %s", target, beside)
		}
		if err := u.verify(target, u.current); err != nil {
			u.requireManual(v, "manual")
			return fmt.Errorf("cannot verify the running app; kept %s: %w", beside, err)
		}
		if err := os.RemoveAll(beside); err != nil {
			u.requireManual(v, "manual")
			return fmt.Errorf("cannot remove obsolete copy: %w", err)
		}
	}
	if err := os.Mkdir(beside, 0700); err != nil {
		if errors.Is(err, os.ErrExist) || errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS) {
			u.requireManual(v, "manual")
		}
		return fmt.Errorf("cannot reserve %s for the update (existing copies are kept): %w", beside, err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(beside)
		}
	}()
	if out, err := exec.Command("/usr/bin/ditto", u.staged(), beside).CombinedOutput(); err != nil {
		return fmt.Errorf("copying %s beside %s: %v: %s", v, target, err, strings.TrimSpace(string(out)))
	}
	if err := u.verify(beside, v); err != nil {
		return fmt.Errorf("the copy beside %s: %w", target, err)
	}
	if err := swap(beside, target); err != nil {
		if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS) {
			u.requireManual(v, "manual")
		}
		return fmt.Errorf("exchanging %s for the new version: %w", target, err)
	}
	if err := start(v); err != nil {
		if serr := swap(beside, target); serr != nil {
			keep = true
			u.requireManual(v, "recovery")
			return fmt.Errorf("%s did not take over: %w; rollback failed: %w; old app retained at %s", v, err, serr, beside)
		}
		u.drop(v)
		return fmt.Errorf("%s did not take over, %w: %w", v, ErrRolledBack, err)
	}
	u.mu.Lock()
	u.ready = ""
	u.mu.Unlock()
	_ = os.RemoveAll(u.staged())
	_ = os.Remove(u.failedPath())
	_ = os.Remove(u.manualPath())
	return nil
}

// drop forgets a version that failed to install: it is not downloaded or installed again on
// its own; a later release replaces it.
func (u *Updater) drop(v string) {
	u.mu.Lock()
	u.ready = ""
	u.mu.Unlock()
	_ = os.RemoveAll(u.staged())
	_ = os.WriteFile(u.failedPath(), []byte(v+"\n"), 0o600)
}

// swap exchanges two paths in one step (renamex_np with RENAME_SWAP, same volume).
func swap(a, b string) error {
	ca, cb := C.CString(a), C.CString(b)
	defer C.free(unsafe.Pointer(ca))
	defer C.free(unsafe.Pointer(cb))
	if errno := C.ucu_swap(ca, cb); errno != 0 {
		return syscall.Errno(errno)
	}
	return nil
}
