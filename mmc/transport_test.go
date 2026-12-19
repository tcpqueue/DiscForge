package mmc

import (
	"bytes"
	"testing"
)

func TestPassThroughHeaders(t *testing.T) {
	for _, bad := range []struct {
		op              byte
		n, size, offset int
		out             bool
	}{
		{0x28, 135, 8, 128, false}, {0x28, 136, 8, 127, false}, {0x28, 137, 8, 128, false}, {0x28, 136, 9, 128, false}, {0x2a, 64, 7, 128, true}, {0x28, 136, -1, 128, false},
	} {
		if passReply(bad.op, make([]byte, 8), make([]byte, 136), bad.n, bad.size, bad.offset, bad.out) == nil {
			t.Fatal("accepted bad transfer", bad)
		}
	}
	if err := passReply(0x2a, make([]byte, 8), make([]byte, 136), 64, 8, 128, true); err != nil {
		t.Fatal(err)
	}
	for _, op := range []byte{0x51, 0x52} {
		if checkTransfer(op, make([]byte, 36), 36, false) == nil {
			t.Fatalf("accepted empty status %x", op)
		}
	}
	for _, tc := range []struct {
		op          byte
		header      []byte
		short, full int
	}{
		{0x43, []byte{0, 18}, 12, 20},
		{0x46, []byte{0, 0, 0, 8, 0, 0, 0, 0x41, 0, 0x38, 1}, 8, 12},
		{0x23, []byte{0, 0, 0, 16}, 12, 20},
		{0x5a, []byte{0, 58, 0, 0, 0, 0, 0, 0, 5, 50}, 16, 60},
	} {
		packet := make([]byte, 128+64)
		copy(packet[128:], tc.header)
		dst := make([]byte, 64)
		if err := passReply(tc.op, dst, packet, 128+tc.short, tc.short, 128, false); err == nil || !bytes.Equal(dst, make([]byte, 64)) {
			t.Errorf("op %02x published truncated response", tc.op)
		}
		if err := passReply(tc.op, dst, packet, 128+tc.full, tc.full, 128, false); err != nil || !bytes.Equal(dst, packet[128:]) {
			t.Errorf("op %02x valid response: %v", tc.op, err)
		}
	}
}

func TestSpeedFallback(t *testing.T) {
	fixed := []byte{0x70, 0, 5, 0, 0, 0, 0, 6, 0, 0, 0, 0, 0x20, 0}
	for _, tc := range []struct {
		name      string
		speed     int
		status    byte
		sense     []byte
		ok, retry bool
	}{
		{"unsupported", 4, 2, fixed, true, true},
		{"descriptor", 8, 2, []byte{0x72, 5, 0x24, 0, 0, 0, 0, 0}, true, true},
		{"maximum", -2, 2, fixed, true, true},
		{"parameter", 4, 2, []byte{0x72, 5, 0x26, 1, 0, 0, 0, 0}, true, true},
		{"rate-overflow", 16, 2, fixed, false, false},
		{"truncated", 4, 2, fixed[:13], false, false},
		{"busy", 4, 8, fixed, false, false},
		{"medium-change", 4, 2, []byte{0x72, 6, 0x28, 0, 0, 0, 0, 0}, false, false},
		{"deferred", 4, 2, []byte{0x73, 5, 0x20, 0, 0, 0, 0, 0}, false, false},
		{"hardware", 4, 2, []byte{0x72, 4, 0x44, 0, 0, 0, 0, 0}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var commands []byte
			d := Drive{write: true, mock: func(c, b []byte, out bool) error {
				commands = append(commands, c[0])
				if c[0] == 0xb6 {
					return commandFailure(c[0], tc.status, tc.sense)
				}
				rate := tc.speed * 4495
				if tc.speed == -2 {
					rate = 65535
				}
				if c[0] != 0xbb || out || int(be.Uint16(c[4:])) != rate {
					t.Fatalf("bad fallback %x", c)
				}
				return nil
			}}
			err := d.setup(Status{Profile: 0x41, Free: 4000}, false, tc.speed)
			want := []byte{0xb6}
			if tc.retry {
				want = append(want, 0xbb)
			}
			if (err == nil) != tc.ok || !bytes.Equal(commands, want) {
				t.Fatal(err, commands)
			}
		})
	}
}

func TestStreaming(t *testing.T) {
	s := Status{Profile: 0x41, Next: 160, Free: 3200}
	d := Drive{write: true, mock: func(c, b []byte, out bool) error {
		if len(c) != 12 || c[10] != 28 || c[0] != 0xb6 || len(b) != 28 || be.Uint32(b[8:]) != 3359 || be.Uint32(b[12:]) != 0x10000000 || be.Uint32(b[16:]) != 1000 || be.Uint32(b[24:]) != 1000 || !out || be.Uint32(b[20:]) != 71920 {
			t.Errorf("BD 16x: command %x payload %x", c, b)
		}
		return nil
	}}
	if err := d.setup(s, false, 16); err != nil {
		t.Fatal(err)
	}
}
