package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestRejectUnsafeURLArgument(t *testing.T) {
	for _, address := range []string{"https://example.test/a\" b", "https://example.test/a\nb"} {
		if _, err := OpenURL(address, "nonexistent-test-browser.exe"); err == nil || !strings.Contains(err.Error(), "percent-encode") {
			t.Errorf("unsafe address passed on: %v", err)
		}
	}
}

func TestExpandAppPath(t *testing.T) {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		t.Skip("SystemRoot is not set")
	}
	raw := `"%SystemRoot%\System32\notepad.exe"`
	want := filepath.Join(sysRoot, "System32", "notepad.exe")
	if got := expandAppPath(raw, registry.EXPAND_SZ); !strings.EqualFold(got, want) {
		t.Fatalf("expandAppPath(EXPAND_SZ) = %q, want %q", got, want)
	}
	if got := expandAppPath(raw, registry.SZ); got != `%SystemRoot%\System32\notepad.exe` {
		t.Fatalf("expandAppPath(SZ) = %q, want unexpanded path", got)
	}
}
