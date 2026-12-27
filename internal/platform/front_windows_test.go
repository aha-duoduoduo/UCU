package platform

import (
	"errors"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestIsChromiumHelperClass(t *testing.T) {
	cases := []struct {
		cls  string
		want bool
	}{
		{"Chrome_WidgetWin_0", true},
		{"Chrome_WidgetWin_1", true},
		{"Chrome_RenderWidgetHostHWND", true},
		{"Notepad", false},
		{"CabinetWClass", false},
	}
	for _, tc := range cases {
		if got := isChromiumHelperClass(tc.cls); got != tc.want {
			t.Errorf("isChromiumHelperClass(%q) = %v, want %v", tc.cls, got, tc.want)
		}
	}
}

// TestHiddenChromiumGuard verifies that guardHiddenChromium disables and adds
// WS_EX_NOACTIVATE to hidden same-process Chromium helper and render windows while leaving
// visible sibling Chromium windows completely untouched, and restores original state cleanly.
func TestHiddenChromiumGuard(t *testing.T) {
	const (
		wsVisible = 0x10000000
		swShowNA  = 8
	)
	type wins struct {
		root, hiddenHelper, hiddenRender, visibleSibling hwnd
	}
	ready := make(chan wins, 1)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer close(done)

		inst, _, _ := procGetModuleHandleW.Call(0)
		proc := syscall.NewCallback(func(h, msg, w, l uintptr) uintptr {
			r, _, _ := procDefWindowProcW.Call(h, msg, w, l)
			return r
		})
		clsMain, _ := windows.UTF16PtrFromString("Chrome_WidgetWin_1")
		clsHelper, _ := windows.UTF16PtrFromString("Chrome_WidgetWin_0")
		clsRender, _ := windows.UTF16PtrFromString("Chrome_RenderWidgetHostHWND")
		for _, cls := range []*uint16{clsMain, clsHelper, clsRender} {
			wc := wndClassEx{proc: proc, instance: inst, className: cls}
			wc.size = uint32(unsafe.Sizeof(wc))
			procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		}
		tRoot, _ := windows.UTF16PtrFromString("Target Chromium")
		tHelper, _ := windows.UTF16PtrFromString("Hidden Helper")
		tSibling, _ := windows.UTF16PtrFromString("User Chromium")
		tRender, _ := windows.UTF16PtrFromString("Hidden Render")

		rootRaw, _, _ := procCreateWindowExW.Call(
			wsExNoActivate|wsExToolWindow, uintptr(unsafe.Pointer(clsMain)),
			uintptr(unsafe.Pointer(tRoot)), wsPopup|wsVisible,
			20, 20, 200, 120, 0, 0, inst, 0,
		)
		helperRaw, _, _ := procCreateWindowExW.Call(
			0, uintptr(unsafe.Pointer(clsHelper)),
			uintptr(unsafe.Pointer(tHelper)), wsPopup,
			0, 0, 100, 100, 0, 0, inst, 0,
		)
		renderRaw, _, _ := procCreateWindowExW.Call(
			0, uintptr(unsafe.Pointer(clsRender)),
			uintptr(unsafe.Pointer(tRender)), wsChild,
			0, 0, 80, 80, helperRaw, 0, inst, 0,
		)
		siblingRaw, _, _ := procCreateWindowExW.Call(
			wsExToolWindow, uintptr(unsafe.Pointer(clsMain)),
			uintptr(unsafe.Pointer(tSibling)), wsPopup|wsVisible,
			240, 20, 200, 120, 0, 0, inst, 0,
		)
		w := wins{
			root:           hwnd(rootRaw),
			hiddenHelper:   hwnd(helperRaw),
			hiddenRender:   hwnd(renderRaw),
			visibleSibling: hwnd(siblingRaw),
		}
		procShowWindow.Call(uintptr(w.root), swShowNA)
		procShowWindow.Call(uintptr(w.visibleSibling), swShowNA)
		ready <- w

		var msg [48]byte
		for {
			select {
			case <-stop:
				procDestroyWindow.Call(uintptr(w.hiddenRender))
				procDestroyWindow.Call(uintptr(w.hiddenHelper))
				procDestroyWindow.Call(uintptr(w.visibleSibling))
				procDestroyWindow.Call(uintptr(w.root))
				return
			default:
				r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, pmRemove)
				if r != 0 {
					procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
					procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
				} else {
					time.Sleep(5 * time.Millisecond)
				}
			}
		}
	}()

	w := <-ready
	defer func() {
		close(stop)
		<-done
	}()
	if w.root == 0 || w.hiddenHelper == 0 || w.hiddenRender == 0 || w.visibleSibling == 0 {
		t.Fatalf("failed to create test windows: %+v", w)
	}
	if !w.hiddenHelper.enabled() || w.hiddenHelper.exStyle()&wsExNoActivate != 0 {
		t.Fatalf("unexpected initial hidden helper state: enabled=%v ex=%#x", w.hiddenHelper.enabled(), w.hiddenHelper.exStyle())
	}

	restore := guardHiddenChromium(w.root)

	if w.hiddenHelper.enabled() || w.hiddenHelper.exStyle()&wsExNoActivate == 0 {
		t.Errorf("hidden helper not guarded: enabled=%v ex=%#x", w.hiddenHelper.enabled(), w.hiddenHelper.exStyle())
	}
	if w.hiddenRender.enabled() || w.hiddenRender.exStyle()&wsExNoActivate == 0 {
		t.Errorf("hidden render widget not guarded: enabled=%v ex=%#x", w.hiddenRender.enabled(), w.hiddenRender.exStyle())
	}
	if !w.visibleSibling.enabled() || w.visibleSibling.exStyle()&wsExNoActivate != 0 {
		t.Errorf("visible sibling Chromium window must not be modified: enabled=%v ex=%#x", w.visibleSibling.enabled(), w.visibleSibling.exStyle())
	}

	restore()
	restore() // idempotent

	if !w.hiddenHelper.enabled() || w.hiddenHelper.exStyle()&wsExNoActivate != 0 {
		t.Errorf("hidden helper not restored: enabled=%v ex=%#x", w.hiddenHelper.enabled(), w.hiddenHelper.exStyle())
	}
	if !w.hiddenRender.enabled() || w.hiddenRender.exStyle()&wsExNoActivate != 0 {
		t.Errorf("hidden render widget not restored: enabled=%v ex=%#x", w.hiddenRender.enabled(), w.hiddenRender.exStyle())
	}
}

