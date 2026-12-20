package main

import (
	"context"
	"errors"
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
