//go:build e2e

package e2e

import (
	"syscall"
	"testing"
	"time"

	"ucu/internal/platform"
)

// An app on the quiet list (WeChat signs its user out when it notices such queries) is never
// asked through accessibility, also when a click or a drop first looks whose window lies over
// a point. A stopped app answers nothing, so a question to it takes until its time limit.
func TestQuietAppIsNotAsked(t *testing.T) {
	_, pid, win := launchDrop(t, originX, originY)
	x, y := win.X+win.W/2, win.Y+win.H/2
	_, _, beside := launchDrop(t, originX+win.W+40, originY)
	other := beside.ID
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGCONT) })
	asks := map[string]func(){"whose window": func() { platform.BelongsTo(pid, win.ID, other) }}
	if platform.WindowOwnerAt(x, y) == pid {
		asks["desktop item"] = func() { platform.DesktopHit(x, y) }
	} else {
		t.Log("the fixture is covered by another window: a drop on the desktop is not tried")
	}
	for name, ask := range asks {
		took := func() time.Duration { start := time.Now(); ask(); return time.Since(start) }
		platform.SetQuietApps(nil)
		if d := took(); d < 300*time.Millisecond {
			t.Errorf("%s: the stopped app was not asked though it is on no list (%v), so this shows nothing", name, d)
		}
		platform.SetQuietApps([]string{"local.ucu.e2e.evaldrop"})
		if d := took(); d > 200*time.Millisecond {
			t.Errorf("%s: a quiet app was asked (%v)", name, d)
		}
		platform.SetQuietApps(nil)
	}
}
