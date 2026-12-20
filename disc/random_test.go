package disc

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Apply only the new recording and three anchor updates to a memory disc.
// A failure to validate any copy must prevent the next generation.
func TestRandomGenerations(t *testing.T) {
	for _, rev := range []int{0x102, 0x150, 0x200, 0x201, 0x250, 0x260} {
		t.Run(RevisionName(rev), func(t *testing.T) {
			const capacity = 3072
			dir := t.TempDir()
			image := make([]byte, capacity*B)
			r := bytes.NewReader(image)
			v := New("UDF", "四次记录")
			interopOK(t, v.SetUDFRevision(rev))
			var previous RandomUDF
			for generation := 1; generation <= 4; generation++ {
				name := fmt.Sprintf("保留%d.txt", generation)
				path := filepath.Join(dir, name)
				interopOK(t, os.WriteFile(path, []byte(name), 0600))
				interopOK(t, v.Root.Stage([]string{path}))
				if generation == 3 && !v.Root.Remove("保留2.txt") {
					t.Fatal("missing old file")
				}
				start := v.End
				f, e := os.CreateTemp(dir, "stage")
				interopOK(t, e)
				p, e := v.PrepareRandomUDF(f, start, capacity)
				interopOK(t, e)
				if p.End <= start || p.Key == previous.Key || p.End > RandomLimit(capacity) {
					t.Fatal("invalid generation", p)
				}
				_, e = f.ReadAt(image[start*B:p.End*B], 0)
				interopOK(t, e)
				interopOK(t, f.Close())
				if generation > 1 {
					old, e := InspectRandomUDF(r, capacity)
					interopOK(t, e)
					if old != previous {
						t.Fatal("writing new payload changed old volume")
					}
				}
				for _, at := range []int{256, capacity - 257, capacity - 1} {
					copy(image[at*B:], p.Anchor(at))
					if rev < 0x200 {
						for _, off := range []int{20, 28} {
							lba := u(p.Anchor(at), off)
							if h(image[lba*B:], 62) != 2 {
								t.Fatal("wrong primary interchange level")
							}
						}
					}
				}
				v, e = OpenUDF(r, p.End)
				interopOK(t, e)
				if generation > 1 && v.BindRandomUDF(previous) == nil {
					t.Fatal("accepted a stale plan")
				}
				interopOK(t, v.BindRandomUDF(p))
				for i := 1; i <= generation; i++ {
					key := fmt.Sprintf("保留%d.txt", i)
					n := v.Root.Find(key)
					if generation >= 3 && i == 2 {
						if n != nil {
							t.Fatal("hidden file reappeared")
						}
						continue
					}
					if n == nil {
						t.Fatal("lost file", key)
					}
					var got bytes.Buffer
					interopOK(t, n.Stream(r, &got))
					if got.String() != key {
						t.Fatal(key, got.String())
					}
				}
				previous = p
			}
			for _, at := range []int{256, capacity - 257, capacity - 1, v.End - 64, v.End - 32, v.End - 48} {
				image[at*B+4] ^= 1
				if _, e := InspectRandomUDF(r, capacity); e == nil {
					t.Fatal("bad descriptor accepted", at)
				}
				f, e := os.CreateTemp(dir, "refuse")
				interopOK(t, e)
				if _, e = v.PrepareRandomUDF(f, v.End, capacity); e == nil {
					t.Fatal("bad plan accepted", at)
				}
				info, e := f.Stat()
				interopOK(t, e)
				interopOK(t, f.Close())
				if info.Size() != 0 {
					t.Fatal("wrote before checking medium")
				}
				image[at*B+4] ^= 1
			}
		})
	}
}
