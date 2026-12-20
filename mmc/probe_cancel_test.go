package mmc

import (
	"context"
	"errors"
	"testing"
)

func TestReadCommandsCancelBetweenProbes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	d := &Drive{Context: ctx, mock: func(c, b []byte, out bool) error { calls++; cancel(); return nil }}
	_ = d.Diagnostics()
	if calls != 1 {
		t.Fatalf("sent %d commands after cancellation", calls-1)
	}
	if !errors.Is(d.Ready(), context.Canceled) {
		t.Fatal("missed cancellation")
	}
	// A write-side cleanup cannot be stopped by the read-only guard.
	d.write = true
	if e := d.flush(); e != nil || calls != 2 {
		t.Fatal(e, calls)
	}
}
