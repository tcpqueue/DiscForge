package mmc

import "testing"

// A successful MODE SELECT is not evidence that the device retained every bit.
func TestAuditModeBeforeWrite(t *testing.T) {
	for _, profile := range []byte{9, 10, 0x11, 0x14, 0x15} {
		for _, problem := range []string{"would finalize", "would leave open", "test bit stuck", "changed after data"} {
			d, m := makeTestMedium(profile)
			seal := problem == "would leave open"
			selected, closes := false, 0
			d.mock = func(c, b []byte, out bool) error {
				if c[0] == 0x55 {
					selected = true
				}
				if c[0] == 0x5b {
					closes++
				}
				if e := m.command(c, b, out); e != nil {
					return e
				}
				if c[0] == 0x5a && selected {
					b[11] |= 0xc0
					switch problem {
					case "would finalize":
						b[11] &^= 0xc0
					case "test bit stuck":
						b[10] |= 0x10
					case "changed after data":
						if m.writes > 0 {
							b[11] &^= 0xc0
						}
					}
				}
				return nil
			}
			s, e := d.Probe()
			mustRecord(t, e)
			e = d.BurnVerified(s, revFile(t, 320), seal, 0, false, nil)
			if !selected || e == nil || closes != 0 || (m.writes > 0) != (problem == "changed after data") {
				t.Errorf("profile %x %s: %v, writes %d closes %d", profile, problem, e, m.writes, closes)
			}
		}
	}
}
