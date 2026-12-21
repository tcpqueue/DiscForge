package mmc

import (
	"bytes"
	"discforge/disc"
	"discforge/internal/transfer"
	"fmt"
	"os"
	"strings"
	"testing"
)

func largeTrack(t *testing.T, s Status, v *disc.Volume) *Recording {
	t.Helper()
	dir := t.TempDir()
	// Unaligned file boundaries and a second, small file exercise mixed packets.
	putTestFile(t, v, dir, "large", strings.Repeat("x", 2<<20+77))
	putTestFile(t, v, dir, "small", strings.Repeat("y", 79*B))
	f, e := os.CreateTemp(dir, "stage")
	mustRecord(t, e)
	t.Cleanup(func() { f.Close() })
	r, e := s.PrepareRecording(v, f, false)
	mustRecord(t, e)
	return r
}

func TestQuickReadbackMatrix(t *testing.T) {
	for _, profile := range []byte{0x1a, 0x43} {
		for _, rev := range dataRevisions {
			t.Run(fmt.Sprintf("p%02x-r%03x", profile, rev), func(t *testing.T) {
				d, m := makeTestMedium(profile)
				d.QuickVerify = true
				s, e := d.Probe()
				mustRecord(t, e)
				r := largeTrack(t, s, newTestVolume(t, rev))
				if len(r.payload) != 1 || r.payload[0].end-r.payload[0].start != 1025 {
					t.Fatalf("staged file spans %v", r.payload)
				}
				// Inspect actual READ commands, including split 32-sector BD packets.
				verifying := false
				d.OnPhase = func(p transfer.Phase) error { verifying = p == transfer.Verifying; return nil }
				read := make([]bool, s.Total)
				d.mock = func(c, b []byte, out bool) error {
					if verifying && c[0] == 0x28 {
						start := int(be.Uint32(c[2:]))
						for j := 0; j < int(be.Uint16(c[7:])); j++ {
							read[start+j] = true
						}
					}
					return m.command(c, b, out)
				}
				mustRecord(t, d.WriteRecording(r, 0, false, nil))
				extent := r.payload[0]
				skipped := 0
				for i := 0; i < int(r.staged.Size()/B); i++ {
					if read[i] {
						continue
					}
					if i < extent.start || i >= extent.end || (i-extent.start)%512 == 0 || i == extent.end-1 {
						t.Fatalf("required sector %d skipped (%v)", i, extent)
					}
					skipped++
				}
				if skipped < 800 {
					t.Fatalf("only skipped %d sectors", skipped)
				}
				after, e := d.Probe()
				mustRecord(t, e)
				opened, e := d.ReadProject(after)
				mustRecord(t, e)
				file := opened.Root.Find("large")
				if file == nil || len(file.Ext) != 1 || file.Ext[0].LBA != extent.start || opened.Root.Find("small") == nil {
					t.Fatal("reopened layout differs")
				}
			})
		}
	}
}

func TestQuickReadbackProtection(t *testing.T) {
	for _, rev := range []int{0, 0x250} {
		for _, fault := range []string{"directory", "middle-sample", "last", "full-default", "stage-in-flight", "stage-on-verify"} {
			t.Run(fmt.Sprintf("%03x-%s", rev, fault), func(t *testing.T) {
				d, m := makeTestMedium(0x1a)
				s, e := d.Probe()
				mustRecord(t, e)
				initial := newTestVolume(t, rev)
				mustRecord(t, d.WriteRecording(stageCompat(t, d, s, initial, "old"), 0, true, nil))
				s, e = d.Probe()
				mustRecord(t, e)
				v, e := d.ReadProject(s)
				mustRecord(t, e)
				r := largeTrack(t, s, v)
				if len(r.payload) != 1 {
					t.Fatal("missing span")
				}
				extent := r.payload[0]
				head := append([]byte{}, m.disk[:s.End*B]...)
				d.QuickVerify = fault != "full-default"
				interior := (extent.start + 128) &^ 15
				corrupt := -1
				switch fault {
				case "directory":
					corrupt = s.Next + 16
					if rev != 0 {
						corrupt = (extent.end + 95) &^ 31
					}
				case "middle-sample":
					corrupt = (extent.start + 512) &^ 15
				case "last":
					corrupt = (extent.end - 1) &^ 15
				case "full-default":
					corrupt = interior
				}
				written := false
				verifying := false
				d.OnPhase = func(p transfer.Phase) error {
					verifying = p == transfer.Verifying
					if verifying && fault == "stage-on-verify" {
						_, e := r.stage.WriteAt([]byte("z"), int64(interior-s.Next)*B)
						return e
					}
					return nil
				}
				d.mock = func(c, b []byte, out bool) error {
					if c[0] == 0x2a && fault == "stage-in-flight" {
						pos := int(be.Uint32(c[2:]))
						if pos == s.Next {
							_, e := r.stage.WriteAt([]byte("z"), int64(interior-s.Next)*B)
							mustRecord(t, e)
						}
						if pos == interior {
							written = b[0] == 'z'
							// Restore the original byte before verification. Only hashing the
							// actual write pass can catch this transient change in a skipped packet.
							_, e := r.stage.WriteAt([]byte("x"), int64(interior-s.Next)*B)
							mustRecord(t, e)
						}
					}
					if e := m.command(c, b, out); e != nil {
						return e
					}
					if verifying && c[0] == 0x28 && int(be.Uint32(c[2:])) == corrupt {
						b[0] ^= 1
					}
					return nil
				}
				e = d.WriteRecording(r, 0, true, nil)
				if e == nil || !bytes.Equal(head, m.disk[:len(head)]) {
					t.Fatal("unsafe commit", e)
				}
				if fault == "stage-in-flight" && (!written || !strings.Contains(e.Error(), "写入数据与原始计划不同")) {
					t.Fatal("write digest not checked", e)
				}
			})
		}
	}
}

func TestQuickReadbackExclusions(t *testing.T) {
	for _, kind := range []string{"sequential", "foreign", "raw"} {
		t.Run(kind, func(t *testing.T) {
			d, m := makeTestMedium(0x1a)
			if kind == "sequential" {
				d, m = makeTestMedium(0x1b)
			}
			if kind == "foreign" {
				d, m = thirdParty(t, "2.01", 0x1a)
			}
			d.QuickVerify = true
			s, e := d.Probe()
			mustRecord(t, e)
			v := newTestVolume(t, 0)
			if s.State != 0 {
				v, e = d.ReadProject(s)
				mustRecord(t, e)
			}
			r := largeTrack(t, s, v)
			if kind != "raw" && len(r.payload) != 0 {
				t.Fatal("unexpected sampling plan")
			}
			// Fault inside unsampled data. All three paths must detect it.
			d.OnPhase = func(p transfer.Phase) error {
				if p == transfer.Verifying {
					m.corruptAt = s.Next + 512
				}
				return nil
			}
			if kind == "raw" {
				e = d.BurnVerified(s, r.stage, false, 0, true, nil)
			} else {
				e = d.WriteRecording(r, 0, true, nil)
			}
			if e == nil || !strings.Contains(e.Error(), "回读不匹配") {
				t.Fatal(e)
			}
		})
	}
}
