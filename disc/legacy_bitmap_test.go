package disc

import (
	"bytes"
	"os"
	"testing"
)

func TestLegacyBitmapOffset(t *testing.T) {
	const capacity = 3072
	for _, rev := range []int{0x102, 0x150, 0x200, 0x201, 0x250, 0x260} {
		v := New("UDF", "OLD")
		interopOK(t, v.SetUDFRevision(rev))
		f, e := os.CreateTemp(t.TempDir(), "stage")
		interopOK(t, e)
		p, e := v.PrepareRandomUDF(f, 0, capacity)
		interopOK(t, e)
		image := make([]byte, capacity*B)
		_, e = f.ReadAt(image[:p.End*B], 0)
		interopOK(t, e)
		interopOK(t, f.Close())
		for _, lba := range []int{256, capacity - 1, capacity - 257} {
			copy(image[lba*B:], p.Anchor(lba))
		}
		for _, lba := range []int{p.End - 61, p.End - 29} {
			d := image[lba*B:][:512]
			if u(d, 60) != 0 || u(d, 64) == 0 || u(d, 68) == 0 {
				t.Fatal("wrong offset")
			}
			copy(d[60:68], d[64:72])
			w(d, 68, 0)
			randomTag(d, 5, lba, rev)
		}
		src := bytes.NewReader(image)
		old, e := InspectRandomUDF(src, capacity)
		interopOK(t, e)
		prev, e := OpenUDF(src, old.End)
		interopOK(t, e)
		interopOK(t, prev.BindRandomUDF(old))
		interopOK(t, prev.Root.Folder("新增"))
		next, e := os.CreateTemp(t.TempDir(), "next")
		interopOK(t, e)
		_, e = prev.PrepareRandomUDF(next, old.End, capacity)
		interopOK(t, e)
		interopOK(t, next.Close())
	}
}
