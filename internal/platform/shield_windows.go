package platform

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// shielded runs an accessibility call with the target's top-level window disabled when it
// is not in front: apps that bring themselves forward while handling a call (XAML, Chromium)
// cannot, since a disabled window does not become the foreground window. The call itself
// still lands. Measured by Cua: no focus taken in 507 calls, against nine in ten without.
//
// What is disabled is the app window the target belongs to, not a dialog of it: Chrome's
// folder picker, itself disabled, opened the folder on its "Select Folder" button instead of
// choosing it (2026-12-12). A modal dialog's owner is disabled already and stays so.
//
// A Windows Forms program looks first whether the window is enabled, and refused to fill a
// field or press a button (2026-12-12): there the call is made again with it enabled.
func shielded(h hwnd, f func() error) error {
	root := h.rootOwner()
	if root == 0 {
		return f()
	}
	o := shieldState.acquire(root)
	defer shieldState.release(root, o)

	shieldState.reconcile(root, o)
	user := userFront{front: settledForeground(), target: h}
	if user.front.rootOwner() == root {
		return f()
	}

	disable, watchIfModal, spanBefore := o.enter(root)
	finished := false
	defer func() {
		if !finished {
			finishProbeCheck(root, o, o.finishRestore(root, false), spanBefore, nil)
		}
	}()

	restoreHidden := guardHiddenChromium(root)
	defer restoreHidden()
	debugf("call on %s begins (disabled %v)", root.class(), disable)
	mayFlash(root)
	err := f()
	mayFlash(root)
	restoreHidden()

	var enabledNew []hwnd
	if watchIfModal && (err == nil || errors.Is(err, ErrNoAnswer) || o.hasSuccess()) {
		enabledNew = newEnabledDialogs(root, spanBefore)
	}
	finished = true
	var startWatch *shieldWatch
	var probe chan struct{}
	if watchIfModal && errors.Is(err, ErrNoAnswer) && len(enabledNew) > 0 {
		startWatch = o.finishModal(spanBefore, enabledNew)
	} else {
		probe = o.finishRestore(root, err == nil)
	}
	if startWatch != nil {
		shieldState.runWatch(root, o, startWatch)
	} else {
		finishProbeCheck(root, o, probe, spanBefore, enabledNew)
	}

	debugf("call on %s ends: %v", root.class(), err)
	user.keep()
	if disable && errors.Is(err, errNotEnabled) && root.enabled() {
		held := holdFront(h)
		err = f()
		held.keep()
		debugf("made again with %s enabled: %v", root.class(), err)
	}
	return err
}

func isChromiumHelperClass(cls string) bool {
	return strings.HasPrefix(cls, "Chrome_WidgetWin_") || cls == "Chrome_RenderWidgetHostHWND"
}

type hiddenWindowState struct {
	h          hwnd
	addedNoAct bool
	wasEnabled bool
}

// guardHiddenChromium temporarily disables and marks WS_EX_NOACTIVATE on hidden
// same-process Chromium helper and render windows while a UIA action runs against a
// background Chromium/Electron window. When a Chromium window is occluded, Chromium may
// host or re-parent its render widget under a hidden Chrome_WidgetWin_* helper and
// activate it on UIA invoke, bypassing the top-level window's disabled state. Visible
// sibling windows are never touched so the user's active browser window stays undisturbed.
func guardHiddenChromium(root hwnd) func() {
	if root == 0 || !root.chromium() {
		return func() {}
	}
	pid := root.pid()
	if pid == 0 {
		return func() {}
	}
	seen := map[hwnd]bool{root: true}
	var targets []hwnd
	addIfHidden := func(w hwnd) {
		if w == 0 || seen[w] || w.visible() {
			return
		}
		if !isChromiumHelperClass(w.class()) {
			return
		}
		seen[w] = true
		targets = append(targets, w)
	}
	for _, w := range enumWindows() {
		if w == root || w.pid() != pid || w.visible() {
			continue
		}
		if isChromiumHelperClass(w.class()) {
			addIfHidden(w)
			for _, child := range enumChildren(w) {
				if child.class() == "Chrome_RenderWidgetHostHWND" {
					addIfHidden(child)
				}
			}
		}
	}
	for _, child := range enumChildren(root) {
		if child.class() == "Chrome_RenderWidgetHostHWND" {
			addIfHidden(child)
		}
	}
	if len(targets) == 0 {
		return func() {}
	}
	saved := make([]hiddenWindowState, 0, len(targets))
	for _, w := range targets {
		ex := w.exStyle()
		addedNoAct := ex&wsExNoActivate == 0
		if addedNoAct {
			w.setExStyle(ex | wsExNoActivate)
		}
		wasEnabled := w.enabled()
		if wasEnabled {
			procEnableWindow.Call(uintptr(w), 0)
		}
		if addedNoAct || wasEnabled {
			saved = append(saved, hiddenWindowState{h: w, addedNoAct: addedNoAct, wasEnabled: wasEnabled})
		}
	}
	if len(saved) == 0 {
		return func() {}
	}
	debugf("guarding %d hidden Chromium helper window(s) for pid %d", len(saved), pid)
	var once sync.Once
	return func() {
		once.Do(func() {
			for i := len(saved) - 1; i >= 0; i-- {
				st := saved[i]
				if !st.h.valid() {
					continue
				}
				if st.addedNoAct {
					st.h.setExStyle(st.h.exStyle() &^ wsExNoActivate)
				}
				if st.wasEnabled {
					procEnableWindow.Call(uintptr(st.h), 1)
				}
			}
		})
	}
}

