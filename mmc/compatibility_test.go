package mmc

import (
	"errors"
	"fmt"
	"testing"
)

func TestBlankRecheckMatrix(t *testing.T) {
	for _, profile := range []byte{0x12, 0x13, 0x1a, 0x2a, 0x43} {
		for _, state := range []byte{2, 3} {
			for _, rev := range []int{0, 0x201} {
				for _, fault := range []string{"clean", "protected", "unknown", "hidden", "error"} {
					t.Run(fmt.Sprintf("%02x-%d-%x-%s", profile, state, rev, fault), func(t *testing.T) {
						d, m := makeTestMedium(profile)
						d.mock = func(c, b []byte, out bool) error {
							switch c[0] {
							case 0x51:
								b[2] = 16 | state
								return nil
							case 0x23:
								b[3] = 8
								b[8] = 2
								b[10] = 8
								be.PutUint32(b[4:], 4096)
								return nil
							case 0x5a:
								if fault == "unknown" {
									return errors.New("no mode information")
								}
								b[1] = 10
								b[8] = 0x2a
								b[9] = 2
								if fault == "protected" {
									b[3] = 128
								}
								return nil
							case 0x28:
								if be.Uint32(c[2:]) == 1024 && fault == "error" {
									return errors.New("bad sector")
								}
							}
							return m.command(c, b, out)
						}
						if fault == "hidden" {
							m.disk[1028*B] = 1
						}
						s, e := d.Probe()
						mustRecord(t, e)
						if fault == "unknown" || fault == "protected" {
							if s.Writable() == nil || s.CheckBlank {
								t.Fatal("unsafe blank")
							}
							return
						}
						if !s.CheckBlank || s.State != 0 {
							t.Fatal(s)
						}
						r := stageCompat(t, d, s, newTestVolume(t, rev), "test")
						e = d.WriteRecording(r, 0, true, nil)
						if fault == "clean" {
							mustRecord(t, e)
							if m.writes == 0 {
								t.Fatal("no write")
							}
						} else if e == nil || m.writes != 0 {
							t.Fatal("overwrote unknown data")
						}
					})
				}
			}
		}
	}
}
func TestLegacyModeSense(t *testing.T) {
	for _, tc := range []string{"reject", "truncated", "deferred", "wrong-page", "io-error", "block-descriptor"} {
		t.Run(tc, func(t *testing.T) {
			attempts := 0
			d := &Drive{mock: func(c, b []byte, out bool) error {
				attempts++
				if c[0] == 0x5a {
					if tc == "io-error" {
						return errors.New("io failure")
					}
					sense := []byte{0x72, 5, 0x20, 0, 0, 0, 0, 0}
					if tc == "deferred" {
						sense[0] = 0x73
					}
					return commandFailure(c[0], 2, sense)
				}
				if out || c[0] != 0x1a || c[2] != 5 || c[1] != 8 || c[4] != 255 {
					t.Fatalf("unexpected %x", c)
				}
				i := 4
				if tc == "block-descriptor" {
					i = 12
					b[3] = 8
				}
				b[0] = byte(i + 15)
				b[i] = 5
				b[i+1] = 14
				b[i+2] = 0x40
				if tc == "wrong-page" {
					b[i] = 42
				}
				if tc == "truncated" {
					b[0]--
				}
				return nil
			}}
			page, e := d.page(5)
			if tc == "reject" || tc == "block-descriptor" {
				mustRecord(t, e)
				if len(page) != 16 || page[2] != 0x40 || attempts != 2 {
					t.Fatal(page)
				}
			} else if e == nil {
				t.Fatal("unexpected success")
			}
			if (tc == "deferred" || tc == "io-error") && attempts > 1 {
				t.Fatal("retried fatal failure")
			}
		})
	}
}
func TestSpeedOptIn(t *testing.T) {
	for _, allow := range []bool{false, true} {
		for _, tc := range []string{"unsupported", "deferred", "io-error", "medium-change"} {
			s := Status{Profile: 0x1a, Total: 4096}
			fallback, attempts := 0, 0
			d := &Drive{AllowAutoSpeed: allow, SpeedFallback: func() { fallback++ }, mock: func(c, b []byte, out bool) error {
				attempts++
				if c[0] != 0xb6 && c[0] != 0xbb {
					t.Fatal(c)
				}
				sense := []byte{0x72, 5, 0x26, 1, 0, 0, 0, 0}
				switch tc {
				case "deferred":
					sense[0] = 0x73
				case "io-error":
					return errors.New("failure")
				case "medium-change":
					sense[1], sense[2], sense[3] = 6, 0x28, 0
				}
				return commandFailure(c[0], 2, sense)
			}}
			e := d.setSpeed(s, 4)
			ok := allow && tc == "unsupported"
			if (e == nil) != ok || (fallback == 1) != ok || (attempts == 2) != (tc == "unsupported") {
				t.Fatal(allow, tc, e, fallback, attempts)
			}
		}
	}
}

func TestRecordedTrackDamage(t *testing.T) {
	for _, flag := range []byte{0, 16, 32, 48} {
		d := &Drive{mock: func(c, b []byte, out bool) error { b[5] = flag; be.PutUint32(b[24:], 128); return nil }}
		if _, e := d.RecordedEnd(1, 0); (e != nil) != (flag&32 != 0) {
			t.Fatal(flag, e)
		}
	}
}
