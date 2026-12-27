package browser

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// InstallTarget identifies a supported browser and its default profile directory.
type InstallTarget struct {
	App, Page, Profiles string
}

// HasExtension reads only the extension's registration. Chromium puts it in either
// preferences file, including when it is disabled. Unpacked extensions need not have
// an Extensions/<id> directory.
func (t InstallTarget) HasExtension() bool {
	if t.Profiles == "" {
		return false
	}
	profiles, err := os.ReadDir(t.Profiles)
	if err != nil {
		return false
	}
	for _, profile := range profiles {
		if name := profile.Name(); name != "Default" && !strings.HasPrefix(name, "Profile ") {
			continue
		}
		for _, file := range []string{"Preferences", "Secure Preferences"} {
			if registers(filepath.Join(t.Profiles, profile.Name(), file)) {
				return true
			}
		}
	}
	return false
}

// registration is what a preferences file said about the extension when last read. It is
// looked at every 3 seconds while no extension is connected, and may be some megabytes.
type registration struct {
	modified time.Time
	size     int64
	found    bool
}

var registrations sync.Map // path -> registration

func registers(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if last, ok := registrations.Load(path); ok {
		if r := last.(registration); r.modified.Equal(info.ModTime()) && r.size == info.Size() {
			return r.found
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var prefs struct {
		Extensions struct{ Settings map[string]json.RawMessage }
	}
	found := false
	if json.Unmarshal(data, &prefs) == nil {
		entry := prefs.Extensions.Settings[ExtensionID]
		found = len(entry) > 0 && entry[0] == '{'
	}
	registrations.Store(path, registration{info.ModTime(), info.Size(), found})
	return found
}

// SetupLink is a browser process that answered the version handshake.
type SetupLink struct {
	PID         int
	NeedsReload bool
}

func (h *Hub) SetupLinks() []SetupLink {
	var found []SetupLink
	for _, l := range h.all() {
		if _, ok := l.known(); ok && (l.ready || l.needsReload) {
			found = append(found, SetupLink{PID: l.pid, NeedsReload: l.needsReload})
		}
	}
	return found
}

// TryExtensionReload repeats the version handshake, which asks a running extension to
// check the manifest on disk. Chromium must handle disabled or unloaded copies itself.
func (h *Hub) TryExtensionReload(ctx context.Context, matches func(int) bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	links := h.all()
	var stale []*link
	for _, l := range links {
		if _, ok := l.known(); ok && l.needsReload && matches(l.pid) {
			stale = append(stale, l)
		}
	}
	_, _, _ = ask[map[string]any](Calls{hub: h, ctx: ctx}, stale, "hello", func(*link) any {
		return map[string]string{"build": h.build}
	})
}