const shieldRestorePoll = 50 * time.Millisecond

type shieldWatch struct {
	before  []hwnd
	dialogs []hwnd
	wake    chan struct{}
}

// shieldOwner serializes EnableWindow transitions on one top-level window so a watcher
// restoring the owner cannot race with a new shielded call, and overlapping shielded calls
// keep the owner disabled until the last call finishes.
type shieldOwner struct {
	mu            sync.Mutex
	refs          int // guarded by shieldTracker.mu
	active        int
	ownerManaged  bool
	sawSuccess    bool
	beforeDialogs []hwnd
	watch         *shieldWatch
	probeDone     chan struct{}
}

// shieldTracker coordinates delayed re-enabling of owners kept disabled for a modal dialog:
// Win32 modal dialogs (MessageBoxW, GetSaveFileNameW) record EnableWindow(owner, FALSE)'s
// previous state and never re-enable an owner that UCU already disabled before the dialog
// opened (measured Windows 11, 2026-12-27).
type shieldTracker struct {
	mu     sync.Mutex
	owners map[hwnd]*shieldOwner
}

var shieldState = &shieldTracker{
	owners: map[hwnd]*shieldOwner{},
}

func wakeWatch(w *shieldWatch) {
	if w == nil {
		return
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (s *shieldTracker) acquire(root hwnd) *shieldOwner {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.owners[root]
	if o == nil {
		o = &shieldOwner{}
		s.owners[root] = o
	}
	o.refs++
	return o
}

func (s *shieldTracker) addRef(o *shieldOwner) {
	s.mu.Lock()
	o.refs++
	s.mu.Unlock()
}

func (s *shieldTracker) release(root hwnd, o *shieldOwner) {
	s.mu.Lock()
	o.refs--
	if o.refs <= 0 && s.owners[root] == o {
		delete(s.owners, root)
	}
	s.mu.Unlock()
}

func (s *shieldTracker) cancelWatch(root hwnd) {
	s.mu.Lock()
	o := s.owners[root]
	if o != nil {
		o.refs++
	}
	s.mu.Unlock()
	if o == nil {
		return
	}
	defer s.release(root, o)
	o.mu.Lock()
	if o.watch != nil {
		wakeWatch(o.watch)
		o.watch = nil
		if o.active == 0 {
			o.ownerManaged = false
			o.sawSuccess = false
			o.beforeDialogs = nil
		}
	}
	o.mu.Unlock()
}

func (o *shieldOwner) hasSuccess() bool {
	o.mu.Lock()
	ok := o.sawSuccess
	o.mu.Unlock()
	return ok
}

// enter registers an in-flight shielded call and disables root if UCU is not already
// managing its disabled state and root is currently enabled. It waits for any in-progress
// UIA Window.IsModal probe on root so a concurrent call cannot re-disable root while the
// probe requires root enabled.
func (o *shieldOwner) enter(root hwnd) (disabledHere, watchIfModal bool, spanBefore []hwnd) {
	for {
		beforeDialogs := ownedDialogs(root)
		o.mu.Lock()
		if done := o.probeDone; done != nil {
			o.mu.Unlock()
			<-done
			continue
		}
		o.active++
		if o.ownerManaged {
			if o.watch != nil {
				o.mu.Unlock()
				return false, false, nil
			}
			sb := slices.Clone(o.beforeDialogs)
			o.mu.Unlock()
			return false, true, sb
		}
		if !root.enabled() {
			o.mu.Unlock()
			return false, false, nil
		}
		o.ownerManaged = true
		o.sawSuccess = false
		o.beforeDialogs = slices.Clone(beforeDialogs)
		if o.watch != nil {
			wakeWatch(o.watch)
			o.watch = nil
		}
		procEnableWindow.Call(uintptr(root), 0)
		sb := slices.Clone(o.beforeDialogs)
		o.mu.Unlock()
		return true, true, sb
	}
}

func (o *shieldOwner) mergeWatchLocked(before, dialogs []hwnd) *shieldWatch {
	mergedBefore := slices.Clone(before)
	mergedDialogs := slices.Clone(dialogs)
	if o.watch != nil {
		mergedBefore = intersectHandles(o.watch.before, before)
		mergedDialogs = append(slices.Clone(o.watch.dialogs), dialogs...)
		wakeWatch(o.watch)
	}
	w := &shieldWatch{
		before:  mergedBefore,
		dialogs: mergedDialogs,
		wake:    make(chan struct{}, 1),
	}
	o.watch = w
	return w
}

func (o *shieldOwner) finishModal(before, dialogs []hwnd) *shieldWatch {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.active > 0 {
		o.active--
	}
	if !o.ownerManaged {
		return nil
	}
	return o.mergeWatchLocked(before, dialogs)
}

func (o *shieldOwner) finishRestore(root hwnd, succeeded bool) (probe chan struct{}) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if succeeded && o.ownerManaged {
		o.sawSuccess = true
	}
	if o.active > 0 {
		o.active--
	}
	if o.active > 0 || !o.ownerManaged {
		return nil
	}
	if o.watch != nil {
		wakeWatch(o.watch)
		return nil
	}
	willProbe := o.sawSuccess
	o.ownerManaged = false
	o.sawSuccess = false
	o.beforeDialogs = nil
	if !root.valid() {
		return nil
	}
	procEnableWindow.Call(uintptr(root), 1)
	if willProbe {
		probe = make(chan struct{})
		o.probeDone = probe
	}
	return probe
}

func finishProbeCheck(root hwnd, o *shieldOwner, probe chan struct{}, spanBefore, enabledNew []hwnd) {
	if probe == nil {
		return
	}
	defer func() {
		if probe != nil {
			o.finishProbe(root, probe, spanBefore, enabledNew, false)
		}
	}()
	if len(enabledNew) == 0 {
		enabledNew = newEnabledDialogs(root, spanBefore)
	}
	modal := len(enabledNew) > 0 && anyModalDialog(enabledNew)
	w := o.finishProbe(root, probe, spanBefore, enabledNew, modal)
	probe = nil
	if w != nil {
		shieldState.runWatch(root, o, w)
	}
}

func intersectHandles(a, b []hwnd) []hwnd {
	var out []hwnd
	for _, h := range a {
		if slices.Contains(b, h) {
			out = append(out, h)
		}
	}
	return out
}

// finishProbe concludes an async UIA Window.IsModal probe, re-disabling root and starting a
// modal watch if needed, then releasing any shielded call waiting to enter on root.
func (o *shieldOwner) finishProbe(root hwnd, probe chan struct{}, before, dialogs []hwnd, modal bool) *shieldWatch {
	var live []hwnd
	if modal {
		live = liveOwnedDialogs(root, before, dialogs)
		if !slices.ContainsFunc(live, func(w hwnd) bool { return w.enabled() }) {
			modal = false
		}
	}
	o.mu.Lock()
	defer func() {
		if o.probeDone == probe {
			o.probeDone = nil
		}
		close(probe)
		o.mu.Unlock()
	}()
	if !modal || !root.valid() || !root.enabled() {
		return nil
	}
	o.ownerManaged = true
	o.sawSuccess = false
	o.beforeDialogs = slices.Clone(before)
	procEnableWindow.Call(uintptr(root), 0)
	return o.mergeWatchLocked(before, live)
}

func (o *shieldOwner) isCurrentWatch(w *shieldWatch) bool {
	o.mu.Lock()
	ok := o.watch == w
	o.mu.Unlock()
	return ok
}

func (o *shieldOwner) clearWatch(w *shieldWatch) {
	o.mu.Lock()
	if o.watch == w {
		o.watch = nil
		if o.active == 0 {
			o.ownerManaged = false
			o.sawSuccess = false
			o.beforeDialogs = nil
		}
	}
	o.mu.Unlock()
}

// tryRestore re-enables root under o.mu if w is still the current watch and no shielded
// call is active on root. It returns true when the watcher goroutine should exit.
func (o *shieldOwner) tryRestore(root hwnd, w *shieldWatch) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.watch != w {
		return true
	}
	if o.active > 0 {
		return false
	}
	o.watch = nil
	o.ownerManaged = false
	o.sawSuccess = false
	o.beforeDialogs = nil
	restoreShieldedOwner(root)
	return true
}

