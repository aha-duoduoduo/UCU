package control

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"ucu/internal/platform"
)

// fakeCover stands in for the screen: the lock is noted, never done.
type fakeCover struct {
	mu        sync.Mutex
	did       []string
	quiet     time.Duration
	escape    bool
	locked    bool
	lockFails int
	showFails error
	broken    chan string
}

func (f *fakeCover) note(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did = append(f.did, s)
}

func (f *fakeCover) steps() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.did, " ")
}

func useFakeCover(t *testing.T) *fakeCover {
	f := &fakeCover{broken: make(chan string, 1), quiet: time.Hour}
	was := cover
	t.Cleanup(func() { cover = was })
	cover = coverParts{
		show: func(guarding bool) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.did = append(f.did, "show"); guarding {
				f.did = append(f.did, "guard")
			}
			return f.showFails
		}, guard: func() { f.note("guard") }, hide: func() { f.note("hide") },
		draw:   func([]platform.CoverAgent, time.Time) {},
		quiet:  func() (time.Duration, bool) { f.mu.Lock(); defer f.mu.Unlock(); return f.quiet, f.escape },
		broken: f.broken,
		lock: func() error {
			f.note("lock")
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.lockFails > 0 {
				f.lockFails--
				return errors.New("not now")
			}
			f.locked = true
			return nil
		},
		locked: func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.locked },
		watch:  func() (func(), error) { f.note("watch"); return func() { f.note("done") }, nil },
	}
	return f
}

// The computer is unlocked behind the cover: a touch has to lock it before the cover goes,
// however many tries that takes, with agents stopped meanwhile.
func TestCoverLocksOnTouch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := useFakeCover(t)
		f.lockFails = 2
		c := &Controller{}
		if err := c.Cover(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Hour)
		if got := f.steps(); got != "watch show guard" || !c.Covered() {
			t.Fatalf("while away: %q, covered %v", got, c.Covered())
		}
		f.broken <- "touched"
		time.Sleep(time.Second)
		if DesktopReady() == nil {
			t.Error("agents may go on while the screen is being locked")
		}
		time.Sleep(time.Minute)
		if got := f.steps(); got != "watch show guard lock lock lock hide done" || c.Covered() {
			t.Errorf("after a touch: %q, covered %v", got, c.Covered())
		}
	})
}

// Something that never rests (a jittering mouse) must not keep the computer unguarded.
func TestCoverGuardsWithoutRest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := useFakeCover(t)
		f.quiet = 0
		c := &Controller{}
		_ = c.Cover()
		time.Sleep(coverArm - time.Second)
		if slices.Contains(strings.Fields(f.steps()), "guard") {
			t.Error("guarded while the user was still at the mouse")
		}
		time.Sleep(2 * time.Second)
		if !slices.Contains(strings.Fields(f.steps()), "guard") {
			t.Error("never guarded")
		}
		f.broken <- "touched"
		time.Sleep(time.Minute)
	})
}

// A display plugged in before the guard has no cover: it does not wait for the hands to rest.
func TestCoverLocksForADisplayBeforeTheGuard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := useFakeCover(t)
		f.quiet = 0
		c := &Controller{}
		_ = c.Cover()
		f.broken <- "the displays changed"
		time.Sleep(time.Second)
		if got := f.steps(); !strings.HasPrefix(got, "watch show lock") {
			t.Errorf("%q", got)
		}
		time.Sleep(time.Minute)
	})
}

// Escape calls it off only in its first seconds, and nothing is locked.
func TestCoverCalledOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := useFakeCover(t)
		f.quiet, f.escape = 0, true
		c := &Controller{}
		_ = c.Cover()
		time.Sleep(time.Minute)
		if got := f.steps(); got != "watch show hide done" || c.Covered() {
			t.Errorf("%q, covered %v", got, c.Covered())
		}
	})
}

