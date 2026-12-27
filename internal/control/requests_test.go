package control

import (
	"testing"
	"time"
)

func TestCovered(t *testing.T) {
	tagged := map[string]string{"TAG": "1"}
	c := &Controller{subs: map[*Subscription]struct{}{}}
	if c.covered(tagged) {
		t.Errorf("nobody subscribed, yet covered")
	}
	c.subs[&Subscription{env: []string{"TAG"}}] = struct{}{}
	if !c.covered(tagged) {
		t.Errorf("a subscriber named this origin's variable")
	}
	if c.covered(map[string]string{"OTHER": "1"}) || c.covered(nil) {
		t.Errorf("an agent no subscriber looks after must keep waiting at the Mac")
	}
	c.subs[&Subscription{}] = struct{}{}
	if !c.covered(nil) {
		t.Errorf("a subscriber naming no variable takes all")
	}
}

// A session that ended takes its decisions with it, and only its own: another session's
// name may start the same.
func TestEndSession(t *testing.T) {
	old, now := "claude-code-41-7", "claude-code-41-77"
	at := time.Now()
	c := &Controller{
		session:  map[string]bool{old + "|com.example.notes": true, now + "|com.example.notes": true},
		declined: map[string]time.Time{old + "|com.example.mail": at},
		payments: map[string]grant{"claude-code|" + old + "|shop.example/pay": {at: at, session: old}, "claude-code|" + now + "|shop.example/pay": {at: at, session: now}},
		once:     map[string]grant{"risky|" + old + "|/Applications/Mail.app|click \"Delete\"": {at: at, session: old}},
		callers:  map[string]int{old: 41, now: 42}, activity: map[string]activity{old: {}},
	}
	c.EndSession(old)
	if len(c.session) != 1 || !c.session[now+"|com.example.notes"] || len(c.declined) != 0 || len(c.once) != 0 ||
		len(c.payments) != 1 || c.callers[now] != 42 || len(c.callers) != 1 || len(c.activity) != 0 {
		t.Errorf("left: %v %v %v %v %v", c.session, c.declined, c.payments, c.once, c.callers)
	}
}

// An approval no session will come back for leaves with the last session that asked: the
// user's answer would do nothing.
func TestEndSessionWithdrawsApprovals(t *testing.T) {
	c := New()
	ended := func(r *pending) bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return r.ended
	}
	card := func(id string, waiters int, sessions ...string) *pending {
		r := &pending{done: make(chan struct{}), waiters: waiters, session: sessions[0], askers: sessions}
		r.req = Waiting{ID: id, Kind: "app_access"}
		c.asking[id], c.waiting[id] = r, r
		return r
	}
	alone, shared, waited := card("a", 0, "one"), card("b", 0, "one", "two"), card("c", 1, "one")
	c.EndSession("one")
	if !ended(alone) || ended(shared) || ended(waited) {
		t.Fatalf("after its session: alone %v, shared %v, waited for %v", ended(alone), ended(shared), ended(waited))
	}
	if c.EndSession("two"); !ended(shared) {
		t.Fatal("the last session that asked ended and the card stayed")
	}
}
