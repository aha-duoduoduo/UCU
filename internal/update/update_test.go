//go:build darwin

package update

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ucu/internal/identity"
)

// fakeApp makes a minimal app bundle signed ad hoc: a real signature, not UCU's team.
func fakeApp(t *testing.T, dir, bundleID, version, marker string) string {
	t.Helper()
	app := filepath.Join(dir, appName)
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>` + bundleID + `</string>
<key>CFBundleShortVersionString</key><string>` + version + `</string>
<key>CFBundleExecutable</key><string>ucu</string>
<key>CFBundlePackageType</key><string>APPL</string>
</dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "MacOS", "ucu"), []byte("#!/bin/sh\necho "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/codesign", "--force", "--sign", "-", app).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %v: %s", err, out)
	}
	return app
}

// Guards the check that keeps anything but UCU's own notarized release from being installed.
func TestVerifyRejects(t *testing.T) {
	for _, c := range []struct {
		name, bundleID, version, want string
	}{
		{"signed by someone else", identity.BundleID, "9.9.9", "Developer ID"},
		{"another app", "com.example.other", "9.9.9", "bundle identifier"},
		{"not the release's version", identity.BundleID, "9.9.8", "version"},
	} {
		t.Run(c.name, func(t *testing.T) {
			app := fakeApp(t, t.TempDir(), c.bundleID, c.version, "x")
			err := Verify(app, "9.9.9")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Verify = %v, want an error about %s", err, c.want)
			}
		})
	}
}

// feed serves a release whose zip holds app, or the first cut bytes of it (a download cut
// short) while still listing its full size.
func feed(t *testing.T, version, app string, cut int) {
	t.Helper()
	zip := filepath.Join(t.TempDir(), asset)
	if out, err := exec.Command("/usr/bin/ditto", "-c", "-k", "--keepParent", app, zip).CombinedOutput(); err != nil {
		t.Fatalf("ditto: %v: %s", err, out)
	}
	data, err := os.ReadFile(zip)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": "v" + version, "assets": []map[string]any{
			{"name": asset, "browser_download_url": srv.URL + "/" + asset, "size": len(data)},
		}})
	})
	mux.HandleFunc("/"+asset, func(w http.ResponseWriter, r *http.Request) {
		if cut > 0 {
			_, _ = w.Write(data[:cut])
			return
		}
		_, _ = w.Write(data)
	})
	t.Setenv("UCU_UPDATE_FEED", srv.URL+"/latest")
}

// Guards the download path: a download cut short or failing the checks leaves nothing to install.
func TestCheckDropsBadDownloads(t *testing.T) {
	for _, c := range []struct {
		name string
		cut  int
		want string
	}{
		{"cut short", 100, "bytes"},
		{"not UCU's signature", 0, "Developer ID"},
	} {
		t.Run(c.name, func(t *testing.T) {
			feed(t, "9.9.9", fakeApp(t, t.TempDir(), identity.BundleID, "9.9.9", "new"), c.cut)
			dir := t.TempDir()
			u := New(dir, "0.1.0")
			err := u.Check(context.Background())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Check = %v, want an error about %s", err, c.want)
			}
			if u.Ready() != "" {
				t.Fatalf("Ready = %q after a bad download", u.Ready())
			}
			if _, err := os.Stat(u.staged()); err == nil {
				t.Fatal("the bad download was kept")
			}
		})
	}
}

// ready downloads a fake release through the real path, the signature check aside.
func ready(t *testing.T) *Updater {
	t.Helper()
	feed(t, "9.9.9", fakeApp(t, t.TempDir(), identity.BundleID, "9.9.9", "new"), 0)
	u := New(t.TempDir(), "0.1.0")
	u.verify = func(app, version string) error { return nil }
	if err := u.Check(context.Background()); err != nil || u.Ready() != "9.9.9" {
		t.Fatalf("Check = %v, Ready = %q", err, u.Ready())
	}
	return u
}

