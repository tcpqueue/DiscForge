package mmc

import (
	"bytes"
	"discforge/disc"
	"fmt"
	"os"
	"testing"
)

func TestProfiles(t *testing.T) {
	for _, profile := range []byte{9, 10, 0x11, 0x14, 0x15, 0x1b, 0x2b, 0x41} {
		for _, seal := range []bool{false, true} {
			for _, verify := range []bool{false, true} {
				for _, speed := range []int{0, -1, -2, 2, 4, 8, 16} {
					t.Run(fmt.Sprintf("p%02x-final%t-verify%t-speed%d", profile, seal, verify, speed), func(t *testing.T) {
						var store []byte
						var commands []byte
						var mode byte
						reads, rate := 0, 0
						d := Drive{write: true, mock: func(c, b []byte, out bool) error {
							switch c[0] {
							case 0x46:
								be.PutUint32(b, 4)
								b[7] = profile
							case 0x51:
								b[6] = 1
							case 0x52:
								b[2] = 1
								b[6] = 64
								b[7] = 1
								be.PutUint32(b[16:], 3200)
							case 0x5a:
								b[8] = 5
								b[9] = 50
								b[11] = mode
							case 0x55:
								if b[8] != 5 || b[12] != 8 || !out {
									t.Fatal("wrong mode")
								}
								mode = b[11]
							case 0xb6:
								rate = int(be.Uint32(b[20:]))
							case 0xbb:
								rate = int(be.Uint16(c[4:]))
							case 0x2a:
								if len(store) != int(be.Uint32(c[2:]))*B {
									t.Fatal("offset")
								}
								store = append(store, b...)
							case 0x35:
							case 0x5b:
								commands = append(commands, c[2])
							case 0x28:
								reads += len(b)
								copy(b, store[int(be.Uint32(c[2:]))*B:])
							default:
								t.Fatalf("unexpected %x", c)
							}
							return nil
						}}
						s, e := d.Probe()
						if e != nil {
							t.Fatal(e)
						}
						f, e := os.CreateTemp(t.TempDir(), "session")
						if e != nil {
							t.Fatal(e)
						}
						defer f.Close()
						if _, e = f.Write(bytes.Repeat([]byte("A"), 320*B)); e != nil {
							t.Fatal(e)
						}
						if e = d.BurnVerified(s, f, seal, speed, verify, func(string) {}); e != nil {
							t.Fatal(e)
						}
						if (s.minus() || s.CD()) && (mode == 0 || (mode&0xc0 == 0) != seal) {
							t.Fatal("multisession mode", mode)
						}
						unit := 1385
						if s.CD() {
							unit = 176
						} else if profile == 0x41 {
							unit = 4495
						}
						expected := speed * unit
						if speed == -1 {
							expected = unit
						}
						if speed == -2 {
							expected = 0x10000000
							if s.CD() {
								expected = 65535
							}
						}
						if rate != expected || verify && reads != 320*B || !verify && reads != 0 {
							t.Fatal("speed or read-back mismatch", rate, reads)
						}
						want := []byte{1, 2}
						if s.CD() {
							want = []byte{2}
						} else if seal && !s.minus() {
							want[1] = 6
						}
						if !bytes.Equal(commands, want) {
							t.Fatal("close sequence", commands, want)
						}
						if len(commands) == 0 || len(store) != 320*B {
							t.Fatal("no close")
						}
					})
				}
			}
		}
	}
}
func TestRewrite(t *testing.T) {
	for _, profile := range []byte{0x12, 0x13, 0x1a, 0x43} {
		t.Run(fmt.Sprintf("%x", profile), func(t *testing.T) {
			const capacity = 2048
			disk := make([]byte, B*capacity)
			s0 := true
			d := Drive{write: true, mock: func(c, b []byte, out bool) error {
				switch c[0] {
				case 0x46:
					b[7] = profile
				case 0x51:
					b[2] = 16
					if !s0 {
						b[2] |= 2
					}
				case 0x23:
					b[3] = 8
					be.PutUint32(b[4:], capacity)
					b[8] = 2
				case 0x25:
					be.PutUint32(b, capacity-1)
					be.PutUint32(b[4:], B)
				case 0x2a:
					copy(disk[int(be.Uint32(c[2:]))*B:], b)
					s0 = false
				case 0x35:
				case 0x28:
					copy(b, disk[int(be.Uint32(c[2:]))*B:])
				default:
					t.Fatalf("unexpected command %x", c)
				}
				return nil
			}}
			v := disc.New("ISO", "X")
			for _, a := range []string{"第一", "第二"} {
				s, e := d.Probe()
				if e != nil {
					t.Fatal(e)
				}
				if e = v.Root.Folder(a); e != nil {
					t.Fatal(e)
				}
				f, e := os.CreateTemp(t.TempDir(), "session")
				if e != nil {
					t.Fatal(e)
				}
				if e = v.Prepare(f, s.Next, capacity); e != nil {
					t.Fatal(e)
				}
				if e = d.Burn(s, f, false, 0, func(string) {}); e != nil {
					t.Fatal(e)
				}
				f.Close()
				v, e = disc.OpenISO(&d, 0)
				if e != nil || v.Root.Find(a) == nil || v.Root.Find("第一") == nil {
					t.Fatal("not visible", e)
				}
			}
			s, e := d.Probe()
			if e != nil {
				t.Fatal(e)
			}
			d.write = false
			if d.Initialize(s, func(string) {}) == nil {
				t.Fatal("no exclusive lock")
			}
			d.write = true
			if e = d.Initialize(s, func(string) {}); e != nil {
				t.Fatal(e)
			}
			if !bytes.Equal(disk[len(erased):], make([]byte, len(disk)-len(erased))) {
				t.Fatal("erase incomplete")
			}
		})
	}
}
func TestRecoverOpenTrack(t *testing.T) {
	var closed []byte
	damaged := false
	d := Drive{write: true, mock: func(c, b []byte, out bool) error {
		switch c[0] {
		case 0x46:
			b[7] = 27
		case 0x51:
			b[2] = 5
			b[6] = 1
		case 0x43:
			return fmt.Errorf("no TOC")
		case 0x52:
			b[2] = 1
			b[7] = 2
			be.PutUint32(b[28:], 1023)
			if damaged {
				b[5] = 0x20
			}
		case 0x5b:
			closed = append(closed, c[2])
		default:
			t.Fatalf("unexpected %x", c)
		}
		return nil
	}}
	s, e := d.Probe()
	if e != nil || s.Writable() == nil || !s.Open {
		t.Fatal(e, s)
	}
	damaged = true
	if d.Maintenance(s, false) == nil || len(closed) > 0 {
		t.Fatal("damaged track")
	}
	damaged = false
	if e = d.Maintenance(s, false); e != nil || !bytes.Equal(closed, []byte{1, 2}) {
		t.Fatal(e, closed)
	}
}
func TestInitializeBlank(t *testing.T) {
	for _, p := range []byte{0x12, 0x13, 0x1a, 0x43} {
		formatted := false
		d := Drive{write: true, mock: func(c, b []byte, out bool) error {
			switch c[0] {
			case 0x46:
				b[7] = p
			case 0x51:
				b[2] = 16
				if formatted && p == 0x1a {
					b[7] = 3
				}
			case 0:
			case 0x25:
				be.PutUint32(b, 4095)
				be.PutUint32(b[4:], B)
			case 0x28:
			case 0x23:
				if formatted {
					b[3] = 8
					b[8] = 2
					be.PutUint32(b[4:], 4096)
					return nil
				}
				b[3] = 16
				b[8] = 1
				be.PutUint32(b[12:], 4096)
				if p == 0x12 {
					b[16] = 0
				} else if p == 0x13 {
					b[16] = 0x10 << 2
				} else if p == 0x1a {
					b[16] = 0x26 << 2
				} else {
					b[16] = 0x30 << 2
				}
			case 4:
				if c[1] != 0x11 || !out || b[1]&2 == 0 || b[8]>>2 == 0x13 || be.Uint32(b[4:]) != 4096 {
					t.Fatal("format")
				}
				formatted = true
			default:
				t.Fatalf("unexpected %x", c)
			}
			return nil
		}}
		s, e := d.Probe()
		if e != nil || s.Writable() == nil {
			t.Fatal(e, s)
		}
		if e = d.Initialize(s, func(string) {}); e != nil || !formatted {
			t.Fatal(e)
		}
	}
}