// reconcile finishes a pending owner restore immediately if its modal dialogs have already
// closed, before a new shielded call inspects root.enabled().
func (s *shieldTracker) reconcile(root hwnd, o *shieldOwner) {
	o.mu.Lock()
	w := o.watch
	if w == nil || o.active > 0 {
		o.mu.Unlock()
		return
	}
	o.mu.Unlock()
	if !root.valid() || root.enabled() {
		o.clearWatch(w)
		return
	}
	if len(liveOwnedDialogs(root, w.before, w.dialogs)) == 0 {
		o.tryRestore(root, w)
	}
}

func (s *shieldTracker) runWatch(root hwnd, o *shieldOwner, w *shieldWatch) {
	s.addRef(o)
	go func() {
		defer s.release(root, o)
		tracked := slices.Clone(w.dialogs)
		tick := time.NewTicker(shieldRestorePoll)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
			case <-w.wake:
			}
			if !o.isCurrentWatch(w) {
				return
			}
			if !root.valid() || root.enabled() {
				o.clearWatch(w)
				return
			}
			tracked = liveOwnedDialogs(root, w.before, tracked)
			if len(tracked) > 0 {
				continue
			}
			if o.tryRestore(root, w) {
				return
			}
		}
	}()
}

func restoreShieldedOwner(root hwnd) {
	if root.valid() && !root.enabled() {
		procEnableWindow.Call(uintptr(root), 1)
		debugf("restored %s after modal dialog closed", root.class())
	}
}

