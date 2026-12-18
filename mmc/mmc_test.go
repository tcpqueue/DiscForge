package mmc

import (
	"bytes"
	"fmt"
	"os"
	"testing"
)

func TestBurn(t *testing.T) {
	for _, scenario := range []string{"ok", "changed", "closed", "small", "corrupt", "failure", "wrong profile", "final"} {
		t.Run(scenario, func(t *testing.T) {
			f, e := os.CreateTemp(t.TempDir(), "session")
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			data := bytes.Repeat([]byte{0x9b}, 320*B)
			f.Write(data)
			var storage []byte
			var events []byte
			second := false
			d := Drive{write: true, mock: func(c, b []byte, out bool) error {
				switch c[0] {
				case 0x46:
					b[7] = 0x1b
					if scenario == "wrong profile" {
						b[7] = 0x1a
					}
				case 0x51:
					b[6] = 1
					if second && scenario == "changed" {
						b[6] = 2
					}
				case 0x52:
					b[6] = 64
					b[7] = 1
					be.PutUint32(b[16:], 4096)
					if scenario == "small" {
						be.PutUint32(b[16:], 100)
					}
				case 0x2a:
					if !out || int(be.Uint32(c[2:]))*B != len(storage) {
						t.Fatal("wrong offset")
					}
					if scenario == "failure" {
						return fmt.Errorf("write failure")
					}
					storage = append(storage, b...)
				case 0x35:
					events = append(events, 0x35)
				case 0x5b:
					events = append(events, c[2])
				case 0x28:
					copy(b, storage[int(be.Uint32(c[2:]))*B:])
					if scenario == "corrupt" {
						b[0]++
					}
				default:
					t.Fatal(c)
				}
				return nil
			}}
			s, e := d.Probe()
			if e != nil {
				t.Fatal(e)
			}
			second = true
			if scenario == "closed" {
				d.write = false
			}
			written, verified := int64(0), int64(0)
			d.Progress = func(stage string, n, total int64) {
				if total != int64(len(data)) || n < 0 || n > total {
					t.Fatal(stage, n, total)
				}
				switch stage {
				case "正在写入光盘":
					if n != int64(len(storage)) || n < written {
						t.Fatal("premature write progress", n)
					}
					written = n
				case "正在回读校验光盘":
					if written != total || n < verified {
						t.Fatal("premature verify progress", n)
					}
					verified = n
				default:
					t.Fatal(stage)
				}
			}
			e = d.Burn(s, f, scenario == "final", 0, func(string) {})
			if scenario == "ok" || scenario == "final" {
				if verified != int64(len(data)) {
					t.Fatal("incomplete progress")
				}
			} else if verified != 0 {
				t.Fatal("verified corrupt or unwritten data")
			}
			switch scenario {
			case "ok", "final":
				want := byte(2)
				if scenario == "final" {
					want = 6
				}
				if e != nil || !bytes.Equal(events, []byte{0x35, 1, want}) || !bytes.Equal(data, storage) {
					t.Fatal(e, events)
				}
			case "corrupt":
				if e == nil {
					t.Fatal("readback failed to detect corruption")
				}
			default:
				if e == nil || len(storage) > 0 || len(events) > 0 {
					t.Fatal("should block")
				}
			}
		})
	}
}
func TestClosedMedia(t *testing.T) {
	for _, m := range []Status{{Profile: 27, Valid: true, State: 2, Free: 400, Track: 1}, {Profile: 27, State: 1, Valid: true, Free: 400, Next: 17, Track: 2}, {Profile: 27, State: 1, Valid: true, Free: 400, Open: true, Track: 2}} {
		if m.Writable() == nil {
			t.Fatal(m)
		}
	}
}
