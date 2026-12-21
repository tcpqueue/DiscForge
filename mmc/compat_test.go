package mmc

import (
	"bytes"
	"compress/gzip"
	"discforge/disc"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func thirdParty(t *testing.T, rev string, profile byte) (*Drive, *testMedium) {
	t.Helper()
	d, m := makeTestMedium(profile)
	f, e := os.Open(filepath.Join("testdata", "third-"+rev+".img.gz"))
	mustRecord(t, e)
	defer f.Close()
	z, e := gzip.NewReader(f)
	mustRecord(t, e)
	defer z.Close()
	m.disk, e = io.ReadAll(io.LimitReader(z, 8192*B+1))
	mustRecord(t, e)
	if len(m.disk) != 8192*B {
		t.Fatal("bad fixture")
	}
	m.writes = 1
	return d, m
}
func stageCompat(t *testing.T, d *Drive, s Status, v *disc.Volume, name string) *Recording {
	t.Helper()
	dir := t.TempDir()
	putTestFile(t, v, dir, name, name)
	f, e := os.CreateTemp(dir, "track")
	mustRecord(t, e)
	t.Cleanup(func() { f.Close() })
	r, e := s.PrepareRecording(v, f, false)
	mustRecord(t, e)
	return r
}
func checkOldData(t *testing.T, v *disc.Volume) {
	t.Helper()
	if v.Root.Find("数据") == nil {
		t.Fatal("old directory missing")
	}
	for _, n := range []*disc.Node{v.Root.Find("old.txt"), v.Root.Find("数据").Find("payload")} {
		if n == nil {
			t.Fatal("old file missing")
		}
		var buf bytes.Buffer
		mustRecord(t, n.Stream(v.R, &buf))
		if n.Name == "payload" {
			if !bytes.Equal(buf.Bytes(), append(make([]byte, 43*B), "KEEP"...)) {
				t.Fatal("extent damaged")
			}
		} else if buf.String() != "before" {
			t.Fatal("inline data lost")
		}
	}
}
func TestThirdPartyMatrix(t *testing.T) {
	for _, profile := range []byte{0x12, 0x13, 0x1a, 0x2a, 0x43} {
		for _, rev := range []string{"1.02", "1.50", "2.00", "2.01"} {
			t.Run(fmt.Sprintf("p%02x-%s", profile, rev), func(t *testing.T) {
				d, m := thirdParty(t, rev, profile)
				for i := 0; i < 3; i++ {
					s, e := d.Probe()
					mustRecord(t, e)
					mustRecord(t, s.Writable())
					if s.ForeignUDF() != (i == 0) || s.CanCompact() == (i == 0) {
						t.Fatalf("state %d %+v", i, s)
					}
					v, e := d.ReadProject(s)
					mustRecord(t, e)
					mustRecord(t, v.CheckMedium(s.Starts, s.End, nil))
					checkOldData(t, v)
					for j := 0; j < i; j++ {
						n := v.Root.Find(fmt.Sprintf("新增%d", j))
						if n == nil {
							t.Fatal("lost new file")
						}
						var b bytes.Buffer
						mustRecord(t, n.Stream(v.R, &b))
						if b.String() != n.Name {
							t.Fatal("new data")
						}
					}
					if i == 2 {
						break
					}
					r := stageCompat(t, d, s, v, fmt.Sprintf("新增%d", i))
					original := append([]byte{}, m.disk[:s.End*B]...)
					mustRecord(t, d.WriteRecording(r, 0, true, nil))
					copy(original[256*B:257*B], m.disk[256*B:257*B])
					if !bytes.Equal(original, m.disk[:s.End*B]) {
						t.Fatal("overwrote previous data")
					}
					if out := os.Getenv("DF_COMPAT_SAMPLES"); out != "" && profile == 0x1a {
						mustRecord(t, os.WriteFile(filepath.Join(out, fmt.Sprintf("result-%s-%d.img", rev, i+1)), m.disk, 0600))
					}
				}
			})
		}
	}
}
func TestThirdPartyGuards(t *testing.T) {
	for _, fault := range []string{"anchor", "reserve", "open", "bitmap", "file-entry", "late-swap", "late-metadata", "dirty-tail", "io-error", "not-ready", "read-only"} {
		t.Run(fault, func(t *testing.T) {
			d, m := thirdParty(t, "2.01", 0x1a)
			s, e := d.Probe()
			mustRecord(t, e)
			v, e := d.ReadProject(s)
			mustRecord(t, e)
			r := stageCompat(t, d, s, v, "new")
			switch fault {
			case "anchor":
				m.disk[7935*B+17] ^= 1
			case "reserve":
				m.disk[8032*B+24] ^= 1
			case "open":
				m.disk[128*B+28] = 0
			case "bitmap":
				m.disk[257*B+24] ^= 1
			case "file-entry":
				m.disk[259*B+32] ^= 1
			case "late-swap", "late-metadata":
				d.mock = func(c, b []byte, out bool) error {
					e := m.command(c, b, out)
					if c[0] == 0x28 && int(be.Uint32(c[2:])) == s.Next {
						if fault == "late-swap" {
							m.disk[64] ^= 1
						} else {
							m.disk[260*B+32] ^= 1
						}
					}
					return e
				}
			case "dirty-tail":
				m.disk[s.Next*B] = 1
			case "io-error":
				m.failAt = s.Next + 32
			case "not-ready":
				d.mock = func(c, b []byte, out bool) error {
					if c[0] == 0x51 {
						b[2], b[7] = 18, 1
						return nil
					}
					return m.command(c, b, out)
				}
			case "read-only":
				d.write = false
			}
			before := m.writes
			if e = d.WriteRecording(r, 0, true, nil); e == nil {
				t.Fatal("allowed unsafe import")
			}
			if fault == "io-error" {
				q, e := disc.OpenUDF(bytes.NewReader(m.disk), 8192)
				mustRecord(t, e)
				checkOldData(t, q)
			} else if m.writes != before {
				t.Fatal("wrote before validating")
			}
		})
	}
}
func TestRunningDVDMatrix(t *testing.T) {
	for _, rev := range dataRevisions {
		for _, event := range []string{"running", "completed", "paused", "not-ready", "swapped"} {
			t.Run(fmt.Sprintf("%03x-%s", rev, event), func(t *testing.T) {
				d, m := makeTestMedium(0x1a)
				bg := byte(2)
				d.mock = func(c, b []byte, out bool) error {
					if c[0] == 4 {
						t.Fatal("unexpected format")
					}
					if c[0] == 0 && event == "not-ready" {
						return fmt.Errorf("not ready")
					}
					if c[0] == 0 {
						return nil
					}
					if e := m.command(c, b, out); e != nil {
						return e
					}
					if c[0] == 0x51 {
						b[7] = bg
					}
					if c[0] == 0x2a && event == "completed" {
						bg = 3
					}
					return nil
				}
				s, e := d.Probe()
				mustRecord(t, e)
				v := newTestVolume(t, rev)
				if rev == 0 {
					v.Label = "一二三四五六七八九十一二三四五六"
				}
				r := stageCompat(t, d, s, v, "first")
				if event == "paused" {
					bg = 1
				}
				if event == "swapped" {
					m.disk[56] = 1
				}
				e = d.WriteRecording(r, 0, true, nil)
				if event != "running" && event != "completed" {
					if e == nil || m.writes != 0 {
						t.Fatal("unsafe write", e)
					}
					return
				}
				mustRecord(t, e)
				s, e = d.Probe()
				mustRecord(t, e)
				mustRecord(t, s.Writable())
				q, e := d.ReadProject(s)
				mustRecord(t, e)
				if q.Label != v.Label || q.Root.Find("first") == nil {
					t.Fatal("reopen", q.Label)
				}
				bg = 2
				s, e = d.Probe()
				mustRecord(t, e)
				r = stageCompat(t, d, s, q, "second")
				mustRecord(t, d.WriteRecording(r, 0, true, nil))
				s, e = d.Probe()
				mustRecord(t, e)
				q, e = d.ReadProject(s)
				mustRecord(t, e)
				if q.Root.Find("first") == nil || q.Root.Find("second") == nil {
					t.Fatal("append")
				}
			})
		}
	}
}