// TestShieldedDialogRestore guards against a background shielded call leaving an app's main
// window permanently disabled after opening a modeless dialog (such as FindTextW) or a Win32
// modal dialog (such as MessageBoxW / GetSaveFileNameW, which never re-enables an owner that
// was already disabled when the dialog opened).
func TestShieldedDialogRestore(t *testing.T) {
	const (
		wsVisible = 0x10000000
		swShowNA  = 8
	)

	type req struct {
		fn   func()
		done chan struct{}
	}
	reqs := make(chan req)
	stop := make(chan struct{})
	loopDone := make(chan struct{})
	ready := make(chan hwnd, 1)

	var inst uintptr
	var clsRoot, clsDlg *uint16
	go func() {
		runtime.LockOSThread()
		defer close(loopDone)

		inst, _, _ = procGetModuleHandleW.Call(0)
		proc := syscall.NewCallback(func(h, msg, w, l uintptr) uintptr {
			r, _, _ := procDefWindowProcW.Call(h, msg, w, l)
			return r
		})
		clsRoot, _ = windows.UTF16PtrFromString("UCUShieldTestRoot")
		clsDlg, _ = windows.UTF16PtrFromString("UCUShieldTestDlg")
		for _, cls := range []*uint16{clsRoot, clsDlg} {
			wc := wndClassEx{proc: proc, instance: inst, className: cls}
			wc.size = uint32(unsafe.Sizeof(wc))
			procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		}
		tRoot, _ := windows.UTF16PtrFromString("Shield Test Owner")
		rootRaw, _, _ := procCreateWindowExW.Call(
			wsExNoActivate|wsExToolWindow, uintptr(unsafe.Pointer(clsRoot)),
			uintptr(unsafe.Pointer(tRoot)), wsPopup|wsCaption|wsVisible,
			40, 40, 240, 140, 0, 0, inst, 0,
		)
		root := hwnd(rootRaw)
		if root != 0 {
			procShowWindow.Call(uintptr(root), swShowNA)
		}
		ready <- root

		var msg [48]byte
		for {
			select {
			case <-stop:
				if root != 0 {
					procDestroyWindow.Call(uintptr(root))
				}
				return
			case r := <-reqs:
				r.fn()
				close(r.done)
			default:
				r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, pmRemove)
				if r != 0 {
					procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
					procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
				} else {
					time.Sleep(5 * time.Millisecond)
				}
			}
		}
	}()

	root := <-ready
	t.Cleanup(func() {
		shieldState.cancelWatch(root)
		close(stop)
		<-loopDone
	})
	if root == 0 {
		t.Fatal("failed to create owner window")
	}

	onUI := func(fn func()) {
		done := make(chan struct{})
		reqs <- req{fn: fn, done: done}
		<-done
	}
	createDialog := func(owner hwnd, title string) hwnd {
		var h hwnd
		onUI(func() {
			tTitle, _ := windows.UTF16PtrFromString(title)
			raw, _, _ := procCreateWindowExW.Call(
				0, uintptr(unsafe.Pointer(clsDlg)),
				uintptr(unsafe.Pointer(tTitle)), wsPopup|wsCaption,
				60, 60, 180, 100, uintptr(owner), 0, inst, 0,
			)
			h = hwnd(raw)
			if h != 0 {
				procShowWindow.Call(uintptr(h), swShowNA)
			}
		})
		if h == 0 {
			t.Fatalf("failed to create dialog %q", title)
		}
		return h
	}
	createSystemDialog := func(owner hwnd, title string) hwnd {
		var h hwnd
		onUI(func() {
			clsSys, _ := windows.UTF16PtrFromString(dialogClass)
			tTitle, _ := windows.UTF16PtrFromString(title)
			raw, _, _ := procCreateWindowExW.Call(
				0, uintptr(unsafe.Pointer(clsSys)),
				uintptr(unsafe.Pointer(tTitle)), wsPopup|wsCaption,
				60, 60, 180, 100, uintptr(owner), 0, inst, 0,
			)
			h = hwnd(raw)
			if h != 0 {
				procShowWindow.Call(uintptr(h), swShowNA)
			}
		})
		if h == 0 {
			t.Fatalf("failed to create #32770 dialog %q", title)
		}
		return h
	}
	createTopWindow := func(title string) hwnd {
		var h hwnd
		onUI(func() {
			tTitle, _ := windows.UTF16PtrFromString(title)
			raw, _, _ := procCreateWindowExW.Call(
				wsExNoActivate|wsExToolWindow, uintptr(unsafe.Pointer(clsRoot)),
				uintptr(unsafe.Pointer(tTitle)), wsPopup|wsCaption|wsVisible,
				300, 40, 240, 140, 0, 0, inst, 0,
			)
			h = hwnd(raw)
			if h != 0 {
				procShowWindow.Call(uintptr(h), swShowNA)
			}
		})
		if h == 0 {
			t.Fatalf("failed to create top window %q", title)
		}
		return h
	}
	destroyWindow := func(h hwnd) {
		onUI(func() {
			if h != 0 && h.valid() {
				procDestroyWindow.Call(uintptr(h))
			}
		})
	}
	waitEnabled := func(want bool, timeout time.Duration) bool {
		deadline := time.Now().Add(timeout)
		for {
			if root.enabled() == want {
				return true
			}
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	t.Run("modeless_restores_immediately", func(t *testing.T) {
		var dlg hwnd
		t.Cleanup(func() { destroyWindow(dlg) })
		err := shielded(root, func() error {
			dlg = createDialog(root, "Modeless Find")
			return nil
		})
		if err != nil {
			t.Fatalf("shielded returned %v, want nil", err)
		}
		if !root.enabled() {
			t.Fatal("owner remained disabled while modeless dialog was open")
		}
		destroyWindow(dlg)
		if !root.enabled() {
			t.Fatal("owner became disabled after modeless dialog closed")
		}
	})

	t.Run("modal_keeps_disabled_then_restores_after_close", func(t *testing.T) {
		var dlg1, dlg2, dlg3 hwnd
		t.Cleanup(func() {
			destroyWindow(dlg2)
			destroyWindow(dlg1)
			destroyWindow(dlg3)
			onUI(func() { procEnableWindow.Call(uintptr(root), 1) })
		})
		err := shielded(root, func() error {
			dlg1 = createDialog(root, "Modal Save As")
			return ErrNoAnswer
		})
		if !errors.Is(err, ErrNoAnswer) {
			t.Fatalf("shielded returned %v, want ErrNoAnswer", err)
		}
		if root.enabled() {
			t.Fatal("owner was re-enabled while modal dialog was still open")
		}

		// Nested modal dialog (e.g. Confirm Save As over disabled Save As).
		dlg2 = createDialog(dlg1, "Confirm Save As")
		onUI(func() { procEnableWindow.Call(uintptr(dlg1), 0) })
		time.Sleep(3 * shieldRestorePoll)
		if root.enabled() {
			t.Fatal("owner was re-enabled while nested modal dialog was open")
		}
		destroyWindow(dlg2)
		onUI(func() { procEnableWindow.Call(uintptr(dlg1), 1) })
		time.Sleep(3 * shieldRestorePoll)
		if root.enabled() {
			t.Fatal("owner was re-enabled after nested dialog closed while first modal stayed open")
		}

		// Chained dialog replacing the tracked modal before it closes.
		dlg3 = createDialog(root, "Follow-up Modal")
		destroyWindow(dlg1)
		time.Sleep(3 * shieldRestorePoll)
		if root.enabled() {
			t.Fatal("owner was re-enabled while follow-up modal dialog was still open")
		}

		// Closing the last modal without calling EnableWindow(root, 1) must still restore root.
		destroyWindow(dlg3)
		if !waitEnabled(true, time.Second) {
			t.Fatal("owner stayed disabled after all modal dialogs closed")
		}
	})

	t.Run("preexisting_modeless_does_not_block_modal_restore", func(t *testing.T) {
		existing := createDialog(root, "Existing Modeless")
		var modal hwnd
		t.Cleanup(func() {
			destroyWindow(modal)
			destroyWindow(existing)
			onUI(func() { procEnableWindow.Call(uintptr(root), 1) })
		})
		err := shielded(root, func() error {
			modal = createDialog(root, "Modal Message")
			return ErrNoAnswer
		})
		if !errors.Is(err, ErrNoAnswer) {
			t.Fatalf("shielded returned %v, want ErrNoAnswer", err)
		}
		if root.enabled() {
			t.Fatal("owner was re-enabled while modal dialog was open")
		}
		destroyWindow(modal)
		if !waitEnabled(true, time.Second) {
			t.Fatal("owner stayed disabled after modal closed because pre-existing modeless remained open")
		}
	})

	t.Run("error_or_timeout_without_dialog_restores_immediately", func(t *testing.T) {
		if err := shielded(root, func() error { return ErrNoAnswer }); !errors.Is(err, ErrNoAnswer) {
			t.Fatalf("shielded returned %v, want ErrNoAnswer", err)
		}
		if !root.enabled() {
			t.Fatal("owner stayed disabled after ErrNoAnswer without any new dialog")
		}

		var dlg hwnd
		t.Cleanup(func() { destroyWindow(dlg) })
		boom := errors.New("boom")
		err := shielded(root, func() error {
			dlg = createDialog(root, "Dialog On Error")
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("shielded returned %v, want boom", err)
		}
		if !root.enabled() {
			t.Fatal("owner stayed disabled after non-timeout error")
		}
	})

	t.Run("async_modal_reclaims_and_restores_after_close", func(t *testing.T) {
		var dlg hwnd
		origCheck := modalDialogCheck
		t.Cleanup(func() {
			modalDialogCheck = origCheck
			destroyWindow(dlg)
			onUI(func() { procEnableWindow.Call(uintptr(root), 1) })
		})
		modalDialogCheck = func(h hwnd) (bool, bool) { return h == dlg, true }
		if err := shielded(root, func() error {
			dlg = createDialog(root, "Async Framework Modal")
			return nil
		}); err != nil {
			t.Fatalf("shielded returned %v, want nil", err)
		}
		if root.enabled() {
			t.Fatal("owner remained enabled while async modal dialog reported IsModal=true")
		}
		destroyWindow(dlg)
		if !waitEnabled(true, time.Second) {
			t.Fatal("owner stayed disabled after async modal dialog closed")
		}
	})

	t.Run("async_modal_probe_failure_reclaims_and_restores", func(t *testing.T) {
		var dlg hwnd
		origCheck := modalDialogCheck
		t.Cleanup(func() {
			modalDialogCheck = origCheck
			destroyWindow(dlg)
			onUI(func() { procEnableWindow.Call(uintptr(root), 1) })
		})
		modalDialogCheck = func(h hwnd) (bool, bool) { return false, false }
		if err := shielded(root, func() error {
			dlg = createDialog(root, "Unreadable Async Dialog")
			return nil
		}); err != nil {
			t.Fatalf("shielded returned %v, want nil", err)
		}
		if root.enabled() {
			t.Fatal("owner remained enabled when UIA IsModal probe failed")
		}
		destroyWindow(dlg)
		if !waitEnabled(true, time.Second) {
			t.Fatal("owner stayed disabled after unreadable async dialog closed")
		}
	})

	t.Run("unowned_task_modal_dialog_on_same_thread", func(t *testing.T) {
		var dlg hwnd
		t.Cleanup(func() {
			destroyWindow(dlg)
			onUI(func() { procEnableWindow.Call(uintptr(root), 1) })
		})
		err := shielded(root, func() error {
			dlg = createSystemDialog(0, "Task Modal MessageBox")
			return ErrNoAnswer
		})
		if !errors.Is(err, ErrNoAnswer) {
			t.Fatalf("shielded returned %v, want ErrNoAnswer", err)
		}
		if root.enabled() {
			t.Fatal("owner was re-enabled while unowned same-thread #32770 dialog was open")
		}
		destroyWindow(dlg)
		if !waitEnabled(true, time.Second) {
			t.Fatal("owner stayed disabled after unowned same-thread #32770 dialog closed")
		}
	})

	t.Run("other_owner_dialog_on_same_thread_does_not_block_restore", func(t *testing.T) {
		otherRoot := createTopWindow("Second Main Window")
		var modal, otherDlg hwnd
		t.Cleanup(func() {
			destroyWindow(modal)
			destroyWindow(otherDlg)
			destroyWindow(otherRoot)
			onUI(func() { procEnableWindow.Call(uintptr(root), 1) })
		})
		err := shielded(root, func() error {
			modal = createDialog(root, "Root Modal")
			return ErrNoAnswer
		})
		if !errors.Is(err, ErrNoAnswer) {
			t.Fatalf("shielded returned %v, want ErrNoAnswer", err)
		}
		// Open a #32770 dialog owned by the second window on the same UI thread.
		otherDlg = createSystemDialog(otherRoot, "Other Window Find")
		destroyWindow(modal)
		if !waitEnabled(true, time.Second) {
			t.Fatal("root stayed disabled because another main window on the same thread had a #32770 dialog")
		}
	})

	t.Run("overlapping_shielded_calls_keep_owner_disabled_until_last_finishes", func(t *testing.T) {
		firstIn := make(chan struct{})
		secondIn := make(chan struct{})
		releaseFirst := make(chan struct{})
		releaseSecond := make(chan struct{})
		firstDone := make(chan error, 1)
		secondDone := make(chan error, 1)

		go func() {
			firstDone <- shielded(root, func() error {
				close(firstIn)
				<-releaseFirst
				return nil
			})
		}()
		<-firstIn
		if root.enabled() {
			t.Fatal("owner should be disabled during first shielded call")
		}
		go func() {
			secondDone <- shielded(root, func() error {
				close(secondIn)
				<-releaseSecond
				return nil
			})
		}()
		<-secondIn

		close(releaseFirst)
		if err := <-firstDone; err != nil {
			t.Fatalf("first shielded call failed: %v", err)
		}
		if root.enabled() {
			t.Fatal("first shielded call re-enabled owner while second shielded call was still running")
		}

		close(releaseSecond)
		if err := <-secondDone; err != nil {
			t.Fatalf("second shielded call failed: %v", err)
		}
		if !root.enabled() {
			t.Fatal("owner stayed disabled after last overlapping shielded call finished")
		}
	})

	t.Run("overlapping_call_preserves_first_calls_async_modal", func(t *testing.T) {
		var dlg hwnd
		origCheck := modalDialogCheck
		t.Cleanup(func() {
			modalDialogCheck = origCheck
			destroyWindow(dlg)
			onUI(func() { procEnableWindow.Call(uintptr(root), 1) })
		})
		modalDialogCheck = func(h hwnd) (bool, bool) { return h == dlg, true }

		dlgOpened := make(chan struct{})
		secondIn := make(chan struct{})
		releaseFirst := make(chan struct{})
		releaseSecond := make(chan struct{})
		firstDone := make(chan error, 1)
		secondDone := make(chan error, 1)

		go func() {
			firstDone <- shielded(root, func() error {
				dlg = createDialog(root, "Overlapping Async Modal")
				close(dlgOpened)
				<-releaseFirst
				return nil
			})
		}()
		<-dlgOpened

		// Second call starts after dlg already exists, before first call finishes.
		go func() {
			secondDone <- shielded(root, func() error {
				close(secondIn)
				<-releaseSecond
				return nil
			})
		}()
		<-secondIn

		close(releaseFirst)
		if err := <-firstDone; err != nil {
			t.Fatalf("first shielded call failed: %v", err)
		}
		close(releaseSecond)
		if err := <-secondDone; err != nil {
			t.Fatalf("second shielded call failed: %v", err)
		}
		if root.enabled() {
			t.Fatal("second overlapping call re-enabled owner while first call's async modal was still open")
		}
		destroyWindow(dlg)
		if !waitEnabled(true, time.Second) {
			t.Fatal("owner stayed disabled after overlapping async modal dialog closed")
		}
	})

	t.Run("probe_waits_out_second_call_for_modeless_dialog", func(t *testing.T) {
		var dlg hwnd
		origCheck := modalDialogCheck
		t.Cleanup(func() {
			modalDialogCheck = origCheck
			destroyWindow(dlg)
			onUI(func() { procEnableWindow.Call(uintptr(root), 1) })
		})

		probeEntered := make(chan struct{})
		releaseProbe := make(chan struct{})
		secondEntered := make(chan struct{})
		firstDone := make(chan error, 1)
		secondDone := make(chan error, 1)

		var enabledDuringProbe bool
		modalDialogCheck = func(h hwnd) (bool, bool) {
			close(probeEntered)
			<-releaseProbe
			enabledDuringProbe = root.enabled()
			return origCheck(h)
		}

		go func() {
			firstDone <- shielded(root, func() error {
				dlg = createDialog(root, "Modeless During Probe")
				return nil
			})
		}()
		<-probeEntered

		// Second call starts while first call is probing UIA: it must wait so it does
		// not re-disable root and cause the modeless dialog to be misread as modal.
		go func() {
			secondDone <- shielded(root, func() error {
				close(secondEntered)
				return nil
			})
		}()

		select {
		case <-secondEntered:
			t.Fatal("second shielded call entered while first call was still probing UIA")
		case <-time.After(80 * time.Millisecond):
		}
		if !root.enabled() {
			t.Fatal("owner was disabled during modeless UIA probe")
		}

		close(releaseProbe)
		if err := <-firstDone; err != nil {
			t.Fatalf("first shielded call failed: %v", err)
		}
		if !enabledDuringProbe {
			t.Fatal("owner was not enabled when UIA IsModal ran")
		}
		if err := <-secondDone; err != nil {
			t.Fatalf("second shielded call failed: %v", err)
		}
		if !root.enabled() {
			t.Fatal("owner stayed disabled after modeless probe and second call finished")
		}
	})

	t.Run("probe_waits_out_second_call_opening_nested_modal", func(t *testing.T) {
		var dlg1, dlg2 hwnd
		origCheck := modalDialogCheck
		t.Cleanup(func() {
			modalDialogCheck = origCheck
			destroyWindow(dlg2)
			destroyWindow(dlg1)
			onUI(func() { procEnableWindow.Call(uintptr(root), 1) })
		})

		probeEntered := make(chan struct{})
		releaseProbe := make(chan struct{})
		secondEntered := make(chan struct{})
		firstDone := make(chan error, 1)
		secondDone := make(chan error, 1)

		modalDialogCheck = func(h hwnd) (bool, bool) {
			close(probeEntered)
			<-releaseProbe
			return h == dlg1, true
		}

		go func() {
			firstDone <- shielded(root, func() error {
				dlg1 = createDialog(root, "First Async Modal")
				return nil
			})
		}()
		<-probeEntered

		// Second call waits out the probe, then opens a nested confirmation dialog and times out.
		go func() {
			secondDone <- shielded(root, func() error {
				close(secondEntered)
				dlg2 = createDialog(dlg1, "Nested Confirm")
				return ErrNoAnswer
			})
		}()

		select {
		case <-secondEntered:
			t.Fatal("second shielded call entered before async modal probe finished")
		case <-time.After(80 * time.Millisecond):
		}

		close(releaseProbe)
		if err := <-firstDone; err != nil {
			t.Fatalf("first shielded call failed: %v", err)
		}
		if err := <-secondDone; !errors.Is(err, ErrNoAnswer) {
			t.Fatalf("second shielded call returned %v, want ErrNoAnswer", err)
		}
		if root.enabled() {
			t.Fatal("owner was re-enabled while both modals were open")
		}

		// Closing the nested dialog must NOT restore root while the first modal stays open.
		destroyWindow(dlg2)
		time.Sleep(3 * shieldRestorePoll)
		if root.enabled() {
			t.Fatal("owner was re-enabled after nested dialog closed while first modal stayed open")
		}

		destroyWindow(dlg1)
		if !waitEnabled(true, time.Second) {
			t.Fatal("owner stayed disabled after both modals closed")
		}
	})
}
