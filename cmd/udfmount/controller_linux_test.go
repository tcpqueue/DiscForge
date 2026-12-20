package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"discforge/mmc"
	"golang.org/x/sys/unix"
)

func TestControllerPoll(t *testing.T) {
	in, out, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer in.Close()
	defer out.Close()
	ctx := context.Background()
	fd := int32(in.Fd())
	calls := 0
	poll := func(fds []unix.PollFd, timeout int) (int, error) {
		calls++
		if calls == 1 {
			return -1, fmt.Errorf("interrupted: %w", unix.EINTR)
		}
		return unix.Poll(fds, timeout)
	}
	if err := controllerAlive(ctx, fd, poll); err != nil || calls != 2 {
		t.Fatal(calls, err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	if err := controllerAlive(ctx, fd, unix.Poll); !errors.Is(err, context.Canceled) {
		t.Fatal("closed before mount", err)
	}
}

type sessionRead func([]byte, int64) (int, error)

func (f sessionRead) ReadAt(p []byte, off int64) (int, error) { return f(p, off) }

func TestControllerEOFWhileScanning(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in, out, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer in.Close()
	defer out.Close()
	watchController(ctx, cancel, in, make(chan struct{}))
	drive := &mmc.Drive{Context: ctx}
	calls := 0
	read := sessionRead(func(p []byte, _ int64) (int, error) {
		calls++
		if calls > 1 {
			t.Fatal("continued scanning after EOF")
		}
		if e := out.Close(); e != nil {
			t.Fatal(e)
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
			t.Fatal("reader did not cancel the probe")
		}
		// Simulate an in-flight read returning success after the cancellation.
		copy(p[1:], "NSR03")
		return len(p), nil
	})
	if _, err := firstUDF(ctx, read, []int{0, 512}); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal("accepted cancelled session", calls, err)
	}
	if !errors.Is(drive.ScanErr(), context.Canceled) {
		t.Fatal("drive still active")
	}
}

func TestControllerInput(t *testing.T) {
	for _, input := range []string{"unexpected", "unmount"} {
		t.Run(input, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			in, out := io.Pipe()
			defer out.Close()
			defer in.Close()
			watchController(ctx, cancel, in, make(chan struct{}))
			if _, e := fmt.Fprintln(out, input); e != nil {
				t.Fatal(e)
			}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
				t.Fatal("probe not cancelled")
			}
		})
	}
}
func TestControllerBusyRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in, out := io.Pipe()
	defer out.Close()
	defer in.Close()
	ready := make(chan struct{})
	requests := watchController(ctx, cancel, in, ready)
	close(ready)
	for i := 0; i < 2; i++ {
		if _, e := fmt.Fprintln(out, "unmount"); e != nil {
			t.Fatal(e)
		}
		select {
		case <-requests:
		case <-ctx.Done():
			t.Fatal("unexpected cancellation")
		case <-time.After(2 * time.Second):
			t.Fatal("missed unmount")
		}
	}
	out.Close()
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("missed disconnect after mount")
	}
}
