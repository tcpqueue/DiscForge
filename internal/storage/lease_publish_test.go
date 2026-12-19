package storage

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestLeasePublishWhileCleaning(t *testing.T) {
	journal, base := t.TempDir(), t.TempDir()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				cleanAt(journal)
			}
		}
	}()
	finish := sync.OnceFunc(func() { close(stop); <-done })
	defer finish()
	for i := 0; i < 16; i++ {
		l, e := leaseAt(journal, base)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = os.Stat(l.record); e != nil {
			t.Fatal(e)
		}
		if _, e = os.Stat(l.file.Name()); !os.IsNotExist(e) {
			t.Fatal("temporary record visible", e)
		}
		cleanAt(journal)
		if _, e = os.Stat(filepath.Join(l.Dir, ".owner")); e != nil {
			t.Fatal("active lease deleted", e)
		}
		if e = l.Close(); e != nil {
			t.Fatal(e)
		}
		if _, e = os.Stat(l.Dir); !os.IsNotExist(e) {
			t.Fatal("stage survived", e)
		}
	}
	finish()
	left, e := os.ReadDir(journal)
	if e != nil || len(left) > 0 {
		t.Fatal("remaining records", left, e)
	}
}
