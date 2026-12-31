package control

import (
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"ucu/internal/fileutil"
	"ucu/internal/platform"
)

// The cover: the user leaves, agents go on working, and passers-by see black screens. The
// screen is not locked meanwhile, as nothing can be seen or operated on a locked one, so
// the first touch of the keyboard or mouse locks it. Only the user puts it up, from the
// menu bar panel (tray on Windows); no tool or command does, and none takes it away.

const (
	coverSettle = 3 * time.Second  // without input after the cover went up, until a touch locks
	coverArm    = 15 * time.Second // the longest that waits: something that never rests must not leave the computer unguarded
)

// coverLocking is set from the touch until the screen is locked: agents stop at once.
var coverLocking atomic.Bool

// coverParts are what the cover is made of; tests replace the lock, which only the user
// can undo.
type coverParts struct {
	show   func(guarding bool) error
	draw   func([]platform.CoverAgent, time.Time)
	guard  func()
	quiet  func() (time.Duration, bool)
	broken <-chan string
	hide   func()
	lock   func() error
	locked func() bool
	watch  func() (done func(), err error)
}

var cover = coverParts{
	show: platform.CoverShow, draw: platform.CoverDraw, guard: platform.CoverGuard, quiet: platform.CoverQuiet, broken: platform.CoverBroken,
	hide: platform.CoverHide, lock: platform.LockScreen, locked: platform.SessionLocked, watch: startCoverWatch,
}

// rehearse is set in builds for tests only (cover_rehearsal.go).
var rehearse func(*Controller)

// Covered reports whether the cover is up: the daemon neither updates nor exits then.
func (c *Controller) Covered() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.coverUp
}

// Cover puts the cover up, and returns when it is. It ends with the screen locked, or with
// Escape in its first seconds.
func (c *Controller) Cover() error { return c.raiseCover(false) }

// TakeCover puts the cover up for another daemon that has it up and leaves, showing its
// agents though their connections ended with it. It guards from the start, as the user has
// left: input between the two would reach neither. When it cannot, it locks the screen, as
// agents would go on here without the cover being known.
func (c *Controller) TakeCover(agents []platform.CoverAgent) error {
	c.noteCoverAgents(agents)
	return c.raiseCover(true)
}

// CoverState reports whether the cover is up, and what another daemon needs to take it. The
// agents stay on it though their connections end.
func (c *Controller) CoverState() (agents []platform.CoverAgent, up bool) {
	if !c.Covered() {
		return nil, false
	}
	agents = c.coverAgents()
	c.noteCoverAgents(agents)
	return agents, true
}

// coverSession starts the names of the sessions noteCoverAgents makes up.
const coverSession = "cover "

func (c *Controller) noteCoverAgents(agents []platform.CoverAgent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, a := range agents {
		u := &using{agent: a.Name}
		if a.Working {
			u.last = time.Now()
		}
		c.using[coverSession+a.Name] = u
	}
}

// coverEnd ends the cover: the screen is locked, or, with yield, another daemon covers it.
type coverEnd struct {
	why   string
	yield chan struct{} // closed once the cover's watch knows
}

// LockCover locks the screen as a touch does.
func (c *Controller) LockCover(why string) {
	select {
	case c.coverEnds <- coverEnd{why: why}:
	default:
	}
}

// YieldCover leaves the screen to another daemon that covers it now. This one's windows stay
// until it exits, which has to follow. False when the screen is being locked instead.
func (c *Controller) YieldCover() bool {
	end := coverEnd{yield: make(chan struct{})}
	select {
	case c.coverEnds <- end:
	default:
		return false
	}
	for {
		select {
		case <-end.yield:
			return true
		case <-time.After(50 * time.Millisecond):
			if !c.Covered() {
				return false
			}
		}
	}
}

func (c *Controller) raiseCover(guarding bool) error {
	c.mu.Lock()
	if c.coverUp {
		c.mu.Unlock()
		return nil
	}
	c.coverUp = true
	c.mu.Unlock()
	uncovered := func() {
		c.mu.Lock()
		c.coverUp = false
		maps.DeleteFunc(c.using, func(session string, _ *using) bool { return strings.HasPrefix(session, coverSession) })
		c.mu.Unlock()
	}
	select { // left from the last time
	case <-cover.broken:
	default:
	}
	select {
	case <-c.coverEnds:
	default:
	}
	done, err := cover.watch()
	failed := func() {
		if guarding { // TakeCover
			lockFor("the cover could not be taken over")
		}
	}
	if err != nil {
		failed()
		uncovered()
		return err
	}
	if err := cover.show(guarding); err != nil {
		failed()
		done()
		uncovered()
		return err
	}
	go func() {
		over := make(chan struct{})
		defer close(over)
		go c.drawCover(over)
		off, end := false, coverEnd{}
		if !guarding {
			off, end.why = settled()
			if !off && end.why == "" {
				cover.guard()
			}
		}
		if !off && end.why == "" {
			end = c.waitTouch()
		}
		if end.yield != nil {
			done()
			close(end.yield)
			return
		}
		defer uncovered()
		defer done()
		if end.why != "" {
			lockFor(end.why)
		}
		cover.hide()
	}()
	return nil
}

// coverWorking is how long after its last call an agent still counts as working: between two
// calls it thinks.
const coverWorking = 10 * time.Second

