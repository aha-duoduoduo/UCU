package engine

import (
	"strings"

	"ucu/internal/platform"
)

// EndSession is told when a session's connection has closed for good: its cursor fades
// out and goes, a menu it left open closes, what it saw of each window is dropped, the tabs it opened that are still
// in its tab group are closed, and its client and the app notes it was shown are forgotten,
// as is what the user decided for it.
func (e *Engine) EndSession(session string) {
	e.endSession(session, true)
}

// A script may open a page for the user. Only an MCP disconnect closes tabs.
func (e *Engine) EndCommandSession(session string) {
	e.endSession(session, false)
}

func (e *Engine) endSession(session string, disconnect bool) {
	if e.cursor {
		platform.OverlayEnd(session)
	}
	e.clearSessionHover(session)
	if disconnect {
		e.menus.closeOf(session)
	}
	e.seenMu.Lock()
	for _, listings := range e.seen {
		delete(listings, session)
	}
	e.seenMu.Unlock()
	if disconnect {
		e.closeSessionTabs(session)
	} else {
		webSessions.Delete(session)
	}
	e.webReadMu.Lock()
	delete(e.webReadTabs, session)
	e.webReadMu.Unlock()
	e.clients.Delete(session)
	e.stores.Delete(session)
	if e.nudges != nil {
		e.nudges.drop(session)
	}
	e.apps.Delete("program:" + session)
	e.hinted.Range(func(k, _ any) bool {
		if strings.HasPrefix(k.(string), session+"|") {
			e.hinted.Delete(k)
		}
		return true
	})
	if e.ctl != nil {
		e.ctl.EndSession(session)
	}
}
