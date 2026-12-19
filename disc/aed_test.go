package disc

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLongAllocationCapacity(t *testing.T) {
	if ^uint(0)>>32 == 0 {
		t.Skip("64-bit images")
	}
	for _, rev := range []int{0x102, 0x150, 0x200, 0x201, 0x250, 0x260} {
		v := New("UDF", "BDXL")
		interopOK(t, v.SetUDFRevision(rev))
		large := int64(128) << 30
		v.Root.Kids = []*Node{{Source: "dry-run", Name: "large.bin", Size: int(large), Time: time.Now()}}
		for _, random := range []bool{false, true} {
			var total int64
			var e error
			if random {
				total, e = v.EstimateRandom(0, maxUDFImageBlocks)
			} else {
				total, e = v.EstimateTrack(0, maxUDFImageBlocks, 32)
			}
			interopOK(t, e)
			if total <= large || total > int64(maxUDFImageBlocks)*B {
				t.Fatal(rev, total)
			}
		}
	}
}
func TestAEDMultiPage(t *testing.T) {
	const n = 540
	for _, rev := range []int{0x102, 0x150, 0x200, 0x201, 0x250, 0x260} {
		dir := t.TempDir()
		data := make([]byte, n*B)
		for i := 0; i < n; i++ {
			w(data[i*B:], 0, i)
		}
		path := filepath.Join(dir, "aed.bin")
		interopOK(t, os.WriteFile(path, data, 0600))
		check := func(v *Volume) {
			x := v.Root.Find("aed.bin")
			var got bytes.Buffer
			interopOK(t, x.Stream(v.R, &got))
			if !bytes.Equal(got.Bytes(), data) {
				t.Fatal("wrong data", rev)
			}
		}
		split := func(v *Volume) {
			x := v.Root.Find("aed.bin")
			start := x.Ext[0].LBA
			x.Ext = nil
			for i := 0; i < n; i++ {
				x.Ext = append(x.Ext, Extent{start + i, B})
			}
		}
		newVol := func() *Volume {
			v := New("UDF", "AED")
			interopOK(t, v.SetUDFRevision(rev))
			_, e := v.Root.Add(path)
			interopOK(t, e)
			return v
		}
		const capacity = 4096
		img := make([]byte, capacity*B)
		v := newVol()
		for g := 0; g < 2; g++ {
			f, e := os.CreateTemp(dir, "rnd")
			interopOK(t, e)
			p, e := v.PrepareRandomUDF(f, v.End, capacity)
			interopOK(t, e)
			_, e = f.ReadAt(img[v.End*B:p.End*B], 0)
			interopOK(t, e)
			interopOK(t, f.Close())
			for _, at := range []int{256, capacity - 257, capacity - 1} {
				copy(img[at*B:], p.Anchor(at))
			}
			v, e = OpenUDF(bytes.NewReader(img), p.End)
			interopOK(t, e)
			interopOK(t, v.BindRandomUDF(p))
			check(v)
			if g == 0 {
				split(v)
			}
		}
		interopSample(t, fmt.Sprintf("aed-random-%x", rev), img)
		if rev < 0x200 {
			continue
		}
		a, b := filepath.Join(dir, "a.iso"), filepath.Join(dir, "b.iso")
		interopOK(t, newVol().Save(a))
		first, e := os.ReadFile(a)
		interopOK(t, e)
		q, e := OpenUDF(bytes.NewReader(first), len(first)/B)
		interopOK(t, e)
		split(q)
		interopOK(t, q.Save(b))
		raw, e := os.ReadFile(b)
		interopOK(t, e)
		q, e = OpenUDF(bytes.NewReader(raw), len(raw)/B)
		interopOK(t, e)
		check(q)
		interopSample(t, fmt.Sprintf("aed-vat-%x", rev), raw)
		if rev >= 0x250 {
			f, e := os.OpenFile(b, os.O_RDWR, 0)
			interopOK(t, e)
			q.masterMetadata(f, q.v.mapping)
			interopOK(t, f.Close())
			raw, e = os.ReadFile(b)
			interopOK(t, e)
			q, e = OpenUDF(bytes.NewReader(raw), len(raw)/B)
			interopOK(t, e)
			check(q)
			interopSample(t, fmt.Sprintf("aed-master-%x", rev), raw)
			pos := q.v.loc(len(q.v.mapping)-1, 1)
			for pos > 0 && h(raw[pos*B:], 0) != 258 {
				pos--
			}
			if pos == 0 {
				t.Fatal("no AED")
			}
			raw[pos*B+8] ^= 1
			q, e = OpenUDF(bytes.NewReader(raw), len(raw)/B)
			interopOK(t, e)
			if !q.Recovered() || q.Writable() {
				t.Fatal("accepted corrupted chain")
			}
			check(q)
		}
	}
}
func TestAEDCycleAndCRC(t *testing.T) {
	x := make([]Extent, 400)
	for i := range x {
		x[i] = Extent{100 + i, B}
	}
	q, a := chainFile(efe(5, 5, 1, 17, len(x)*B, 1, time.Now(), nil, nil, 0), x, 0, 0, 0, 0x201)
	v := vat{limit: 1000, recordedEnd: 1000, extentBudget: 5000}
	decode := func() (err error) { defer caught(&err); v.payload(bytes.NewReader(a), q, &Node{}, 0); return }
	interopOK(t, decode())
	a[44] ^= 1
	if decode() == nil {
		t.Fatal("CRC")
	}
	a[44] ^= 1
	w(a, 24+u(a, 20)-16+4, 0)
	tag(a[:24+u(a, 20)], 258, 0)
	if decode() == nil {
		t.Fatal("cycle")
	}
}