// using is what the cover shows of one session: the agent and when it last called a tool.
type using struct {
	agent string
	calls int
	last  time.Time
}

// CallBegins and CallEnds tell the cover which agents work.
func (c *Controller) CallBegins(session, client string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := c.using[session]
	if u == nil {
		u = &using{}
		c.using[session] = u
	}
	u.agent = strings.ToLower(Display(client))
	u.calls++
}

func (c *Controller) CallEnds(session string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if u := c.using[session]; u != nil {
		u.calls--
		u.last = time.Now()
	}
}

// coverOrder is the order agents are shown in, as in the window.
var coverOrder = []string{"claude code", "codex", "antigravity", "pi"}

// coverAgents is one entry for each agent connected that has used UCU. Which app it works in
// is left out: passers-by read it.
func (c *Controller) coverAgents() []platform.CoverAgent {
	c.mu.Lock()
	defer c.mu.Unlock()
	asking := map[string]bool{}
	for _, r := range c.waiting {
		asking[r.session] = true
		for _, s := range r.askers {
			asking[s] = true
		}
	}
	var out []platform.CoverAgent
	for _, name := range coverOrder {
		a := platform.CoverAgent{Name: name}
		found := false
		for session, u := range c.using {
			if u.agent == name {
				found = true
				a.Working = a.Working || u.calls > 0 || time.Since(u.last) < coverWorking
				a.Asking = a.Asking || asking[session]
			}
		}
		if found {
			out = append(out, a)
		}
	}
	return out
}

// drawCover keeps what the cover shows as it is now, until the cover goes.
func (c *Controller) drawCover(over <-chan struct{}) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	var agents []platform.CoverAgent
	minute := time.Time{}
	for {
		now := time.Now()
		if a, m := c.coverAgents(), now.Truncate(time.Minute); !m.Equal(minute) || !slices.Equal(a, agents) {
			agents, minute = a, m
			cover.draw(a, now)
		}
		select {
		case <-over:
			return
		case <-tick.C:
		}
	}
}

// settled waits for the user's hands to leave the keyboard and mouse. It says whether Escape
// called the cover off, or why the screen is to be locked already: a new display has no cover.
func settled() (off bool, why string) {
	for start := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		select {
		case why := <-cover.broken:
			return false, why
		default:
		}
		quiet, escape := cover.quiet()
		if escape || quiet >= coverSettle || time.Since(start) >= coverArm {
			return escape, ""
		}
	}
}

// waitTouch waits for the user to come back, and says how; nothing when the screen was
// locked some other way.
func (c *Controller) waitTouch() coverEnd {
	for tick := time.NewTicker(time.Second); ; {
		select {
		case why := <-cover.broken:
			tick.Stop()
			return coverEnd{why: why}
		case end := <-c.coverEnds:
			tick.Stop()
			return end
		case <-tick.C:
			if cover.locked() {
				tick.Stop()
				return coverEnd{}
			}
		}
	}
}

// lockFor locks the screen, with agents stopped meanwhile.
func lockFor(why string) {
	log.Printf("cover: locking the screen: %s", why)
	coverLocking.Store(true)
	defer coverLocking.Store(false)
	lockScreen()
}

// lockScreen returns once the screen is locked, however often it takes. The cover stays up
// and keeps input from the apps until then.
func lockScreen() {
	for {
		if err := cover.lock(); err != nil {
			log.Printf("cover: %v", err)
		}
		for until := time.Now().Add(3 * time.Second); time.Now().Before(until); time.Sleep(50 * time.Millisecond) {
			if cover.locked() {
				time.Sleep(time.Second) // the lock screen fades in over what was there
				return
			}
		}
	}
}

// CoverWatchCommand runs CoverWatch in a process of its own.
const CoverWatchCommand = "cover-watch"

// startCoverWatch starts the process that locks the screen should this one end while the
// cover is up: the computer would be left unlocked with everything showing.
func startCoverWatch() (func(), error) {
	exe, err := fileutil.Executable()
	if err != nil {
		return nil, err
	}
	start := func() (*os.File, <-chan error, error) {
		out, in, err := os.Pipe()
		if err != nil {
			return nil, nil, err
		}
		cmd, err := platform.StartApart(out, exe, CoverWatchCommand)
		_ = out.Close()
		if err != nil {
			_ = in.Close()
			return nil, nil, fmt.Errorf("starting the cover's watch: %w", err)
		}
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		return in, exited, nil
	}
	in, exited, err := start()
	if err != nil {
		return nil, err
	}
	stop, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		for {
			select {
			case <-stop:
				_, _ = io.WriteString(in, "done")
				_ = in.Close()
				<-exited
				return
			case why := <-exited:
				_ = in.Close()
				log.Printf("cover: watch exited unexpectedly: %v", why)
				in, exited, err = start()
				if err != nil {
					log.Printf("cover: %v", err)
					select {
					case platform.CoverBroken <- "the cover's watch could not be restarted":
					default:
					}
					return
				}
			}
		}
	}()
	return func() {
		close(stop)
		<-finished
	}, nil
}

// CoverWatch waits for the daemon's word that the cover came down as it should, and locks
// the screen when the daemon ends without it.
func CoverWatch(r io.Reader) {
	if said, _ := io.ReadAll(r); string(said) != "done" {
		lockScreen()
	}
}
