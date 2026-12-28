//go:build e2e

package platform

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

// With UCU_COVER_SEEN=1 screen copies show the cover, to see what comes up above it. With
// UCU_COVER_REHEARSAL naming a folder the tray icon shows although UCU_HOME is set, and a file
// "panel" there opens the tray panel and leaves its picture as panel.png.
func init() {
	if os.Getenv("UCU_COVER_SEEN") == "1" {
		coverAffinity = wdaNone
	}
	dir := os.Getenv("UCU_COVER_REHEARSAL")
	if dir == "" {
		return
	}
	trayInTests = true
	go func() {
		for range time.Tick(200 * time.Millisecond) {
			if os.Remove(filepath.Join(dir, "panel")) != nil {
				continue
			}
			before := map[hwnd]bool{}
			for _, h := range allTopWindows() {
				before[h] = h.visible()
			}
			mygo.RunOnMain(togglePanel)
			time.Sleep(time.Second)
			for _, h := range allTopWindows() {
				if h.pid() == os.Getpid() && h.visible() && !before[h] {
					r := h.frame()
					picture, err := CaptureWindow(uint32(h), 0, 0)
					if err == nil {
						err = os.WriteFile(filepath.Join(dir, "panel.png"), picture, 0o600)
					}
					debugf("the panel: %s %v %v", h.class(), image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)), fmt.Sprint(err))
				}
			}
			mygo.RunOnMain(closePanel)
		}
	}()
}