func marker(t *testing.T, app string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(app, "Contents", "MacOS", "ucu"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(strings.TrimPrefix(string(b), "#!/bin/sh\necho "))
}

// Guards the replacement: whatever fails, the installed app stays a whole, working one.
func TestInstall(t *testing.T) {
	t.Run("new version takes over", func(t *testing.T) {
		u := ready(t)
		target := fakeApp(t, t.TempDir(), identity.BundleID, "0.1.0", "old")
		if err := u.Install(target, true, func(string) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if got := marker(t, target); got != "new" {
			t.Fatalf("installed app is %q, want new", got)
		}
		if u.Ready() != "" {
			t.Fatal("still ready after installing")
		}
	})
	t.Run("new version does not take over", func(t *testing.T) {
		u := ready(t)
		target := fakeApp(t, t.TempDir(), identity.BundleID, "0.1.0", "old")
		var during string
		err := u.Install(target, true, func(string) error {
			during = marker(t, target)
			return errors.New("no answer")
		})
		if !errors.Is(err, ErrRolledBack) {
			t.Fatalf("rollback was not reported: %v", err)
		}
		if during != "new" {
			t.Fatalf("start ran with %q in place, want new", during)
		}
		if got := marker(t, target); got != "old" {
			t.Fatalf("installed app is %q after the failure, want old", got)
		}
		if u.Ready() != "" || u.failed() != "9.9.9" {
			t.Fatalf("Ready = %q, failed = %q", u.Ready(), u.failed())
		}
		if entries, _ := os.ReadDir(filepath.Dir(target)); len(entries) != 1 {
			t.Fatalf("left beside the app: %v", entries)
		}
	})
	t.Run("copy fails", func(t *testing.T) {
		u := ready(t)
		target := fakeApp(t, t.TempDir(), identity.BundleID, "0.1.0", "old")
		dir := filepath.Dir(target)
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(dir, 0o755)
		started := false
		if err := u.Install(target, true, func(string) error { started = true; return nil }); err == nil {
			t.Fatal("Install succeeded")
		}
		if started || marker(t, target) != "old" {
			t.Fatalf("started = %v, installed = %q", started, marker(t, target))
		}
		if u.Manual() != "manual" {
			t.Error("a read-only directory would be retried in the background")
		}
		if u.Ready() != "9.9.9" {
			t.Fatal("a failed copy dropped the update; it should remain available")
		}
	})
}

func TestInstallPreservesRecoveryCopy(t *testing.T) {
	dir := t.TempDir()
	target := fakeApp(t, dir, identity.BundleID, "0.1.0", "old")
	beside := filepath.Join(dir, ".UCU-update.app")
	u := ready(t)
	u.running, _ = os.Stat(filepath.Join(target, "Contents", "MacOS", "ucu"))
	err := u.Install(target, true, func(string) error {
		if err := os.Rename(target, target+".broken"); err != nil {
			t.Fatal(err)
		}
		return errors.New("no answer")
	})
	if err == nil || errors.Is(err, ErrRolledBack) || !strings.Contains(err.Error(), "no answer") || !strings.Contains(err.Error(), beside) || strings.Contains(err.Error(), "is back") {
		t.Errorf("misleading rollback: %v", err)
	}
	if err := os.Rename(target+".broken", target); err != nil {
		t.Fatal(err)
	}
	if err := u.Install(target, true, func(string) error { return nil }); err == nil {
		t.Error("overwrote the recovery copy")
	}
	if marker(t, beside) != "old" || u.Manual() != "recovery" {
		t.Error("lost the old app")
	}
}

func TestInstallAfterManualReinstall(t *testing.T) {
	dir := t.TempDir()
	old := fakeApp(t, dir, identity.BundleID, "0.0.1", "old")
	beside := filepath.Join(dir, ".UCU-update.app")
	if err := os.Rename(old, beside); err != nil {
		t.Fatal(err)
	}
	target := fakeApp(t, dir, identity.BundleID, "0.1.0", "reinstalled")
	u := ready(t)
	u.running, _ = os.Stat(filepath.Join(target, "Contents", "MacOS", "ucu"))
	verify := u.verify
	u.verify = Verify
	if err := u.Install(target, true, func(string) error { return nil }); err == nil || marker(t, beside) != "old" {
		t.Fatal("an ad-hoc signature allowed deleting the backup")
	}
	u.verify = verify
	if err := u.Install(target, true, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if marker(t, target) != "new" || u.Manual() != "" {
		t.Fatal("automatic updates did not resume")
	}
	if _, err := os.Stat(beside); !os.IsNotExist(err) {
		t.Error("obsolete backup remains")
	}
}

// Guards against interrupted macOS downloads leaking download-*.tmp files on disk while
// keeping any already verified staged UCU.app intact.
func TestNewCleansUpInterruptedDownloadWhileKeepingStagedApp(t *testing.T) {
	u := ready(t)
	staleTmp := filepath.Join(u.dir, "download-interrupted.tmp")
	staleZip := filepath.Join(u.dir, "download.zip")
	staleUnpacked := filepath.Join(u.dir, "unpacked")
	if err := os.WriteFile(staleTmp, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleZip, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(staleUnpacked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleUnpacked, "partial"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	restarted := newDarwin(u.dir, "0.1.0", u.feed, func(app, version string) error { return nil })
	if restarted.Ready() != "9.9.9" {
		t.Fatalf("Ready = %q after restart, want 9.9.9", restarted.Ready())
	}
	for _, p := range []string{staleTmp, staleZip, staleUnpacked} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("interrupted download artifact %s was not cleaned up on startup", p)
		}
	}
	if _, err := os.Stat(restarted.staged()); err != nil {
		t.Fatalf("verified staged app was lost: %v", err)
	}
}

// The user did what the panel asked after a failed update: it must not keep asking.
func TestManualStepsDoneAreNotAskedAgain(t *testing.T) {
	restart := func(u *Updater, target string) *Updater {
		again := newDarwin(u.dir, u.current, u.feed, func(app, version string) error { return nil })
		again.settleManual(target)
		return again
	}
	t.Run("old app put back", func(t *testing.T) {
		target := fakeApp(t, t.TempDir(), identity.BundleID, "0.1.0", "old")
		u := ready(t)
		if err := u.Install(target, true, func(string) error {
			if err := os.Rename(target, target+".broken"); err != nil {
				t.Fatal(err)
			}
			return errors.New("no answer")
		}); err == nil || u.Manual() != "recovery" {
			t.Fatalf("Install = %v, Manual = %q", err, u.Manual())
		}
		if err := os.Rename(target+".broken", target); err != nil {
			t.Fatal(err)
		}
		if again := restart(u, target); again.Manual() != "recovery" {
			t.Fatal("the hint went away with the old app still beside")
		}
		if err := os.RemoveAll(target); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(recoveryCopy(target), target); err != nil {
			t.Fatal(err)
		}
		broken := newDarwin(u.dir, u.current, u.feed, func(app, version string) error {
			if app == target {
				return errors.New("damaged")
			}
			return nil
		})
		if broken.settleManual(target); broken.Manual() != "recovery" {
			t.Fatal("the hint went away for an app that does not verify")
		}
		// The new version removes its download as it starts, before it fails to answer.
		if err := os.RemoveAll(u.staged()); err != nil {
			t.Fatal(err)
		}
		again := restart(u, target)
		if _, err := os.Stat(u.manualPath()); err == nil || again.Ready() != "" || again.failed() != "9.9.9" {
			t.Fatalf("Manual = %q, Ready = %q, failed = %q", again.Manual(), again.Ready(), again.failed())
		}
	})
	t.Run("moved to a folder that can be written", func(t *testing.T) {
		target := fakeApp(t, t.TempDir(), identity.BundleID, "0.1.0", "old")
		if err := os.Chmod(filepath.Dir(target), 0o555); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(filepath.Dir(target), 0o755)
		u := ready(t)
		if err := u.Install(target, true, func(string) error { return nil }); err == nil || u.Manual() != "manual" {
			t.Fatalf("Install = %v, Manual = %q", err, u.Manual())
		}
		if again := restart(u, target); again.Manual() != "manual" {
			t.Fatal("the hint went away while the folder is read-only")
		}
		moved := fakeApp(t, t.TempDir(), identity.BundleID, "0.1.0", "old")
		again := restart(u, moved)
		if again.Manual() != "" || again.Ready() != "9.9.9" {
			t.Fatalf("Manual = %q, Ready = %q", again.Manual(), again.Ready())
		}
		if err := again.Install(moved, false, func(string) error { return nil }); err != nil || marker(t, moved) != "new" {
			t.Fatalf("Install = %v, installed %q", err, marker(t, moved))
		}
	})
}

// A check that finds a newer release while the downloaded one is copied into place must not
// replace it then, and the version waited for is the one installed.
func TestCheckAndInstallDoNotMix(t *testing.T) {
	u := ready(t)
	target := fakeApp(t, t.TempDir(), identity.BundleID, "0.1.0", "old")
	u.verify = func(app, version string) error {
		if app == recoveryCopy(target) { // copied, about to be exchanged
			feed(t, "9.9.10", fakeApp(t, t.TempDir(), identity.BundleID, "9.9.10", "newer"), 0)
			u.feed = FeedURL()
			if err := u.Check(context.Background()); err != nil {
				t.Error(err)
			}
		}
		return nil
	}
	var started string
	if err := u.Install(target, true, func(v string) error { started = v; return nil }); err != nil {
		t.Fatal(err)
	}
	if got := marker(t, target); got != "new" || started != "9.9.9" || u.Ready() != "" {
		t.Fatalf("installed %q, started %q, Ready = %q", got, started, u.Ready())
	}

	u = ready(t)
	u.opMu.Lock() // a download going on
	if err := u.Install(target, false, func(string) error { return nil }); !errors.Is(err, errChecking) || u.Ready() != "9.9.9" {
		t.Fatalf("an automatic install during a check: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- u.Install(target, true, func(string) error { return nil }) }()
	select {
	case err := <-done:
		t.Fatalf("the user's install did not wait for the check: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	u.opMu.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryKeepsUntriedUpdate(t *testing.T) {
	u := ready(t)
	target := fakeApp(t, t.TempDir(), identity.BundleID, "9.9.8", "failed")
	beside := recoveryCopy(target)
	old := fakeApp(t, t.TempDir(), identity.BundleID, u.current, "old")
	if err := os.Rename(old, beside); err != nil {
		t.Fatal(err)
	}
	u.running, _ = os.Stat(filepath.Join(beside, "Contents", "MacOS", "ucu"))
	u.requireManual("9.9.8", "recovery")
	if u.Manual() != "recovery" {
		t.Error("downloading a later version hid the recovery prompt")
	}
	if err := u.Install(target, true, func(string) error {
		t.Fatal("started an update from the recovery copy")
		return nil
	}); err == nil {
		t.Fatal("replaced the recovery copy")
	}
	if err := os.RemoveAll(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(beside, target); err != nil {
		t.Fatal(err)
	}
	u.settleManual(target)
	if u.Ready() != "9.9.9" || u.Manual() != "" || u.failed() == "9.9.9" {
		t.Fatalf("after recovery: ready %q, prompt %q, failed %q", u.Ready(), u.Manual(), u.failed())
	}
}

func TestSlowUpdateCanStillUpgrade(t *testing.T) {
	u := ready(t)
	u.requireManual(u.current, "recovery")
	if u.Manual() != "" {
		t.Fatal("the release that eventually started would never update again")
	}
}

func TestReinstallResumesAutomaticUpdates(t *testing.T) {
	for _, version := range []string{"0.1.0", "9.9.8"} {
		t.Run(version, func(t *testing.T) {
			u := ready(t)
			u.requireManual("9.9.7", "recovery")
			dir := t.TempDir()
			old := fakeApp(t, dir, identity.BundleID, u.current, "old")
			if err := os.Rename(old, recoveryCopy(old)); err != nil {
				t.Fatal(err)
			}
			target := fakeApp(t, dir, identity.BundleID, version, "reinstalled")
			again := newDarwin(u.dir, version, u.feed, u.verify)
			again.running, _ = os.Stat(filepath.Join(target, "Contents", "MacOS", "ucu"))
			again.settleManual(target)
			if again.Manual() != "" || again.Ready() != "9.9.9" {
				t.Fatalf("blocked after reinstall: prompt %q, ready %q", again.Manual(), again.Ready())
			}
			if marker(t, recoveryCopy(target)) != "old" {
				t.Fatal("removed the recovery copy before installing")
			}
			if err := again.Install(target, false, func(string) error { return nil }); err != nil || marker(t, target) != "new" {
				t.Fatalf("automatic update after reinstall: %v", err)
			}
		})
	}
}
