//go:build e2e

package control

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"ucu/internal/platform"
)

// A build for tests (-tags e2e) with UCU_COVER_REHEARSAL naming a folder covers the screen
// when a file "cover" appears there, and notes the lock in "lock" in place of locking: only
// the user can unlock again.
func init() {
	dir := os.Getenv("UCU_COVER_REHEARSAL")
	if dir == "" {
		return
	}
	var at atomic.Int64
	cover.lock = func() error {
		at.Store(time.Now().UnixNano())
		f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = fmt.Fprintf(f, "%s by %d\n", time.Now().Format(time.RFC3339Nano), os.Getpid())
		return err
	}
	cover.locked = func() bool {
		return platform.SessionLocked() || time.Since(time.Unix(0, at.Load())) < 5*time.Second
	}
	rehearse = func(c *Controller) {
		for range time.Tick(100 * time.Millisecond) {
			if os.Remove(filepath.Join(dir, "cover")) == nil {
				log.Printf("cover: rehearsal: %v", c.Cover())
			}
		}
	}
}
