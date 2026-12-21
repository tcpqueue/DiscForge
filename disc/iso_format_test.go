package disc

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"testing"
)

func TestISOFormatNames(t *testing.T) {
	for suffix, want := range map[string]string{"base": "ISO9660", "j": "ISO9660 + Joliet", "r": "ISO9660 + Rock Ridge", "jr": ISORecordingFormat} {
		t.Run(suffix, func(t *testing.T) {
			f, e := os.Open("testdata/iso-" + suffix + ".iso.gz")
			interopOK(t, e)
			defer f.Close()
			z, e := gzip.NewReader(f)
			interopOK(t, e)
			defer z.Close()
			image, e := io.ReadAll(io.LimitReader(z, 1<<20))
			interopOK(t, e)
			for _, open := range []func(io.ReaderAt, int) (*Volume, error){OpenISO, OpenRockRidge} {
				v, e := open(bytes.NewReader(image), 0)
				interopOK(t, e)
				if got := v.FormatName(); got != want || v.Clone().FormatName() != want {
					t.Fatalf("got %q want %q", got, want)
				}
			}
		})
	}
}
func TestLongJolietLabel(t *testing.T) {
	v := New("ISO", "一二三四五六七八九十一二三四五六")
	var b bytes.Buffer
	interopOK(t, v.Build(&b, 0, 4096))
	q, e := OpenISO(bytes.NewReader(b.Bytes()), 0)
	interopOK(t, e)
	if q.Label != v.Label || q.FormatName() != ISORecordingFormat {
		t.Fatal(q.Label, q.FormatName())
	}
	v.Label += "字"
	if v.ValidateLabel() == nil {
		t.Fatal("oversized label")
	}
}
