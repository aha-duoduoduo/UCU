//go:build darwin

package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"ucu/internal/update"
)

// takeOver: how long the new version has to answer before the old one is put back.
const takeOver = 20 * time.Second

// updateStatus is the doctor's line about updates.
func (d *daemon) updateStatus() string {
	switch {
	case d.updater == nil:
		return "Updates: not checked (not a release build)"
	case d.updater.Manual() == "recovery":
		return "Updates: previous app retained as .UCU-update.app beside UCU.app"
	case d.updater.Manual() != "":
		return "Updates: install manually; see the daemon log for details"
	case d.updater.Ready() != "":
		return "Updates: " + d.updater.Ready() + " downloaded, installed when agents are idle"
	}
	return "Updates: checked daily"
}

func (d *daemon) runInstall(bundle, _ string, ifIdle bool) bool {
	var v string
	var resumed bool
	err := d.updater.Install(bundle, !ifIdle, func(version string) error {
		v = version
		log.Printf("update: installed %s in place of %s, starting it", v, bundle)
		var err error
		resumed, err = d.handOver(v)
		return err
	})
	if err != nil {
		log.Printf("update: %v", err)
		if resumed && errors.Is(err, update.ErrRolledBack) {
			if _, err := InstallExtension(); err != nil {
				log.Printf("browser extension: %v", err)
			}
		}
		d.ctl.SetUpdate(d.updater.Ready(), d.updater.Manual())
		return false
	}
	log.Printf("update: %s took over, exiting", v)
	d.leave()
	return true
}

// handOver lets the app now at this daemon's path take its place: it stops listening, gives
// up the lock, starts the new daemon and waits for it to answer as version v. If it does
// not, the new process is ended and this daemon takes the lock and socket back.
func (d *daemon) handOver(v string) (resumed bool, err error) {
	d.offerCover() // it went up after the update began
	_ = d.ln.Close()
	unlock(d.lock)
	err = spawn(d.resident.Load())
	if err == nil {
		err = waitFor(v)
	}
	if err == nil {
		return false, nil
	}
	if pid := lockHolder(); pid > 0 && pid != os.Getpid() {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill() // the process the new daemon wrote in the lock
		}
	}
	_ = os.Remove(handoverPath())
	if !d.takeLock() {
		return false, fmt.Errorf("%w; and the lock could not be taken back", err)
	}
	if lerr := d.listen(); lerr != nil {
		return false, fmt.Errorf("%w; and the socket could not be opened again: %v", err, lerr)
	}
	go d.accept()
	return true, err
}

// waitFor waits until the daemon at the socket answers as version v.
func waitFor(v string) error {
	for deadline := time.Now().Add(takeOver); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		conn, err := net.DialTimeout("unix", SocketPath(), time.Second)
		if err != nil {
			continue
		}
		_ = conn.SetDeadline(time.Now().Add(handshake))
		var hello Response
		if json.NewEncoder(conn).Encode(Request{Op: "hello"}) == nil && json.NewDecoder(conn).Decode(&hello) == nil &&
			strings.HasPrefix(hello.Version, v+" ") {
			conn.Close()
			return nil
		}
		conn.Close()
	}
	return errors.New("the new version did not answer")
}
