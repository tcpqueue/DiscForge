package main

import (
	"discforge/internal/storage"
	"os"
	"testing"
	"time"
)

func TestAuditDragLifetime(t *testing.T) {
	if activeDrop != nil || len(stagedDrops) != 0 {
		t.Fatal("unexpected drag state")
	}
	defer closeDrops()
	for _, accepted := range []bool{false, true} {
		l, e := storage.LeaseDir(t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		activeDrop = l
		dragging = true
		cleanDrops(time.Now().Add(time.Hour), false)
		if _, e = os.Stat(l.Dir); e != nil {
			t.Fatal("active drop expired")
		}
		finishDrag(accepted)
		cleanDrops(time.Now(), false)
		cleaningDrops.Wait()
		_, e = os.Stat(l.Dir)
		if (e == nil) != accepted || dragging || activeDrop != nil {
			t.Fatal(accepted, e)
		}
		cleanDrops(time.Now().Add(time.Hour), false)
		cleaningDrops.Wait()
		if _, e = os.Stat(l.Dir); !os.IsNotExist(e) {
			t.Fatal("leaked drop", e)
		}
	}
}
