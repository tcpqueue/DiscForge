package mmc

import (
	"bytes"
	"discforge/disc"
	"testing"
)

func TestDistinctDriveCopy(t *testing.T) {
	for _, rev := range dataRevisions {
		src, a := makeTestMedium(0x1b)
		v := newTestVolume(t, rev)
		putTestFile(t, v, t.TempDir(), "copy.txt", "portable")
		s, e := src.Probe()
		mustRecord(t, e)
		r, e := s.PrepareRecording(v, revFile(t, 0), false)
		mustRecord(t, e)
		mustRecord(t, src.WriteRecording(r, 0, true, nil))
		s, e = src.Probe()
		mustRecord(t, e)
		src.write = false
		v, e = src.ReadProject(s)
		mustRecord(t, e)
		original := append([]byte(nil), a.disk...)
		for _, profile := range []byte{9, 0x1b, 0x12, 0x43} {
			dst, _ := makeTestMedium(profile)
			target, e := dst.Probe()
			mustRecord(t, e)
			clone, e := v.Standalone()
			mustRecord(t, e)
			r, e = target.PrepareRecording(clone, revFile(t, 0), false)
			mustRecord(t, e)
			mustRecord(t, src.Confirm(s))
			mustRecord(t, dst.WriteRecording(r, 0, true, nil))
			after, e := dst.Probe()
			mustRecord(t, e)
			var q *disc.Volume
			q, e = dst.ReadProject(after)
			mustRecord(t, e)
			var out bytes.Buffer
			mustRecord(t, q.Root.Find("copy.txt").Stream(dst, &out))
			if out.String() != "portable" || q.UDFRevision() != rev || !bytes.Equal(original, a.disk) {
				t.Fatal("source or destination changed", rev, profile)
			}
		}
	}
}
