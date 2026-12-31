package daemon

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"sync"
	"time"

	"ucu/internal/platform"
)

type commandSession struct {
	ctx   context.Context
	calls sync.WaitGroup
}

// Check the start time at each hop: a short-lived shell's PID may already belong to a new process.
func (d *daemon) commandCall(parent int, called int64, name string, stop context.CancelFunc) (string, func()) {
	var started int64
	for {
		var next int
		next, started = processInfo(parent)
		if parent <= 1 || started == 0 || started > called {
			id := "cli-" + rand.Text()
			return id, func() { d.eng.EndCommandSession(id) }
		}
		if !platform.CommandWrapper(parent) {
			break
		}
		parent, called = next, started
	}
	id := fmt.Sprintf("cli-%d-%d-%s", parent, started, url.PathEscape(name))
	d.commandMu.Lock()
	defer d.commandMu.Unlock()
	if d.commands == nil {
		d.commands = make(map[string]*commandSession)
	}
	s := d.commands[id]
	if s == nil {
		ctx, cancel := context.WithCancel(context.Background())
		s = &commandSession{ctx: ctx}
		d.commands[id] = s
		go func() {
			for !d.stopped.Load() {
				time.Sleep(time.Second)
				if _, now := processInfo(parent); now != started {
					break
				}
			}
			d.commandMu.Lock()
			delete(d.commands, id)
			d.commandMu.Unlock()
			cancel()
			s.calls.Wait()
			d.eng.EndCommandSession(id)
		}()
	}
	s.calls.Add(1)
	unregister := context.AfterFunc(s.ctx, stop)
	return id, func() {
		unregister()
		s.calls.Done()
	}
}
