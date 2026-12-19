package mmc

import (
	"context"
	"discforge/internal/transfer"
	"errors"
	"testing"
	"time"
)

func TestDeferredAndClassifiedSense(t *testing.T) {
	for _, data := range [][]byte{{0x73, 5, 0x26, 1, 0, 0, 0, 0}, {0x71, 0, 1, 0, 0, 0, 0, 6, 0, 0, 0, 0, 0x11, 0}} {
		for _, op := range []byte{0x28, 0xb6, 0x00} {
			e := commandFailure(op, 2, data)
			var s *SenseError
			if !errors.As(e, &s) || !s.Deferred || errors.Is(e, errNoStreaming) || errors.Is(e, errUnreadableSector) {
				t.Fatal(e)
			}
		}
	}
	for a, cause := range map[byte]error{0x3a: ErrNoMedia, 0x28: ErrMediumChanged} {
		if !errors.Is(commandFailure(0, 2, []byte{0x72, 2, a, 0, 0, 0, 0, 0}), cause) {
			t.Fatal(a)
		}
	}
}
func TestCancelBetweenPackets(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	writes, flush := 0, 0
	d := Drive{Context: ctx, write: true, mock: func(c, b []byte, out bool) error {
		switch c[0] {
		case 0x46:
			be.PutUint32(b, 4)
			b[7] = 0x1b
		case 0x51:
			b[6] = 1
		case 0x52:
			b[2] = 1
			b[6] = 64
			b[7] = 1
			be.PutUint32(b[16:], 3200)
		case 0x2a:
			writes++
			stop()
		case 0x35:
			flush++
		default:
			t.Fatalf("unexpected command %x", c)
		}
		return nil
	}}
	s, e := d.Probe()
	if e != nil {
		t.Fatal(e)
	}
	e = d.BurnVerified(s, revFile(t, 320), false, 0, true, nil)
	if !errors.Is(e, context.Canceled) || writes != 1 || flush != 1 {
		t.Fatal(writes, flush, e)
	}
	if e = d.enter(transfer.Writing); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if e = d.waitMaintenance(s, true, nil, time.Now().Add(time.Minute), 0); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
