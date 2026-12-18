package disc

import (
	"bytes"
	"fmt"
	"io"
	"testing"
)

type countedDisc struct {
	*bytes.Reader
	requests int
	bad      int64
}

func (c *countedDisc) ReadAt(b []byte, off int64) (int, error) {
	c.requests += (len(b) + 16*B - 1) / (16 * B)
	if off <= c.bad && off+int64(len(b)) > c.bad {
		return 0, io.ErrUnexpectedEOF
	}
	return c.Reader.ReadAt(b, off)
}

func TestDirectoryScan(t *testing.T) {
	for _, kind := range []string{"ISO", "UDF"} {
		v := New(kind, "DiscForge")
		for i := 0; i < 140; i++ {
			if e := v.Root.Folder(fmt.Sprintf("目录%04d", i)); e != nil {
				t.Fatal(e)
			}
		}
		var buf bytes.Buffer
		if e := v.Build(&buf, 0, 65536); e != nil {
			t.Fatal(e)
		}
		r := &countedDisc{bytes.NewReader(buf.Bytes()), 0, -1}
		end := buf.Len() / B
		q, e := ReadProject(r, []int{0}, end, nil)
		if e != nil {
			t.Fatal(e)
		}
		before := r.requests
		r.requests = 0
		fast, e := ReadDirectory(r, []int{0}, end, nil, true)
		if e != nil {
			t.Fatal(e)
		}
		if fast.R != r || len(q.Root.Kids) != len(fast.Root.Kids) || fast.Format != kind {
			t.Fatal("stale reader or wrong directory")
		}
		for _, n := range q.Root.Kids {
			if fast.Root.Find(n.Name) == nil {
				t.Fatal(n.Name)
			}
		}
		t.Log(kind, before, r.requests)
		if r.requests > before || kind == "UDF" && r.requests*3 > before {
			t.Fatal("ineffective read-ahead")
		}
	}
}

func TestDirectoryFallback(t *testing.T) {
	data := make([]byte, 20*B)
	data[B] = 77
	source := &countedDisc{bytes.NewReader(data), 0, 3 * B}
	d := &directoryReader{source: source, end: 20}
	b := make([]byte, B)
	if _, e := d.ReadAt(b, 0); e != nil {
		t.Fatal(e)
	}
	if _, e := d.ReadAt(b, B); e != nil || b[0] != 77 || source.requests != 3 {
		t.Fatal("read-ahead fallback", e, source.requests)
	}
	if _, e := d.ReadAt(b, 3*B); e == nil {
		t.Fatal("hidden read error")
	}
	if _, e := d.ReadAt(b, B); e != nil || b[0] != 77 || source.requests != 4 {
		t.Fatal("uncached requested sector")
	}
	data[B] = 66
	other := &directoryReader{source: source, end: 20}
	if _, e := other.ReadAt(b, B); e != nil || b[0] != 66 {
		t.Fatal("stale data between reads")
	}
}
