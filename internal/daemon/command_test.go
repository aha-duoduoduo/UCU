package daemon

import (
	"context"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"

	"ucu/internal/engine"
)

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
