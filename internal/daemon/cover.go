package daemon

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	"ucu/internal/fileutil"
	"ucu/internal/platform"
)

// While the cover is up, another build taking this daemon's place (an update, a new build
// installed by hand, whose first client finds the old one) must neither show the screen nor
// lock it: this daemon stays behind, with the cover and its guard, until the new one covers
// the screen too. A daemon that ends any other way leaves the screen to the cover's watch,
// which locks it.

// successorWait is how long another daemon has to come before the screen is locked. A client
// that replaces this daemon starts one within seconds; ucu stop alone brings none.
const successorWait = 20 * time.Second

// offerLasts bounds how old an offer may be: by then its process number may be another's.
const offerLasts = installMarkerAge + 2*successorWait

// coverHandover is the file by which a daemon passes the cover on.
type coverHandover struct {
	From   int                   `json:"from"` // the daemon that leaves
	Agents []platform.CoverAgent `json:"agents"`
	Taken  int                   `json:"taken,omitempty"` // the daemon that covers the screen now
}

func handoverPath() string { return filepath.Join(Dir(), "cover-handover") }

func readHandover() (h coverHandover, ok bool) {
	b, err := os.ReadFile(handoverPath())
	return h, err == nil && json.Unmarshal(b, &h) == nil
}

func (h coverHandover) write() error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return fileutil.WriteWhole(handoverPath(), b)
}

// offerCover lets the daemon that comes next take the cover, if it is up.
func (d *daemon) offerCover() {
	if agents, up := d.ctl.CoverState(); up {
		if err := (coverHandover{From: os.Getpid(), Agents: agents}).write(); err != nil {
			log.Printf("cover: %v", err)
		}
	}
}

// leave ends the daemon for another to take its place.
func (d *daemon) leave() {
	if !d.ctl.Covered() {
		d.stop()
		return
	}
	d.leaving.Do(func() {
		log.Printf("cover: staying behind it until another UCU covers the screen")
		if h, ok := readHandover(); !ok || h.From != os.Getpid() { // else offered already (handOver), and maybe taken
			d.offerCover()
		}
		d.stopped.Store(true)
		d.cancelBrowserSetup()
		_ = d.ln.Close()
		d.dropConnections() // the clients connect again, to the new daemon
		platform.KeyReleaseAll()
		unlock(d.lock)
		go d.awaitSuccessor()
	})
}

// awaitSuccessor ends this daemon once another covers the screen, or the screen is locked.
func (d *daemon) awaitSuccessor() {
	marker, installing, locking := installMarkerPath(), false, false
	for end := time.Now().Add(successorWait); ; time.Sleep(50 * time.Millisecond) {
		if !d.ctl.Covered() { // locked: nothing is left to hand over
			_ = os.Remove(handoverPath())
			d.stop()
			return
		}
		if h, ok := readHandover(); ok && h.From == os.Getpid() && h.Taken > 0 && h.Taken == lockHolder() && d.ctl.YieldCover() {
			log.Printf("cover: process %d covers the screen now", h.Taken)
			d.stop()
			return
		}
		switch {
		case installInProgress(marker): // Windows: a silent installer starts no daemon itself
			installing, end = true, time.Now().Add(successorWait)
		case installing:
			installing = false
			if !locked() {
				if err := spawn(d.resident.Load()); err != nil {
					log.Printf("cover: starting the new UCU: %v", err)
				}
			}
		case !locking && time.Now().After(end):
			locking = true
			d.ctl.LockCover("no other UCU came to cover it")
		}
	}
}

// During a Mac update the old menu can still put the cover up while waiting for
// this daemon to answer. Only then does the old daemon offer it in leave.
func (d *daemon) takeCover() {
	info, err := os.Stat(handoverPath())
	if err == nil {
		d.acceptCover(info)
	} else if os.IsNotExist(err) && d.updater != nil && d.updater.AutoInstall() {
		go func() {
			for until := time.Now().Add(successorWait + time.Second); time.Now().Before(until); {
				time.Sleep(200 * time.Millisecond)
				if d.stopped.Load() {
					return
				}
				if info, err := os.Stat(handoverPath()); err == nil {
					d.acceptCover(info)
					return
				}
			}
		}()
	}
}

func (d *daemon) acceptCover(info os.FileInfo) {
	h, ok := readHandover()
	if h.From == os.Getpid() {
		return
	}
	if !ok || h.Taken != 0 || time.Since(info.ModTime()) > offerLasts || platform.AwaitExit(h.From, 0) {
		_ = os.Remove(handoverPath())
		return
	}
	if err := d.ctl.TakeCover(h.Agents); err != nil {
		log.Printf("cover: %v", err)
		return
	}
	h.Taken = os.Getpid()
	if err := h.write(); err != nil {
		log.Printf("cover: %v", err)
		return
	}
	log.Printf("cover: took it over from process %d", h.From)
	alone := func(limit time.Duration) bool {
		if !platform.AwaitExit(h.From, limit) {
			return false
		}
		platform.CoverAlone()
		_ = os.Remove(handoverPath())
		return true
	}
	// At startup, wait at most two seconds before accepting calls. An updating
	// predecessor waits for an answer here before it can exit.
	if !alone(2 * time.Second) {
		go alone(2 * successorWait)
	}
}
