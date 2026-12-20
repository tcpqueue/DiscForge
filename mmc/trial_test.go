package mmc

import (
	"discforge/disc"
	"strings"
	"testing"
)

func TestTrialNeverFallsBack(t *testing.T) {
	for _, profile := range []byte{9, 10, 0x11, 0x14, 0x1b, 0x41} {
		for _, mode := range []string{"supported", "no-capability", "ignored"} {
			var trial bool
			writes, selects := 0, 0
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
					b[8] = c[2]
					b[9] = 50
					if c[2] == 42 && mode != "no-capability" {
						b[11] = 4
					}
					if c[2] == 5 {
						b[10] = 0x40
						if trial {
							b[10] |= 16
						}
					}
				case 0x55:
					selects++
					if b[10]&64 == 0 {
						t.Fatal("BUFE changed")
					}
					trial = mode != "ignored" && b[10]&16 != 0
				case 0x35:
				case 0x2a:
					if !trial {
						t.Fatal("real write attempted")
					}
					writes++
				default:
					t.Fatalf("unexpected command %x", c)
				}
				return nil
			}}
			s, e := d.Probe()
			if e != nil {
				t.Fatal(e)
			}
			f := revFile(t, 0)
			v := disc.New("ISO", "TRIAL")
			v.Root.Kids = []*disc.Node{{Name: "test", Inline: make([]byte, 320*B), Size: 320 * B}}
			r, e := s.PrepareRecording(v, f, false)
			if e != nil {
				t.Fatal(e)
			}
			d.WriteProgress = func(string, int64, int64, int64) { t.Fatal("test write reported as recording") }
			e = d.TrialRecording(r, 0, nil)
			want := mode == "supported" && s.TrialProfile()
			if trial || (e == nil) != want || (writes > 0) != want || (selects > 0 && selects != 2) {
				t.Fatalf("%x %s writes=%d selects=%d trial=%v err %v", profile, mode, writes, selects, trial, e)
			}
		}
	}
}
func TestSanitizedReport(t *testing.T) {
	d := Drive{Path: "PrivatePath", mock: func(c, b []byte, out bool) error {
		if out {
			t.Fatal("not read-only")
		}
		switch c[0] {
		case 0x12:
			b[0] = 5
			copy(b[8:], "EXAMPLE MODEL")
			copy(b[32:], "HIDE")
		case 0x46:
			be.PutUint32(b, 16)
			b[7] = 0x1b
			if len(b) >= 20 {
				copy(b[8:], []byte{1, 8, 1, 8})
				copy(b[12:], "SERIALID")
			}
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
			b[10] = 64
		case 0xac:
			be.PutUint32(b, 20)
			be.PutUint32(b[20:], 4432)
		case 0xad:
			be.PutUint16(b, 258)
			if len(b) > 34 {
				copy(b[23:], "VENDOR  T01")
				copy(b[40:], "HIDE")
			}
		default:
			t.Fatalf("unexpected command %x", c)
		}
		return nil
	}}
	report := d.SanitizedReport()
	for _, want := range []string{"EXAMPLE MODEL", "0108*", "3200", "BUFE=true", "4432", "VENDOR/T01"} {
		if !strings.Contains(report, want) {
			t.Fatal(report)
		}
	}
	for _, secret := range []string{"SERIALID", "HIDE", "PrivatePath"} {
		if strings.Contains(report, secret) {
			t.Fatal(report)
		}
	}
}
