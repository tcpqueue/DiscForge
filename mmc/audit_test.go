package mmc

import (
	"fmt"
	"testing"
)

func TestAuditRepairMode(t *testing.T) {
	for _, profile := range []byte{9, 10, 0x11, 0x14, 0x15} {
		for _, ignored := range []bool{false, true} {
			var closes, selects int
			d := Drive{write: true, mock: func(c, b []byte, out bool) error {
				switch c[0] {
				case 0x46:
					b[7] = profile
				case 0x51:
					b[2], b[6] = 5, 1
				case 0x43:
					return fmt.Errorf("no TOC")
				case 0x52:
					b[2], b[7] = 1, 2
					be.PutUint32(b[28:], 1023)
				case 0x5a:
					b[8], b[9], b[10], b[11], b[16] = 0x85, 50, 0x41, 5, 77
					if selects > 0 && !ignored {
						b[11] |= 0xc0
					}
				case 0x55:
					selects++
					if b[8] != 5 || b[10] != 0x41 || b[11] != 0xc5 || b[16] != 77 {
						t.Fatal("mode clobbered")
					}
				case 0x5b:
					closes++
				default:
					t.Fatalf("unexpected %x", c)
				}
				return nil
			}}
			s, e := d.Probe()
			if e != nil {
				t.Fatal(e)
			}
			e = d.Maintenance(s, false)
			if selects != 1 || (e != nil) != ignored || (closes == 0) != ignored {
				t.Fatal(profile, e, selects, closes)
			}
		}
	}
}
func TestAuditDVDBackground(t *testing.T) {
	for _, bg := range []byte{1, 2} {
		d, m := makeTestMedium(0x1a)
		formats := 0
		d.mock = func(c, b []byte, out bool) error {
			switch c[0] {
			case 0x51:
				b[2], b[7] = 16, bg
			case 0x23:
				b[3], b[8], b[16] = 16, 2, 0x26<<2
				be.PutUint32(b[4:], 4096)
				be.PutUint32(b[12:], 4096)
			case 4:
				formats++
				if bg != 1 || b[11] != 1 {
					t.Fatal("unexpected format")
				}
				bg = 3
			case 0:
				bg = 3
			case 0x2a:
				t.Fatal("erased during background format")
			default:
				return m.command(c, b, out)
			}
			return nil
		}
		s, e := d.Probe()
		if e != nil || (s.Writable() == nil) != (bg == 2) || s.CanCompact() {
			t.Fatal(e, s)
		}
		want := 0
		if bg == 1 {
			want = 1
		}
		if e = d.Initialize(s, nil); e != nil || formats != want {
			t.Fatal(e, formats)
		}
	}
}
