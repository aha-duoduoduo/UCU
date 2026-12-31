package daemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"ucu/internal/engine"
)

func TestBatchSessionsWithSpaces(t *testing.T) {
	t.Setenv("UCU_CURSOR", "0")
	d := &daemon{eng: engine.New(nil)}
	defer d.stopped.Store(true)
	run := func(line string) string {
		cmd := exec.CommandContext(t.Context(), "cmd.exe")
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: "cmd.exe /d /c " + line}
		return shellSession(t, d, cmd)
	}
	direct, done := d.commandCall(os.Getpid(), time.Now().UnixNano(), "same", func() {})
	done()
	if run("echo sample.cmd & set /p line=") != direct {
		t.Error("a batch filename passed to echo changed the session")
	}
	first := ""
	for _, name := range []string{"first file.bat", "second file.cmd"} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte("@echo ready & set /p line=\r\n"), 0600); err != nil {
			t.Fatal(err)
		}
		// Explorer wraps the whole command in another pair of quotes on double-click.
		id := run(`""` + path + `" "`)
		if id == direct || id == first {
			t.Errorf("%s shared its caller's or another batch file's approvals", name)
		}
		first = id
	}
}
