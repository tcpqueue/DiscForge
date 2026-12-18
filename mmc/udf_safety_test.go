package mmc

import (
	"bytes"
	"discforge/disc"
	"encoding/binary"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestUDFRecordingGuards(t *testing.T) {
	for _, fault := range []string{"capacity", "changed-disc", "failed-packet", "bad-read", "stage-changed", "first-anchor", "second-anchor", "primary-anchor", "corrupt-vds", "bitmap", "mirror", "wrong-fs", "readonly-handle", "bd-low"} {
		t.Run(fault, func(t *testing.T) {
			profile := byte(0x1a)
			if fault == "bd-low" {
				profile = 0x41
			}
			d, m := makeTestMedium(profile)
			v := disc.New("UDF", "Guard")
			mustRecord(t, v.SetUDFRevision(0x250))
			dir := t.TempDir()
			putTestFile(t, v, dir, "old", "first")
			stage := func(s Status) *Recording {
				f, e := os.CreateTemp(dir, "track")
				mustRecord(t, e)
				t.Cleanup(func() { f.Close() })
				r, e := s.PrepareRecording(v, f, false)
				mustRecord(t, e)
				return r
			}
			s, e := d.Probe()
			mustRecord(t, e)
			r := stage(s)
			if fault == "bd-low" {
				m.low = true
				if d.WriteRecording(r, 0, true, nil) == nil || m.writes != 0 {
					t.Fatal("BD-R LOW allowed")
				}
				return
			}
			mustRecord(t, d.WriteRecording(r, 0, false, nil))
			s, e = d.Probe()
			mustRecord(t, e)
			v, e = d.ReadProject(s)
			mustRecord(t, e)
			putTestFile(t, v, dir, "new", "second")
			r = stage(s)
			before := m.writes
			head := append([]byte(nil), m.disk[:s.End*B]...)
			switch fault {
			case "capacity":
				small := s
				small.Total = s.End + 288
				if small.CheckUDF(0x250, false) == nil {
					t.Fatal("insufficient space accepted")
				}
				return
			case "changed-disc":
				m.disk[0] ^= 1
			case "failed-packet":
				m.failAt = s.Next + 16
			case "bad-read":
				m.corruptAt = s.Next
			case "stage-changed":
				_, e = r.stage.WriteAt([]byte("bad!"), 0)
				mustRecord(t, e)
			case "first-anchor":
				m.failAt = (s.Total - 257) &^ 15
			case "second-anchor":
				m.failAt = (s.Total - 1) &^ 15
			case "primary-anchor":
				m.failAt = 256
			case "corrupt-vds":
				m.disk[(s.End-32)*B+40] ^= 1
				q, e := d.Probe()
				mustRecord(t, e)
				if q.Writable() == nil {
					t.Fatal("accepted corrupt reserve VDS")
				}
			case "bitmap", "mirror":
				at := func(pos, off int) int { return int(binary.LittleEndian.Uint32(m.disk[pos*B+off:])) }
				addr := 288 + at(s.End-64+3, 64)
				if fault == "mirror" {
					mf := at(s.End-64+2, 486)
					addr = 288 + at(288+mf+1, 220)
				}
				m.disk[addr*B+24] ^= 1
				q, e := d.ReadProject(s)
				mustRecord(t, e)
				if !q.Partial || q.Writable() || q.Root.Find("old") == nil {
					t.Fatal("corrupt allocation allowed editing or prevented recovery")
				}
			case "wrong-fs":
				if d.Burn(s, r.stage, false, 0, func(string) {}) == nil || m.writes != before {
					t.Fatal("ISO path accepted UDF")
				}
				return
			case "readonly-handle":
				d.write = false
			}
			if d.WriteRecording(r, 0, false, nil) == nil {
				t.Fatal("recording should have failed")
			}
			m.corruptAt = -1
			switch fault {
			case "bitmap", "mirror", "changed-disc", "corrupt-vds", "readonly-handle":
				if m.writes != before {
					t.Fatal("wrote to changed or non-exclusive drive")
				}
				return
			}
			if !bytes.Equal(head, m.disk[:s.End*B]) {
				t.Fatal("old generation modified after failure")
			}
			q, e := d.Probe()
			mustRecord(t, e)
			if (fault == "second-anchor" || fault == "primary-anchor") && q.Writable() == nil {
				t.Fatal("divergent anchors accepted")
			}
			old, e := d.ReadProject(q)
			mustRecord(t, e)
			if old.Root.Find("old") == nil || old.Root.Find("new") != nil {
				t.Fatal("old root not readable after abort")
			}
		})
	}
}

func TestUDFForeign(t *testing.T) {
	d, m := makeTestMedium(0x13)
	v := disc.New("UDF", "Foreign")
	mustRecord(t, v.SetUDFRevision(0x102))
	mustRecord(t, v.Root.Folder("original"))
	var b bytes.Buffer
	mustRecord(t, v.Build(&b, 0, len(m.disk)/B))
	copy(m.disk, b.Bytes())
	m.writes++
	s, e := d.Probe()
	mustRecord(t, e)
	q, e := d.ReadProject(s)
	mustRecord(t, e)
	if s.Writable() == nil || q.Root.Find("original") == nil || q.RandomWritable() {
		t.Fatal("foreign layout must remain read-only")
	}
}

func TestUDFLargeGeometry(t *testing.T) {
	// Model the address space without allocating an entire 50 GB medium.
	// Deliberately straddle the 32-bit byte offset and DVD layer boundary.
	for _, profile := range []byte{0x15, 0x2b, 0x41} {
		t.Run(fmt.Sprintf("p%02x", profile), func(t *testing.T) {
			dir := t.TempDir()
			d, m := makeTestMedium(profile)
			capacity := 4173824
			next := 2086880
			if profile == 0x41 {
				capacity = 24438784
				next = 12219360
			}
			start := next
			var tail []byte
			d.mock = func(c, b []byte, out bool) error {
				if c[0] == 0x52 && (int(be.Uint32(c[2:])) > len(m.starts)) {
					if e := m.command(c, b, out); e != nil {
						return e
					}
					n := 0
					if len(m.starts) > 0 {
						n = next
					}
					be.PutUint32(b[12:], uint32(n))
					be.PutUint32(b[16:], uint32(capacity-n))
					return nil
				}
				if c[0] == 0x2a || c[0] == 0x28 {
					at := int(be.Uint32(c[2:]))
					if at >= start {
						off := (at - start) * B
						if out {
							if len(tail) != off || at+len(b)/B > capacity {
								return fmt.Errorf("out-of-order high LBA")
							}
							tail = append(tail, b...)
							m.pos = start + len(tail)/B
						} else {
							if off+len(b) > len(tail) {
								return fmt.Errorf("short high-LBA read")
							}
							copy(b, tail[off:])
						}
						return nil
					}
				}
				return m.command(c, b, out)
			}
			v := disc.New("UDF", "DL")
			mustRecord(t, v.SetUDFRevision(0x250))
			for i := 0; i < 2; i++ {
				s, e := d.Probe()
				mustRecord(t, e)
				if i > 0 && s.Next != start {
					t.Fatal("bad NWA", s)
				}
				putTestFile(t, v, dir, fmt.Sprintf("test%d", i), "data")
				f, e := os.CreateTemp(dir, "stage")
				mustRecord(t, e)
				r, e := s.PrepareRecording(v, f, false)
				mustRecord(t, e)
				mustRecord(t, d.WriteRecording(r, 0, true, nil))
				f.Close()
				if i == 0 {
					m.next = start
					m.pos = start
				} else {
					next = m.next
				}
				s, e = d.Probe()
				mustRecord(t, e)
				v, e = d.ReadProject(s)
				mustRecord(t, e)
			}
			if len(v.Root.Kids) != 2 || v.Root.Find("test1").Ext[0].LBA < start {
				t.Fatal("wrapped high-LBA extent")
			}
		})
	}
}

func TestUDFPreflight(t *testing.T) {
	dir := t.TempDir()
	for _, profile := range []byte{9, 0x1b, 0x1a, 0x41, 0x43} {
		for _, rev := range []int{0, 0x250} {
			d, m := makeTestMedium(profile)
			s, e := d.Probe()
			mustRecord(t, e)
			v := newTestVolume(t, rev)
			putTestFile(t, v, dir, "file", "before")
			f, e := os.CreateTemp(dir, "track")
			mustRecord(t, e)
			if s.Random() {
				if _, e := s.PrepareRecording(v, f, true); e == nil {
					t.Fatal("random sealing allowed")
				}
			}
			r, e := s.PrepareRecording(v, f, false)
			mustRecord(t, e)
			if profile == 0x41 {
				m.low = true
				if d.WriteRecording(r, 0, false, nil) == nil || m.writes != 0 {
					t.Fatal("BD-R LOW accepted")
				}
				m.low = false
			}
			then := time.Unix(1234567800, 0)
			mustRecord(t, os.Chtimes(f.Name(), then, then))
			if d.WriteRecording(r, 0, false, nil) == nil || m.writes != 0 {
				t.Fatal("changed temporary file allowed")
			}
			mustRecord(t, f.Truncate(r.staged.Size()-32*B))
			if d.WriteRecording(r, 0, true, nil) == nil || m.writes != 0 {
				t.Fatal("truncated track allowed")
			}
			mustRecord(t, f.Close())
		}
	}
}

func TestUDFReadonlyProfiles(t *testing.T) {
	for _, profile := range []byte{0x08, 0x10, 0x16, 0x40, 0x42, 0xff} {
		d, m := makeTestMedium(profile)
		s, e := d.Probe()
		mustRecord(t, e)
		for _, rev := range dataRevisions[1:] {
			if s.CheckUDF(rev, false) == nil || m.writes != 0 {
				t.Fatalf("accepted unsupported profile %02x", profile)
			}
		}
	}
	for _, profile := range dataProfiles {
		d, _ := makeTestMedium(profile)
		s, e := d.Probe()
		mustRecord(t, e)
		for _, fault := range []string{"readonly", "unformatted", "open", "no-space", "bad-alignment"} {
			q := s
			switch fault {
			case "readonly":
				q.ReadOnly = true
			case "unformatted":
				q.Unformatted = true
			case "open":
				q.Open = true
			case "no-space":
				q.Free = 0
			case "bad-alignment":
				if s.CD() {
					continue
				}
				if s.Random() {
					q.Total--
				} else {
					q.State = 1
					q.Next++
				}
			}
			if q.CheckUDF(0x250, false) == nil {
				t.Fatalf("accepted %s for %02x", fault, profile)
			}
		}
	}
	b := make([]byte, 12)
	be.PutUint32(b, 8)
	if checkTransfer(0x46, b, 8, false) == nil {
		t.Fatal("truncated Blu-ray feature")
	}
}
