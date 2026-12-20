package disc

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReviewISO(t *testing.T) {
	for _, mode := range []string{"inline", "repack"} {
		v := New("ISO", "Test")
		n := &Node{Name: "sample", Time: time.Unix(1700000000, 0), Size: 4}
		if mode == "inline" {
			n.Inline = []byte("keep")
		} else {
			n.repack = true
			n.Ext = []Extent{{99, 4}}
			v.R = bytes.NewReader(append(make([]byte, 99*B), []byte("keep")...))
		}
		v.Root.Kids = []*Node{n}
		var raw bytes.Buffer
		interopOK(t, v.Clone().Build(&raw, 0, 2048))
		q, e := OpenISO(bytes.NewReader(raw.Bytes()), 0)
		interopOK(t, e)
		k := q.Root.Find("sample")
		if k == nil {
			t.Fatal("missing")
		}
		var got bytes.Buffer
		e = k.Stream(q.R, &got)
		t.Logf("%s directory size=%d ext=%v got=%q streamErr=%v", mode, k.Size, k.Ext, got.String(), e)
		if e != nil || got.String() != "keep" {
			t.Fatal("payload mismatch")
		}
		err := v.Save(filepath.Join(t.TempDir(), "test.iso"))
		interopOK(t, err)
	}
}

func TestReviewTree(t *testing.T) {
	for _, name := range []string{"case", "duplicate"} {
		a := New("ISO", "Sample")
		b := New("ISO", "Sample")
		a.Root.Kids = []*Node{{Name: "a.txt"}, {Name: "A.txt"}}
		b.Root.Kids = []*Node{{Name: "a.txt"}, {Name: "A.txt"}}
		if name == "duplicate" {
			a.Root.Kids[1].Name = "a.txt"
			b.Root.Kids[1].Name = "unrelated"
		}
		verify := func() (err error) { defer caught(&err); verifyTree(a.Root, b, nil, Progress(nil)); return nil }
		if (verify() != nil) != (name == "duplicate") {
			t.Fatal(name)
		}
	}
	for _, same := range []bool{false, true} {
		a, b := New("ISO", "Sample"), New("UDF", "Sample")
		if same {
			a.Root.Kids = []*Node{{Name: "CON"}}
		}
		b.Root.Kids = []*Node{{Name: "CON"}}
		before := len(a.Root.Kids)
		if a.MergeOther(b) != nil || !a.Mixed || len(a.Root.Kids) != before+1 || b.Root.Kids[0].Other || a.Writable() {
			t.Fatal("历史目录无法只读合并")
		}
		if !same && a.Root.Kids[0].Export(nil, t.TempDir()) == nil {
			t.Fatal("invalid name exported")
		}
	}
	v := New("UDF", strings.Repeat("光", 15))
	interopOK(t, v.ValidateLabel())
	a := strings.Repeat(" ", 104) + "z"
	if !valid(shorten(a)) {
		t.Fatal(shorten(a))
	}
	long := strings.Repeat("a", 105) + ".part." + strings.Repeat("b", 50)
	parent := &Node{Kids: []*Node{{Name: shorten(long)}}}
	if x := SafeName(parent, long); !valid(x) || len(wide(x)) > 206 || !strings.HasSuffix(x, " (2)") {
		t.Fatal(x)
	}
}

func TestReviewUDF(t *testing.T) {
	raw := vatFixture(t)
	n := len(raw) / B
	q, e := OpenUDF(bytes.NewReader(raw), n)
	interopOK(t, e)
	if q.CheckMedium([]int{0}, n+16, nil) == nil {
		t.Fatal("stale VAT accepted")
	}
	q.v.protected = true
	if q.Writable() || q.CheckAppend() == nil {
		t.Fatal("protected volume writable")
	}
	q.v.revision = 0x250
	file := filepath.Join(t.TempDir(), "master.iso")
	interopOK(t, q.MasterUDF(file))
	master, e := os.ReadFile(file)
	interopOK(t, e)
	for _, kind := range []string{"primary", "both", "bad-fsd", "crc"} {
		x := append([]byte{}, master...)
		l := x[97*B:][:510]
		w(l, 486, 0xffffffff)
		if kind == "bad-fsd" {
			copy(l, master[97*B:])
			w(l, 252, 0x100000)
		}
		if kind != "crc" {
			tag(l, 6, 97)
		}
		if kind == "both" {
			a := u(x[256*B:], 28)
			for i := a; i < a+16; i++ {
				d := x[i*B:][:510]
				if h(d, 0) == 6 {
					w(d, 486, 0xffffffff)
					tag(d, 6, i)
				}
			}
		}
		got, e := OpenUDF(bytes.NewReader(x), len(x)/B)
		if e != nil || !got.Recovered() || got.Writable() {
			t.Fatal(kind, e)
		}
	}
}

