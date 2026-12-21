package mmc

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

// Emulate a recorded DVD+RW. Only the status bits change on resume.
func TestRecordedDVDBackground(t *testing.T) {
	for _, test := range []string{"resume", "ready", "waiting", "swapped", "cancelled", "finished", "not-owner", "wrong-profile", "missing-restart", "metadata-changed", "empty-after", "read-only"} {
		t.Run(test, func(t *testing.T) {
			d, m := makeTestMedium(0x1a)
			h := m.disk[16*B:]
			copy(h, "\x01CD001\x01")
			h[81] = 4
			be.PutUint32(h[84:], 1024)
			copy(m.disk[1000*B:], "recorded user data")
			before := bytes.Clone(m.disk)
			bg := byte(1)
			if test == "waiting" {
				bg = 2
			}
			formats := 0
			d.mock = func(c, b []byte, out bool) error {
				if out && c[0] != 4 {
					t.Fatalf("unexpected outgoing command %x", c)
				}
				switch c[0] {
				case 0x51:
					b[2] = 18
					b[7] = bg
				case 0x23:
					b[3] = 16
					b[8] = 2
					b[16] = 0x26 << 2
					be.PutUint32(b[4:], 4096)
					be.PutUint32(b[12:], 4096)
					if test == "missing-restart" {
						b[16] = 0x10 << 2
					}
				case 4:
					formats++
					if !out || len(b) != 12 || b[1] != 0x82 || b[3] != 8 || b[8] != 0x26<<2 || b[9] != 0 || b[10] != 0 || b[11] != 1 || bg != 1 {
						t.Fatalf("unsafe restart %x", b)
					}
					bg = 3
					if test == "ready" {
						bg = 2
					}
					if test == "metadata-changed" {
						h[53]++
					}
					if test == "empty-after" {
						clear(m.disk)
					}
				case 0:
					if test == "waiting" {
						bg = 3
					}
				default:
					return m.command(c, b, out)
				}
				return nil
			}
			s, e := d.Probe()
			if e != nil || s.State != 1 || s.End != 1024 || (s.Writable() == nil) != (test == "waiting") {
				t.Fatal(s, e)
			}
			switch test {
			case "swapped":
				h[52]++
			case "cancelled":
				ctx, stop := context.WithCancel(context.Background())
				stop()
				d.Context = ctx
			case "not-owner":
				d.write = false
			case "wrong-profile":
				m.profile = 0x13
			case "finished":
				bg = 3
			case "read-only":
				s.ReadOnly = true
			}
			q, e := d.ResumeBackground(s, nil)
			switch test {
			case "ready":
				if e != nil || q.Background != BackgroundRunning || q.Writable() != nil || formats != 1 || !bytes.Equal(before, m.disk) {
					t.Fatal(e, q)
				}
			case "resume":
				if e != nil || q.Background != BackgroundComplete || q.End != s.End || q.Writable() != nil || formats != 1 || !bytes.Equal(before, m.disk) {
					t.Fatalf("resume: %v %v", q, e)
				}
			case "metadata-changed", "empty-after":
				if e == nil || formats != 1 {
					t.Fatalf("unverified result: %v %v", q, e)
				}
			case "waiting":
				if e == nil || s.CanResumeBackground() {
					t.Fatal("running disc offered restart")
				}
				if e = d.Initialize(s, nil); e != nil || formats != 0 {
					t.Fatal("wait only", e)
				}
			default:
				if e == nil || formats != 0 {
					t.Fatal("unsafe restart", e, formats)
				}
				if test == "cancelled" && !errors.Is(e, context.Canceled) {
					t.Fatal(e)
				}
			}
			if m.writes != 0 {
				t.Fatal("resume issued sector writes")
			}
		})
	}
}
