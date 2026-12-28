//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"ucu/internal/platform"
)

// TestCover covers every display for about half a minute with the lock only noted
// (control/cover_rehearsal.go). What it guards: agents see and operate what is behind the
// cover, eyes do not; any input that is not UCU's locks, and so does the daemon's end, unless another
// build takes its place.
func TestCover(t *testing.T) {
	needsFocus(t)
	bin, dir := filepath.Join(work, "ucu"), filepath.Join(work, "cover")
	next := bin + "-next" // the build that replaces it
	for file, name := range map[string]string{bin: "first", next: "next"} {
		build := exec.Command("go", "build", "-tags", "e2e", "-ldflags", "-X ucu/internal/version.Build="+name, "-o", file, "./cmd/ucu")
		build.Dir = root
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	_ = os.MkdirAll(dir, 0o700)
	_ = os.WriteFile(filepath.Join(dir, "config.json"), []byte(allowAll), 0o600)
	was := ucuBin
	ucuBin = bin
	t.Setenv("UCU_HOME", dir)
	t.Setenv("UCU_COVER_REHEARSAL", dir)
	atEnd(t, func() {
		_ = exec.Command(next, "stop").Run()
		ucuBin = was
	})
	locks := func() int {
		b, _ := os.ReadFile(filepath.Join(dir, "lock"))
		return bytes.Count(b, []byte("\n"))
	}
	put := func() { // up, and past the seconds the user has to take the hands away
		_ = os.WriteFile(filepath.Join(dir, "cover"), nil, 0o600)
		time.Sleep(4 * time.Second)
	}

	statePath, pid, win := launchNotes(t)
	app := strconv.Itoa(pid)
	st := getState(t, app)
	put()
	for i := range screens(t) {
		if share := lit(t, i+1); share > 0.03 {
			t.Errorf("display %d shows through the cover: %.1f%% of it is lit", i+1, share*100)
		}
	}
	if out, _ := exec.Command("pmset", "-g", "assertions").Output(); !bytes.Contains(out, []byte("PreventUserIdleDisplaySleep named: \"UCU")) {
		t.Errorf("the display may go to sleep:\n%s", out)
	}
	call(t, "set_value", map[string]any{"app": app, "element": st.find(t, "textarea", "Body").ID, "value": "behind", "screenshot": false})
	eventually(t, "typing in the background", eq(statePath, "text", "behind"))
	w, _ := pixelSize(st)
	callWhenIdle(t, "click", map[string]any{"app": app, "x": w / 2, "y": int((win.H - 38) * float64(w) / win.W), "foreground": true, "screenshot": false})
	eventually(t, "a real click through the cover", eq(statePath, "canvas", 1))
	if n := locks(); n != 0 {
		t.Fatalf("UCU's own input, or somebody's, locked the screen %d times", n)
	}
	moveMouse(t)
	eventually(t, "locking on a touch", func() bool { return locks() == 1 })
	time.Sleep(6 * time.Second) // the rehearsed lock ends

	put()
	daemon := func() int {
		b, _ := os.ReadFile(filepath.Join(dir, "ucu.lock"))
		n, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := daemon()
	ucuBin = next
	replaced := make(chan struct{})
	go func() {
		defer close(replaced)
		getState(t, app) // a client of the new build
	}()
	for done := false; !done; {
		select {
		case <-replaced:
			done = true
		default:
		}
		if share := lit(t, 1); share > 0.03 {
			t.Errorf("the screen shows while the daemon is replaced: %.1f%% of it is lit", share*100)
		}
	}
	if daemon() == before {
		t.Fatal("the daemon was not replaced")
	}
	eventually(t, "the old daemon ending", func() bool { return syscall.Kill(before, 0) != nil })
	time.Sleep(6 * time.Second) // its watch would have locked by now
	if n := locks(); n != 1 {
		t.Fatalf("replacing the daemon locked the screen")
	}
	if share := lit(t, 1); share > 0.03 {
		t.Errorf("the new daemon does not cover the screen: %.1f%% of it is lit", share*100)
	}

	_ = syscall.Kill(daemon(), syscall.SIGKILL)
	eventually(t, "locking when the daemon ends", func() bool { return locks() == 2 })
}

func screens(t *testing.T) []platform.Screen {
	t.Helper()
	s, err := platform.Screens()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// lit is the share of a display that is not black, as another program sees it.
func lit(t *testing.T, display int) float64 {
	t.Helper()
	file := filepath.Join(work, fmt.Sprintf("display-%d.png", display))
	if out, err := exec.Command("screencapture", "-x", "-D", strconv.Itoa(display), file).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b, on, all := img.Bounds(), 0, 0
	for y := b.Min.Y; y < b.Max.Y; y += 3 {
		for x := b.Min.X; x < b.Max.X; x += 3 {
			all++
			if r, g, b, _ := img.At(x, y).RGBA(); max(r, g, b) > 0x0400 {
				on++
			}
		}
	}
	return float64(on) / float64(all)
}

// moveMouse sends a movement as another program, and the system, would.
func moveMouse(t *testing.T) {
	t.Helper()
	const script = `ObjC.import("CoreGraphics"); var at = $.CGEventGetLocation($.CGEventCreate(null));
var e = $.CGEventCreateMouseEvent(null, 5, at, 0); $.CGEventSetIntegerValueField(e, 4, 1); $.CGEventPost(0, e);`
	if out, err := exec.Command("osascript", "-l", "JavaScript", "-e", script).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