func TestReviewCD(t *testing.T) {
	for _, rev := range []int{0x102, 0x150} {
		v := New("UDF", "Test")
		interopOK(t, v.SetUDFRevision(rev))
		v.trackBlock = 1
		var initial bytes.Buffer
		interopOK(t, v.Build(&initial, 0, 4096))
		old := initial.Len() / B
		a, e := ReadProject(bytes.NewReader(initial.Bytes()), []int{0}, old, nil)
		interopOK(t, e)
		start := old + 71
		a.trackBlock = 1
		var tail bytes.Buffer
		interopOK(t, a.Build(&tail, start, 4096))
		all := append(append(initial.Bytes(), make([]byte, (start-old)*B)...), tail.Bytes()...)
		b, e := ReadProject(bytes.NewReader(all), []int{0, start}, len(all)/B, nil)
		interopOK(t, e)
		t.Logf("UDF %x CD start=%d length=%d writable=%t", rev, start, b.End-b.Start, b.Writable())
		q, e := Open(bytes.NewReader(all), start, len(all)/B)
		if e != nil || q.Start != start {
			t.Fatal("wrong track", e)
		}
		if !b.Writable() {
			t.Fatal("not writable")
		}
	}
}

func TestReviewJoliet(t *testing.T) {
	v := New("ISO", "Check")
	for _, s := range []string{"\ue000", "😀"} {
		interopOK(t, v.Root.Folder(s))
	}
	var raw bytes.Buffer
	interopOK(t, v.Build(&raw, 0, 1024))
	b := raw.Bytes()
	j := b[17*B:]
	tab := b[u(j, 140)*B:]
	tab = tab[10:]
	first := text(tab[8 : 8+int(tab[0])])
	root := b[u(j, 158)*B:]
	for i := 0; i < 2; i++ {
		root = root[int(root[0]):]
	}
	dirFirst := text(root[33 : 33+int(root[32])])
	if first != dirFirst || first != "😀" {
		t.Fatal(first, dirFirst)
	}
}

func TestReviewCapacity(t *testing.T) {
	v := New("ISO", "Check")
	var b bytes.Buffer
	err := v.Build(&b, 0, 319)
	if err == nil || b.Len() != 0 {
		t.Fatal("wrote before checking capacity", b.Len())
	}
}

func TestReviewBounds(t *testing.T) {
	v := New("ISO", "Test")
	var out bytes.Buffer
	interopOK(t, v.Build(&out, 0, 2048))
	b := out.Bytes()
	root := u(b[17*B:], 158)
	b[root*B] = 3
	if _, e := OpenISO(bytes.NewReader(b), 0); e == nil || strings.Contains(e.Error(), "runtime error") {
		t.Fatal(e)
	}
	for _, rev := range []int{0x102, 0x150, 0x200, 0x201, 0x250, 0x260} {
		v = New("UDF", strings.Repeat("光", 15))
		interopOK(t, v.SetUDFRevision(rev))
		plan, e := v.EstimateTrack(0, 4096, 16)
		interopOK(t, e)
		out.Reset()
		interopOK(t, v.Build(&out, 0, 4096))
		if plan != int64(out.Len()) {
			t.Fatal(plan, out.Len())
		}
		q, e := OpenUDF(bytes.NewReader(out.Bytes()), out.Len()/B)
		if e != nil || q.Label != v.Label {
			t.Fatal(rev, e, q)
		}
	}
}
