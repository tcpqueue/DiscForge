package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReclaimOnlyOwnAbandonedStage(t *testing.T) {
	ledger, base := t.TempDir(), t.TempDir()
	makeLease := func() *Lease {
		l, e := leaseAt(ledger, base)
		if e != nil {
			t.Fatal(e)
		}
		return l
	}
	active, dead, tampered := makeLease(), makeLease(), makeLease()
	defer active.Close()
	dead.file.Close()
	tampered.file.Close()
	if e := os.WriteFile(filepath.Join(tampered.Dir, ".owner"), make([]byte, 32), 0600); e != nil {
		t.Fatal(e)
	}
	foreign := filepath.Join(base, "discforge.work-0123456789abcdef0123456789abcdef")
	if e := os.Mkdir(foreign, 0700); e != nil {
		t.Fatal(e)
	}
	cleanAt(ledger)
	if _, e := os.Stat(dead.Dir); !os.IsNotExist(e) {
		t.Fatal("orphan", e)
	}
	for _, p := range []string{foreign, active.Dir, tampered.Dir} {
		if _, e := os.Stat(p); e != nil {
			t.Fatal(e)
		}
	}
}
