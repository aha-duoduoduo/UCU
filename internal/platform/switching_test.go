package platform

import (
	"sync/atomic"
	"testing"
	"time"
)

// Guards WatchSwitching when the poller is already running: a sticky GetAsyncKeyState bit
// from UCU's own prior synthetic click must be flushed before the new watcher's start time
// so it does not falsely look like a manual user switch, while earlier watchers still see it
// and later real user switches still trigger the new watcher.
func TestWatchSwitchingFlushesPriorStickyInput(t *testing.T) {
	orig := readSwitchInput
	t.Cleanup(func() {
		switching.Lock()
		readSwitchInput = orig
		switching.until = time.Time{}
		switching.last = time.Time{}
		switching.returned = time.Time{}
		switching.Unlock()
	})

	var sticky atomic.Bool
	switching.Lock()
	readSwitchInput = func() (bool, bool) {
		return sticky.Swap(false), false
	}
	switching.last = time.Time{}
	switching.returned = time.Time{}
	switching.Unlock()

	earlier := WatchSwitching(200 * time.Millisecond)
	time.Sleep(2 * time.Millisecond)

	// Sticky bit left over from a foreground synthetic click right before guardFocus starts.
	sticky.Store(true)
	fresh := WatchSwitching(200 * time.Millisecond)

	if !earlier() {
		t.Fatal("earlier watcher missed input that occurred before the new watcher started")
	}
	if fresh() {
		t.Fatal("new watcher falsely treated a prior sticky key state as a user switch")
	}

	// A real user switch after WatchSwitching started must still be detected.
	time.Sleep(2 * time.Millisecond)
	sticky.Store(true)
	if !fresh() {
		t.Fatal("new watcher missed a subsequent user switch")
	}
}
