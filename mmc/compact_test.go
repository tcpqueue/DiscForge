package mmc

import (
	"bytes"
	"discforge/disc"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestCompactPreservesRecoveryAndVisibleData(t *testing.T) {
	for _, profile := range []byte{0x12, 0x13, 0x1a, 0x2a, 0x43} {
		for _, rev := range dataRevisions {
			if rev == 0 {
				continue
			}
			t.Run(fmt.Sprintf("p%x-r%x", profile, rev), func(t *testing.T) {
				dir := t.TempDir()
				d, m := makeTestMedium(profile)
				stage := func() *os.File { return revFile(t, 0) }
				v := newTestVolume(t, rev)
				putTestFile(t, v, dir, "keep", "kept")
				putTestFile(t, v, dir, "old", "old")
				write := func() {
					s, e := d.Probe()
					mustRecord(t, e)
					r, e := s.PrepareRecording(v, stage(), false)
					mustRecord(t, e)
					mustRecord(t, d.WriteRecording(r, 0, true, nil))
					s, e = d.Probe()
					mustRecord(t, e)
					v, e = d.ReadProject(s)
					mustRecord(t, e)
				}
				write()
				if !v.Root.Remove("old") {
					t.Fatal("remove")
				}
				write()
				before := append([]byte(nil), m.disk...)
				s, e := d.Probe()
				mustRecord(t, e)
				if _, e = d.Compact(s, filepath.Join(dir, "keep"), stage(), nil); e == nil || !bytes.Equal(before, m.disk) {
					t.Fatal("existing backup")
				}
				dest := filepath.Join(dir, "recovery.iso")
				gain, e := d.Compact(s, dest, stage(), nil)
				mustRecord(t, e)
				raw, e := os.ReadFile(dest)
				mustRecord(t, e)
				if gain <= 0 || !bytes.Equal(before, raw) {
					t.Fatal("backup or gain")
				}
				s, e = d.Probe()
				mustRecord(t, e)
				v, e = d.ReadProject(s)
				mustRecord(t, e)
				if v.Root.Find("old") != nil || v.Root.Find("keep") == nil {
					t.Fatal("directory")
				}
				var b bytes.Buffer
				mustRecord(t, v.Root.Find("keep").Stream(d, &b))
				if b.String() != "kept" {
					t.Fatal("payload")
				}
				backup, e := disc.OpenUDF(bytes.NewReader(raw), len(raw)/B)
				mustRecord(t, e)
				if backup.Root.Find("keep") == nil {
					t.Fatal("recovery")
				}
			})
		}
	}
}
