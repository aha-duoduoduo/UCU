package daemon

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"ucu/internal/engine"
)

func TestSessionThroughOneShotShells(t *testing.T) {
	t.Setenv("UCU_CURSOR", "0")
	d := &daemon{eng: engine.New(nil)}
	defer d.stopped.Store(true)
	run := func(file bool) string {
		body := "echo ready; read line"
		shell, flag, ext := "/bin/sh", "-c", ".sh"
		if runtime.GOOS == "windows" {
			shell, flag, ext, body = "cmd.exe", "/c", ".cmd", "@echo ready & set /p line="
		}
		args := []string{flag, body}
		if file {
			path := filepath.Join(t.TempDir(), "script"+ext)
			if err := os.WriteFile(path, []byte(body+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			args = []string{path, "-c"}
			if runtime.GOOS == "windows" {
				args = []string{flag, path}
			}
		}
		cmd := exec.CommandContext(t.Context(), shell, args...)
		return shellSession(t, d, cmd)
	}
	direct, done := d.commandCall(os.Getpid(), time.Now().UnixNano(), "same", func() {})
	done()
	one, two := run(false), run(false)
	if one != direct || two != direct {
		t.Error("a fresh shell per command lost the calling program's session")
	}
	a, b := run(true), run(true)
	if a == b || a == one || b == two {
		t.Error("separate script runs shared approvals")
	}
}

func shellSession(t *testing.T, d *daemon, cmd *exec.Cmd) string {
	t.Helper()
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	id, done := d.commandCall(cmd.Process.Pid, time.Now().UnixNano(), "same", func() {})
	done()
	_, _ = io.WriteString(in, "end\n")
	in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCommandSessionEndsWithCaller(t *testing.T) {
	if os.Getenv("UCU_TEST_CALLER") == "1" {
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	t.Setenv("UCU_CURSOR", "0")
	d := &daemon{eng: engine.New(nil)}
	start := func() (int, func()) {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestCommandSessionEndsWithCaller$")
		cmd.Env = append(os.Environ(), "UCU_TEST_CALLER=1")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd.Process.Pid, func() {
			in.Close()
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
		}
	}
	first, exit := start()
	second, leave := start()
	defer leave()
	call := func(pid int) (string, context.Context, func()) {
		ctx, stop := context.WithCancel(t.Context())
		id, done := d.commandCall(pid, time.Now().UnixNano(), "same", stop)
		return id, ctx, done
	}
	original, _, finish := call(first)
	finish()
	again, pending, done := call(first)
	defer done()
	other, waiting, end := call(second)
	defer end()
	if original != again || other == original {
		t.Fatal("two calls from one program must share approvals, two programs must not")
	}
	exit()
	select {
	case <-pending.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("a request is still waiting after its caller exited")
	}
	if waiting.Err() != nil {
		t.Fatal("exiting one caller withdrew another program's request")
	}
}
