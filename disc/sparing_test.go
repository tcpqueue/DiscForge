package disc

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"testing"
)

func TestSparableExternalTables(t *testing.T) {
	for _, media := range []string{"cdrw", "dvdrw"} {
		t.Run(media, func(t *testing.T) {
			f, e := os.Open("testdata/sp-" + media + ".img.gz")
			interopOK(t, e)
			defer f.Close()
			g, e := gzip.NewReader(f)
			interopOK(t, e)
			defer g.Close()
			raw, e := io.ReadAll(io.LimitReader(g, 8192*B+1))
			interopOK(t, e)
			r := bytes.NewReader(raw)
			open := func() *Volume {
				v, e := OpenUDF(r, len(raw)/B)
				interopOK(t, e)
				v.enableMastered([]int{0})
				if v.Writable() || !v.Sparable() || v.CheckAppend() == nil {
					t.Fatal("sparable must stay read-only")
				}
				return v
			}
			v := open()
			l := raw[97*B:]
			table := func(i int) []byte { return raw[u(l, 488+4*i)*B:][:u(l, 484)] }
			base, cnt := v.v.base, v.v.packet
			spare := u(table(0), 60)
			copy(raw[spare*B:], raw[base*B:(base+cnt)*B])
			clearBytes(raw[base*B : (base+cnt)*B])
			for i := 0; i < 2; i++ {
				q := table(i)
				w(q, 56, 0)
				w(q, 52, 1)
				tag(q, 0, u(q, 12))
			}
			v = open()
			if v.v.loc(1, 0) != spare+1 || v.v.loc(cnt, 0) != base+cnt {
				t.Fatal("bad mapped packet")
			}
			interopSample(t, "remap-"+media, raw)
			table(0)[8] ^= 1
			if !open().Recovered() {
				t.Fatal("did not flag recovery")
			}
			table(0)[8] ^= 1
			q := table(1)
			w(q, 56, cnt)
			tag(q, 0, u(q, 12))
			if _, e = OpenUDF(r, len(raw)/B); e == nil {
				t.Fatal("accepted conflicting tables")
			}
			w(table(0), 52, 2)
			tag(table(0), 0, u(table(0), 12))
			open()
			for i := 0; i < 2; i++ {
				q = table(i)
				w(q, 60, 8192)
				tag(q, 0, u(q, 12))
			}
			if _, e = OpenUDF(r, len(raw)/B); e == nil {
				t.Fatal("accepted out of bounds mapping")
			}
		})
	}
}
