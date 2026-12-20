package mmc

import (
	"bytes"
	"discforge/disc"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The matrix exercises the actual preparation, packet, close, read-back
// and reopen paths. No native device enumeration or handles are used.
type testMedium struct {
	rate                                        int
	selectedMode                                byte
	profile                                     byte
	disk                                        []byte
	starts, ends                                []int
	next, pos, writes, reads, failAt, corruptAt int
	closed, sealed, low                         bool
}

func makeTestMedium(profile byte) (*Drive, *testMedium) {
	m := &testMedium{profile: profile, disk: make([]byte, 4096*B), failAt: -1, corruptAt: -1}
	return &Drive{mock: m.command, write: true}, m
}

func (m *testMedium) command(c, b []byte, out bool) error {
	s := Status{Profile: int(m.profile)}
	size := len(m.disk) / B
	tracks := len(m.starts)
	track := tracks + 1
	switch c[0] {
	case 0x46:
		b[7] = m.profile
		be.PutUint32(b, 4)
		if c[1] == 2 {
			if be.Uint16(c[2:]) != 0x38 {
				return fmt.Errorf("wrong feature")
			}
			be.PutUint32(b, 8)
			b[9] = 0x38
			if m.low {
				b[10] = 1
			}
		}
	case 0x51:
		b[6] = byte(track)
		if s.Random() {
			b[2] = 16
			if m.writes > 0 {
				b[2] |= 2
			}
		} else if tracks > 0 {
			b[2] = 13
			if s.plus() || s.Profile == 0x41 {
				b[6]--
			}
			if m.sealed {
				b[2] = 14
				b[6] = byte(tracks)
			}
		}
	case 0x23:
		b[3] = 8
		b[8] = 2
		be.PutUint32(b[4:], uint32(size))
	case 0x25:
		be.PutUint32(b, uint32(size-1))
		be.PutUint32(b[4:], B)
	case 0x43:
		be.PutUint16(b, uint16(2+8*(tracks+1)))
		for i, x := range m.starts {
			b[6+8*i] = byte(i + 1)
			be.PutUint32(b[8+8*i:], uint32(x))
		}
		b[6+8*tracks] = 170
		be.PutUint32(b[8+8*tracks:], uint32(m.ends[tracks-1]))
	case 0x52:
		n := int(be.Uint32(c[2:]))
		if n >= 1 && n <= tracks {
			b[2] = byte(n)
			b[7] = 2
			be.PutUint32(b[8:], uint32(m.starts[n-1]))
			be.PutUint32(b[28:], uint32(m.ends[n-1]-1))
		} else if n == track || n == 255 {
			b[2] = byte(track)
			b[6] = 64
			b[7] = 1
			be.PutUint32(b[12:], uint32(m.next))
			be.PutUint32(b[16:], uint32(size-m.next))
		} else {
			return fmt.Errorf("invalid track %d", n)
		}
	case 0x5a:
		b[8] = 5
		b[9] = 50
		b[11] = m.selectedMode
	case 0x55:
		if !out || b[8] != 5 {
			return fmt.Errorf("incorrect mode")
		}
		m.selectedMode = b[11]
		m.closed = b[11]&0xc0 == 0
	case 0xb6:
		m.rate = int(be.Uint32(b[20:]))
	case 0xbb:
		m.rate = int(be.Uint16(c[4:]))
	case 0x35:
	case 0x5b:
		if s.Random() {
			return fmt.Errorf("no close on random media")
		}
		if c[2] == 1 {
			if int(c[5]) != track {
				return fmt.Errorf("track number")
			}
			return nil
		}
		if c[2] != 2 && c[2] != 6 {
			return fmt.Errorf("close command")
		}
		m.starts = append(m.starts, m.next)
		m.ends = append(m.ends, m.pos)
		m.sealed = m.closed || c[2] == 6
		m.next = m.pos + 64
		if s.CD() {
			m.next += 7
		} // CD link/run-in blocks need not be DVD aligned.
		m.pos = m.next
	case 0x28, 0x2a:
		at := int(be.Uint32(c[2:]))
		n := int(be.Uint16(c[7:]))
		if at+n > size || n*B != len(b) || out != (c[0] == 0x2a) {
			return fmt.Errorf("bad transfer %d+%d", at, n)
		}
		sector := m.disk[at*B : (at+n)*B]
		if out {
			if at == m.failAt {
				return fmt.Errorf("injected write failure")
			}
			if m.sealed || n != 16 && n != 32 || n%s.block() != 0 || at%s.block() != 0 || !s.Random() && at != m.pos {
				return fmt.Errorf("invalid write %d/%d", at, n)
			}
			m.pos = at + n
			m.writes++
			copy(sector, b)
		} else {
			m.reads++
			copy(b, sector)
			if at == m.corruptAt {
				b[0] ^= 1
			}
		}
	default:
		return fmt.Errorf("unexpected command %02x", c[0])
	}
	return nil
}

func mustRecord(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func putTestFile(t *testing.T, v *disc.Volume, dir, name, value string) {
	t.Helper()
	path := filepath.Join(dir, name)
	mustRecord(t, os.WriteFile(path, []byte(value), 0600))
	tm := time.Date(2024, 2, 29, 16, 5, 6, 0, time.UTC)
	mustRecord(t, os.Chtimes(path, tm, tm))
	mustRecord(t, v.Root.Stage([]string{path}))
}

var dataProfiles = []byte{9, 10, 0x11, 0x14, 0x15, 0x1b, 0x2b, 0x41, 0x12, 0x13, 0x1a, 0x2a, 0x43}
var dataRevisions = []int{0, 0x102, 0x150, 0x200, 0x201, 0x250, 0x260}

func newTestVolume(t *testing.T, rev int) *disc.Volume {
	if rev == 0 {
		return disc.New("ISO", "映刻")
	}
	v := disc.New("UDF", "映刻")
	mustRecord(t, v.SetUDFRevision(rev))
	return v
}
func TestUDFMediaMatrix(t *testing.T) {
	for _, profile := range dataProfiles {
		for _, rev := range dataRevisions {
			key := fmt.Sprintf("p%02x-r%03x", profile, rev)
			t.Run(key, func(t *testing.T) {
				dir := t.TempDir()
				d, m := makeTestMedium(profile)
				v := newTestVolume(t, rev)
				putTestFile(t, v, dir, "保留.txt", "keep")
				putTestFile(t, v, dir, "隐藏.txt", "hide")
				putTestFile(t, v, dir, "替换.txt", "old")
				mustRecord(t, v.Root.Folder("目录"))
				for i := 0; i < 47; i++ {
					mustRecord(t, v.Root.Find("目录").Folder(fmt.Sprintf("子目录-%02d", i)))
				}
				var original, session int
				for round := 0; round < 3; round++ {
					s, e := d.Probe()
					mustRecord(t, e)
					mustRecord(t, s.Writable())
					final := round == 2 && !s.Random()
					if round > 0 {
						mustRecord(t, v.CheckMedium(s.Starts, s.End, func(i, x int) (int, error) { return d.RecordedEnd(i+1, x) }))
					}
					if round == 1 {
						putTestFile(t, v, dir, "新增.txt", "added")
						if !v.Root.Remove("隐藏.txt") {
							t.Fatal("hide")
						}
					}
					if round == 2 {
						putTestFile(t, v, dir, "替换.txt", "replacement")
						v.Label = "NEW_DISC"
					}
					f, e := os.CreateTemp(dir, "session")
					mustRecord(t, e)
					r, e := s.PrepareRecording(v, f, final)
					if s.NonStandardBD(rev) != ((profile == 0x41 || profile == 0x43) && rev != 0 && rev != 0x250) {
						t.Fatal("BD compatibility warning")
					}
					if s.NonStandardBD(rev) && round == 0 {
						t.Log("BD compatibility warning")
					}
					mustRecord(t, e)
					if s.Random() && s.CheckUDF(rev, true) == nil {
						t.Fatal("random disc allowed sealing")
					}
					oldPrefix := append([]byte(nil), m.disk[:s.End*B]...)
					mustRecord(t, d.WriteRecording(r, []int{0, -1, -2}[round], round != 1, nil))
					mustRecord(t, f.Close())
					if len(oldPrefix) > 0 {
						if s.Random() {
							if rev == 0 {
								copy(oldPrefix[16*B:19*B], m.disk[16*B:19*B])
							} else {
								copy(oldPrefix[256*B:257*B], m.disk[256*B:257*B])
							}
						}
						if !bytes.Equal(m.disk[:len(oldPrefix)], oldPrefix) {
							t.Fatal("modified recorded region")
						}
					}
					after, e := d.Probe()
					mustRecord(t, e)
					if final && after.Writable() == nil {
						t.Fatal("final disc reported writable")
					}
					if !final {
						mustRecord(t, after.Writable())
					}
					v, e = d.ReadProject(after)
					mustRecord(t, e)
					if v.UDFRevision() != rev || v.Root.Find("目录").Find("子目录-46") == nil || (!final && !v.Writable()) || v.Partial || v.Mixed {
						t.Fatal("reopen", round, v.FormatName(), after)
					}
					list := map[string]string{"保留.txt": "keep", "替换.txt": "old"}
					if round == 0 {
						list["隐藏.txt"] = "hide"
						original = v.Root.Find("保留.txt").Ext[0].LBA
					} else {
						list["新增.txt"] = "added"
						if v.Root.Find("隐藏.txt") != nil || v.Root.Find("保留.txt").Ext[0].LBA != original {
							t.Fatal("incorrect delta")
						}
					}
					if round == 2 {
						list["替换.txt"] = "replacement"
						if v.Label != "NEW_DISC" {
							t.Fatal("label", v.Label)
						}
					}
					for name, want := range list {
						n := v.Root.Find(name)
						var got bytes.Buffer
						if n == nil || n.Time.Unix() != 1709222706 || n.Stream(v.R, &got) != nil || got.String() != want {
							t.Fatal("contents/time", round, name)
						}
					}
					if rev < 0x200 && !s.Random() {
						session = after.Start
					}
				}
				if (Status{Profile: int(profile)}).Random() && rev != 0 {
					mustRecord(t, v.MasterUDF(filepath.Join(dir, "repacked.iso")))
				}
				if dest := os.Getenv("DF_MEDIA_SAMPLES"); dest != "" {
					disk := m.disk
					if len(m.ends) > 0 {
						disk = disk[:m.ends[len(m.ends)-1]*B]
					}
					mustRecord(t, os.WriteFile(filepath.Join(dest, fmt.Sprintf("%s-s%d.iso", key, session)), disk, 0600))
				}
				t.Log("RECORDED initial + append + replace, old extents stable")
			})
		}
	}
}

// TestUDFExtended exercises every speed, read-back and close policy with
// the production recording entry point. The staged bytes are identical for
// every speed, so only prepare once per format and close policy.
func TestUDFExtended(t *testing.T) {
	dir := t.TempDir()

	for _, action := range []string{"new", "append"} {
		options := map[string]int{}
		for _, profile := range dataProfiles {
			for _, rev := range dataRevisions {
				d, m := makeTestMedium(profile)
				s, e := d.Probe()
				mustRecord(t, e)

				v := newTestVolume(t, rev)
				if action == "append" {
					putTestFile(t, v, dir, "原始.txt", "keep")
					f, e := os.CreateTemp(dir, "first")
					mustRecord(t, e)
					r, e := s.PrepareRecording(v, f, false)
					mustRecord(t, e)
					mustRecord(t, d.WriteRecording(r, 0, true, nil))
					mustRecord(t, f.Close())
					s, e = d.Probe()
					mustRecord(t, e)
					v, e = d.ReadProject(s)
					mustRecord(t, e)
				}
				putTestFile(t, v, dir, "读写.txt", "test")
				base := *m
				// Restore the mutable packets (head / anchors) between trials.
				// Earlier data extents must stay unchanged across all appends.
				head := append([]byte(nil), m.disk[:288*B]...)
				tail := append([]byte(nil), m.disk[(len(m.disk)/B-288)*B:]...)
				unit := 1385
				if s.CD() {
					unit = 176
				} else if profile >= 0x40 {
					unit = 4495
				}
				for _, final := range []bool{false, true} {
					if final && s.Random() {
						continue
					}
					f, e := os.CreateTemp(dir, "track")
					mustRecord(t, e)
					r, e := s.PrepareRecording(v, f, final)
					mustRecord(t, e)
					for _, speed := range []int{0, -1, -2, 2, 4, 8, 16} {
						for _, verify := range []bool{false, true} {
							*m = base
							m.rate = 0
							if s.Random() {
								copy(m.disk[:288*B], head)
								copy(m.disk[(s.Total-288)*B:], tail)
							}
							var written, checked bool
							d.Progress = func(label string, done, total int64) {
								if done < 0 || done > total || total <= 0 {
									t.Fatal("progress", done, total)
								}
								if done == total {
									switch label {
									case "正在写入光盘":
										written = true
									case "正在回读校验光盘":
										checked = true
									}
								}
							}
							err := d.WriteRecording(r, speed, verify, nil)
							rate := unit * speed
							if speed == -1 {
								rate = unit
							}
							if speed == -2 {
								rate = 0x10000000
								if s.CD() {
									rate = 65535
								}
							}
							if err != nil || !written || m.rate != rate || m.sealed != final || checked != (verify || s.Random()) {
								t.Fatalf("profile %02x format %03x seal %t verify %t speed %d: written %t checked %t rate %d sealed %t: %v", profile, rev, final, verify, speed, written, checked, m.rate, m.sealed, err)
							}
							after, e := d.Probe()
							mustRecord(t, e)
							check, e := d.ReadProject(after)
							mustRecord(t, e)
							if check.UDFRevision() != rev || check.Root.Find("读写.txt") == nil || (action == "append") != (check.Root.Find("原始.txt") != nil) || (after.Writable() == nil) == final {
								t.Fatal("wrong final directory or media state", action, profile, rev, final)
							}
							options[v.Format]++
						}
					}
					mustRecord(t, f.Close())
				}
			}
		}
		t.Logf("DF-OPTIONS %s UDF %d ISO %d", action, options["UDF"], options["ISO"])
		if options["UDF"] != 1764 || options["ISO"] != 294 {
			t.Fatal("incomplete matrix")
		}
	}
}
