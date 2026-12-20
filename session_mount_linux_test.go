package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestAuditMountCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := startSession(ctx, exec.Command("/bin/sh", "-c", "read request"))
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Fatal(err)
	}
}
func TestAuditMountBusyRetry(t *testing.T) {
	const drive = "/dev/fake-discforge-test"
	m, e := startSession(context.Background(), exec.Command("/bin/sh", "-c", "echo /private/disc; read cmd; echo busy; read cmd"))
	if e != nil {
		t.Fatal(e)
	}
	mountMu.Lock()
	defer mountMu.Unlock()
	m.ref.id = "simulation"
	sessions[drive] = m
	defer func() { m.in.Close(); delete(sessions, drive) }()
	if e = closeSession(drive); e == nil || !strings.Contains(e.Error(), "占用") || sessions[drive] != m {
		t.Fatal("lost busy mount", e)
	}
	if e = closeSession(drive); e != nil || sessions[drive] != nil {
		t.Fatal("failed retry", e)
	}
}

// A timeout is not an acknowledgement. The next attempt must drain the
// previous response before issuing another command to the helper.
func TestSessionDelayedReply(t *testing.T) {
	for _, reply := range []string{"busy", "error"} {
		t.Run(reply, func(t *testing.T) {
			const drive = "/dev/test-discforge-delay"
			gate, signal, e := os.Pipe()
			if e != nil {
				t.Fatal(e)
			}
			defer signal.Close()
			defer gate.Close()
			cmd := exec.Command("/bin/sh", "-c", `echo /private/disc;read a;read go <&3;echo "$1";read b;test "$a:$b" = unmount:unmount`, "sh", reply)
			cmd.ExtraFiles = []*os.File{gate}
			m, e := startSession(context.Background(), cmd)
			if e != nil {
				t.Fatal(e)
			}
			mountMu.Lock()
			defer mountMu.Unlock()
			sessions[drive] = m
			defer func() { m.in.Close(); delete(sessions, drive) }()
			for i := 0; i < 2; i++ {
				if e = closeSessionWithin(drive, 20*time.Millisecond); e == nil || !strings.Contains(e.Error(), "尚未完成") {
					t.Fatal(e)
				}
			}
			if _, e = signal.WriteString("go\n"); e != nil {
				t.Fatal(e)
			}
			if e = closeSession(drive); e != nil || sessions[drive] != nil {
				t.Fatal("stale reply", e)
			}
		})
	}
}
func TestSessionBrokenPipe(t *testing.T) {
	const drive = "/dev/test-discforge-exit"
	m, e := startSession(context.Background(), exec.Command("/bin/sh", "-c", "exec 0<&-;echo /private/disc;sleep 0.05"))
	if e != nil {
		t.Fatal(e)
	}
	mountMu.Lock()
	defer mountMu.Unlock()
	sessions[drive] = m
	defer func() { m.in.Close(); delete(sessions, drive) }()
	if e = closeSession(drive); e != nil || sessions[drive] != nil {
		t.Fatal("not reaped", e)
	}
}
func TestSessionDrainOnExit(t *testing.T) {
	m, e := startSession(context.Background(), exec.Command("/bin/sh", "-c", "echo /private/disc;read request;echo busy;echo busy"))
	if e != nil {
		t.Fatal(e)
	}
	defer m.in.Close()
	if _, e = io.WriteString(m.in, "unmount\n"); e != nil {
		t.Fatal(e)
	}
	select {
	case <-m.done:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked reader")
	}
}
func TestCancelledSessionStillOwnsDevice(t *testing.T) {
	const drive = "/dev/test-discforge-pending"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gate, signal, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer gate.Close()
	defer signal.Close()
	ready, started, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer ready.Close()
	defer started.Close()
	// Simulate an authorization process that cannot be interrupted. It has
	// its own lifetime after EOF on the application's control pipe.
	cmd := exec.Command("/bin/sh", "-c", `trap '' INT;echo r >&4;read request;read go <&3;exit 0`)
	cmd.ExtraFiles = []*os.File{gate, started}
	result := make(chan error, 1)
	go func() { _, e := sessionWithCommand(ctx, drive, cmd); result <- e }()
	if e := ready.SetReadDeadline(time.Now().Add(3 * time.Second)); e != nil {
		t.Fatal(e)
	}
	if _, e = ready.Read(make([]byte, 1)); e != nil {
		t.Fatal(e)
	}
	cancel()
	select {
	case e = <-result:
		if !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel blocked")
	}
	if releaseForDevice(drive) == nil {
		t.Fatal("exclusive access allowed while helper is alive")
	}
	if _, e = sessionWithCommand(context.Background(), drive, exec.Command("/bin/true")); e == nil || !strings.Contains(e.Error(), "等待") {
		t.Fatal(e)
	}
	signal.Close()
	for until := time.Now().Add(3 * time.Second); releaseForDevice(drive) != nil; time.Sleep(time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("device still reserved after exit")
		}
	}
}