func dialogOfRoot(w, root hwnd, rootTID uint32) bool {
	if w.over(root) {
		return true
	}
	if rootTID != 0 && w.class() == dialogClass && w.owner() == 0 {
		_, tid := w.pidTID()
		return tid == rootTID
	}
	return false
}

// ownedDialogs returns visible dialog windows of root: owned dialogs (directly or nested,
// such as Save As -> Confirm Save As) and unowned system #32770 dialogs on root's UI thread
// (such as MB_TASKMODAL message boxes, which disable every window on that thread).
func ownedDialogs(root hwnd) []hwnd {
	rootCloaked := root.cloaked()
	_, rootTID := root.pidTID()
	var out []hwnd
	for _, w := range enumWindows() {
		if w == root || !w.visible() || (!rootCloaked && w.cloaked()) || !dialogOfRoot(w, root, rootTID) {
			continue
		}
		ex := w.exStyle()
		if ex&(wsExNoActivate|wsExToolWindow) != 0 {
			continue
		}
		if w.captioned() || w.class() == dialogClass {
			out = append(out, w)
		}
	}
	return out
}

func newOwnedDialogs(root hwnd, before []hwnd) []hwnd {
	var out []hwnd
	for _, w := range ownedDialogs(root) {
		if !slices.Contains(before, w) {
			out = append(out, w)
		}
	}
	return out
}

func newEnabledDialogs(root hwnd, before []hwnd) []hwnd {
	dialogs := newOwnedDialogs(root, before)
	if !slices.ContainsFunc(dialogs, func(w hwnd) bool { return w.enabled() }) {
		return nil
	}
	return dialogs
}

var modalDialogCheck = windowIsModal

// anyModalDialog reports whether any newly opened dialog should be treated as modal after
// root has been re-enabled: true when UIA Window.IsModal is true, or when UIA fails or
// times out reading the dialog (watchRestore still re-enables root once the dialog closes).
func anyModalDialog(dialogs []hwnd) bool {
	for _, d := range dialogs {
		if !d.valid() || !d.visible() || !d.enabled() {
			continue
		}
		modal, ok := modalDialogCheck(d)
		if modal || !ok {
			return true
		}
	}
	return false
}

// liveOwnedDialogs keeps checking the tracked dialog handles until they close or hide, then
// rescans for any nested or chained dialogs still open for root.
func liveOwnedDialogs(root hwnd, before, tracked []hwnd) []hwnd {
	rootCloaked := root.cloaked()
	_, rootTID := root.pidTID()
	var alive []hwnd
	for _, d := range tracked {
		if d.valid() && d.visible() && (rootCloaked || !d.cloaked()) && dialogOfRoot(d, root, rootTID) {
			alive = append(alive, d)
		}
	}
	if len(alive) > 0 {
		return alive
	}
	return newOwnedDialogs(root, before)
}
