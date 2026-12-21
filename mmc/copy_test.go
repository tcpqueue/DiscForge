package mmc

import (
	"bytes"
	"discforge/disc"
	"fmt"
	"os"
	"testing"
)

// Burn into two independent mock devices. The source and target can have
// identical LBAs, but resolving an imported file through the target is wrong.
func copySession(t *testing.T, d *Drive, v *disc.Volume) (*disc.Volume, Status) {
	t.Helper()
	s, e := d.Probe()
	mustRecord(t, e)
	if s.State != 0 {
		mustRecord(t, v.CheckMedium(s.Starts, s.End, func(i, x int) (int, error) { return d.RecordedEnd(i+1, x) }))
	}
	f, e := os.CreateTemp(t.TempDir(), "stage")
	mustRecord(t, e)
	defer f.Close()
	plan, e := s.PrepareRecording(v, f, false)
	mustRecord(t, e)
	mustRecord(t, d.WriteRecording(plan, 0, true, nil))
	after, e := d.Probe()
	mustRecord(t, e)
	q, e := d.ReadProject(after)
	mustRecord(t, e)
	return q, after
}

func copyProject(t *testing.T, rev int, name string) *disc.Volume {
	t.Helper()
	v := newTestVolume(t, rev)
	v.Label = name
	putTestFile(t, v, t.TempDir(), name, name)
	mustRecord(t, v.Root.Folder("资料"))
	v.Root.Find("资料").Kids = []*disc.Node{v.Root.Kids[0]}
	v.Root.Kids = v.Root.Kids[1:]
	return v
}

func TestDiscCopyMatrix(t *testing.T) {
	for _, from := range dataRevisions {
		source, sm := makeTestMedium(0x1b)
		src, _ := copySession(t, source, copyProject(t, from, "来自源盘"))
		sourceWrites := sm.writes
		for _, profile := range []byte{0x1b, 0x1a} {
			for _, to := range dataRevisions {
				t.Run(fmt.Sprintf("r%03x-p%02x-r%03x", from, profile, to), func(t *testing.T) {
					d, _ := makeTestMedium(profile)
					dst, _ := copySession(t, d, copyProject(t, to, "目标原件"))
					original := dst.Root.Find("资料").Find("目标原件").Ext[0]
					merged, e := dst.WithDiscCopy(src)
					mustRecord(t, e)
					if len(src.Root.Find("资料").Kids) != 1 || len(dst.Root.Find("资料").Kids) != 1 {
						t.Fatal("mutated input")
					}
					q, _ := copySession(t, d, merged)
					if sm.writes != sourceWrites || q.Label != dst.Label || q.UDFRevision() != to || q.Root.Find("资料").Find("目标原件").Ext[0] != original {
						t.Fatal("changed source or target identity")
					}
					for _, name := range []string{"来自源盘", "目标原件"} {
						n := q.Root.Find("资料").Find(name)
						if n == nil {
							t.Fatal(name)
						}
						var out bytes.Buffer
						mustRecord(t, n.Stream(q.R, &out))
						if out.String() != name {
							t.Fatal("incorrect drive", name, out.String())
						}
					}
					if _, e = q.WithDiscCopy(src); e == nil {
						t.Fatal("accepted existing file")
					}
				})
			}
		}
	}
}
