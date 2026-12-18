package disc

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUnsafeExportNames(t *testing.T) {
	dst := t.TempDir()
	for _, s := range []string{"..", "CON .log", "COM¹.txt", "lpt²", "Lpt³.abc", "CONIN$", "ConOut$.dat", "bad:stream", "bad\\path", "file. ", "\xff"} {
		n := Node{Name: s}
		if valid(s) || n.Export(nil, dst) == nil {
			t.Errorf("unsafe name %q", s)
		}
	}
	for _, s := range []string{"console.txt", "com12.txt", "中文.txt", ".config"} {
		if !valid(s) {
			t.Errorf("valid name %q", s)
		}
	}
}

func TestChangedSource(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "file")
	if err := os.WriteFile(p, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	v := New("ISO", "change")
	n, err := v.Root.Add(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(p, p+"-old"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(p, n.Time, n.Time); err != nil {
		t.Fatal(err)
	}
	if n.Stream(nil, io.Discard) == nil || v.Clone().Build(io.Discard, 0, 1024) == nil {
		t.Fatal("replacement accepted")
	}
	if err = os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(p+"-old", p); err == nil && n.Stream(nil, io.Discard) == nil {
		t.Fatal("link accepted")
	}
}

func TestTruncatedVolume(t *testing.T) {
	v := New("ISO", "bounds")
	var b bytes.Buffer
	if err := v.Build(&b, 0, 1024); err != nil {
		t.Fatal(err)
	}
	end := b.Len() / B
	if _, err := Open(bytes.NewReader(b.Bytes()[:b.Len()-B]), 0, end-1); err == nil {
		t.Fatal("truncated image accepted")
	}
	desc := b.Bytes()[17*B:]
	both(desc, 158, end)
	if _, err := OpenISO(bytes.NewReader(b.Bytes()), 0); err == nil {
		t.Fatal("directory beyond volume accepted")
	}
}

func TestVATRecordedBounds(t *testing.T) {
	v := vat{base: 272, limit: 10000, recordedEnd: 544, extentBudget: 16}
	b := efe(1, 5, 0, 18, 2*B, 1, time.Time{}, nil, []Extent{{543, 2 * B}}, 272)
	var err error
	func() { defer caught(&err); v.payload(nil, b, &Node{}, 0) }()
	if err == nil {
		t.Fatal("read past recorded sectors")
	}
}

type changeOnWrite func([]byte) (int, error)

func (f changeOnWrite) Write(p []byte) (int, error) { return f(p) }

func TestSourceChangesDuringStream(t *testing.T) {
	p := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(p, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	n, err := New("ISO", "test").Root.Add(p)
	if err != nil {
		t.Fatal(err)
	}
	modified := false
	err = n.Stream(nil, changeOnWrite(func(b []byte) (int, error) {
		when := n.Time.Add(-time.Hour)
		if e := os.Chtimes(p, when, when); e != nil {
			t.Fatal(e)
		}
		modified = true
		return len(b), nil
	}))
	if !modified || err == nil {
		t.Fatal("accepted source changed during copy")
	}
}