// A daemon replaced while the cover is up (2026-12-28: installing an update by hand locked the
// screen, and the agents could not go on): the next one guards at once and shows the same
// agents, and the one that leaves neither locks nor uncovers the screen.
func TestCoverPassedOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := useFakeCover(t)
		daemon := func() *Controller {
			return &Controller{using: map[string]*using{}, coverEnds: make(chan coverEnd, 1)}
		}
		old := daemon()
		_ = old.Cover()
		time.Sleep(time.Minute)
		old.CallBegins("s1", "claude-code")
		agents, up := old.CoverState()
		if !up || len(agents) != 1 {
			t.Fatalf("handed over: %+v, up %v", agents, up)
		}
		f.quiet = 0 // no seconds to take the hands away this time
		next := daemon()
		if err := next.TakeCover(agents); err != nil {
			t.Fatal(err)
		}
		if !old.YieldCover() {
			t.Error("the old one did not give the cover up")
		}
		if got := f.steps(); got != "watch show guard watch show guard done" {
			t.Errorf("%q", got)
		}
		if got := next.coverAgents(); !slices.Equal(got, agents) {
			t.Errorf("the next one shows %+v", got)
		}
		f.broken <- "touched"
		time.Sleep(time.Minute)
		if got := f.steps(); !strings.HasSuffix(got, "done lock hide done") {
			t.Errorf("after a touch: %q", got)
		}
	})
}

// A cover that cannot be taken over may be damaged by the attempt, so nothing waits for the
// other daemon to notice.
func TestCoverNotTakenLocks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := useFakeCover(t)
		f.showFails = errors.New("no window")
		c := &Controller{using: map[string]*using{}, coverEnds: make(chan coverEnd, 1)}
		if err := c.TakeCover(nil); err == nil || c.Covered() {
			t.Errorf("%v, covered %v", err, c.Covered())
		}
		if got := f.steps(); got != "watch show guard lock done" {
			t.Errorf("%q", got)
		}
	})
}

// With nobody to pass the cover on to, the screen is locked before the daemon goes.
func TestCoverWithoutSuccessorLocks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := useFakeCover(t)
		c := &Controller{using: map[string]*using{}, coverEnds: make(chan coverEnd, 1)}
		_ = c.Cover()
		time.Sleep(time.Minute)
		c.LockCover("no other UCU came")
		time.Sleep(time.Minute)
		if got := f.steps(); got != "watch show guard lock hide done" || c.Covered() {
			t.Errorf("%q, covered %v", got, c.Covered())
		}
		if c.YieldCover() {
			t.Error("gave up a cover that was gone")
		}
	})
}

// A daemon that ends with the cover up leaves the screen to its watch.
func TestCoverWatchLocks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := useFakeCover(t)
		CoverWatch(strings.NewReader("done"))
		if f.steps() != "" {
			t.Error("locked though the cover came down as it should")
		}
		CoverWatch(strings.NewReader(""))
		if f.steps() != "lock" {
			t.Error("the screen was left unlocked")
		}
	})
}

// Behind the cover nobody sees a countdown: with a program connected that can answer, a risky
// action waits for the answer, also when the cover went up while its countdown ran.
func TestRiskyActionBehindTheCoverWaitsForAnAnswer(t *testing.T) {
	_ = fakeBanners(t)
	oldIdle, oldWait, oldShow := userIdle, callWait, showPrompt
	userIdle, callWait = func() float64 { return 0 }, 50*time.Millisecond
	t.Cleanup(func() { userIdle, callWait, showPrompt = oldIdle, oldWait, oldShow })
	c := New()
	const app = "com.example.mail"
	c.statusAction("allow", app)
	sub := c.Subscribe(nil)
	defer c.Unsubscribe(sub)
	nextEventOf(t, sub, "snapshot")
	countdowns := 0
	showPrompt = func(platform.PromptSpec, float64) int {
		if countdowns++; countdowns > 1 {
			return -1 // the card of the request, left alone
		}
		c.mu.Lock()
		c.coverUp = true
		c.mu.Unlock()
		return 1
	}
	for _, when := range []string{"during the countdown", "before"} {
		scope := RiskyScope{Subjects: []string{app}, Key: when, Places: []string{"app:" + app + ":101"}}
		if err := c.ConfirmRisky(t.Context(), "s1", "test", "About to click “Send”", `click "Send"`, "", scope, nil); err == nil {
			t.Errorf("covered %s: it went ahead", when)
		}
		if e := nextEventOf(t, sub, "request.opened"); e.Request.Kind != "dangerous_action" {
			t.Errorf("covered %s: %+v", when, e.Request)
		}
	}
}
