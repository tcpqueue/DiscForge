package mmc

import (
	"encoding/binary"
	"os"
	"testing"
)

func TestTransferBounds(t *testing.T) {
	for _, q := range []struct {
		op                 byte
		requested, minimum int
	}{{0x51, 34, 12}, {0x52, 36, 32}, {0x46, 8, 8}, {0x28, B, B}, {0x43, 804, 20}, {0x23, 252, 12}, {0x5a, 128, 24}} {
		b := make([]byte, q.requested)
		switch q.op {
		case 0x51, 0x52:
			be.PutUint16(b, uint16(q.minimum-2))
		case 0x46:
			be.PutUint32(b, 4)
		case 0x43:
			be.PutUint16(b, 18)
		case 0x23:
			b[3] = 8
		case 0x5a:
			b[9] = 14
		}
		if checkTransfer(q.op, b, q.minimum, false) != nil {
			t.Fatalf("valid response %x", q.op)
		}
		for _, n := range []int{-1, 0, q.minimum - 1, q.requested + 1} {
			if checkTransfer(q.op, b, n, false) == nil {
				t.Fatalf("op %x accepted %d bytes", q.op, n)
			}
		}
	}
	if checkTransfer(0x2a, make([]byte, B), B-1, true) == nil {
		t.Fatal("short write")
	}
	d := Drive{mock: func([]byte, []byte, bool) error { t.Fatal("wrapped sector"); return nil }}
	if _, err := d.ReadAt(make([]byte, 1), 1<<32*B); err == nil {
		t.Fatal("overflow")
	}
}

func TestMediaChangeBeforeWrite(t *testing.T) {
	d := Drive{write: true, mock: func(c, b []byte, _ bool) error {
		switch c[0] {
		case 0x46:
			b[7] = 27
		case 0x51:
			b[6] = 1
		case 0x52:
			b[6] = 64
			b[7] = 1
			be.PutUint32(b[16:], 1024)
		default:
			t.Fatalf("unexpected command %x", c[0])
		}
		return nil
	}}
	old, err := d.Probe()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(t.TempDir(), "data")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = f.Truncate(320 * B); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		s := old
		switch i {
		case 0:
			s.End++
		case 1:
			s.Free--
		case 2:
			s.Track++
		}
		if d.Burn(s, f, false, 0, func(string) {}) == nil {
			t.Fatal("changed medium accepted")
		}
	}
}
func TestReadonlyDVDLeadout(t *testing.T) {
	for _, toc := range []int{542, 543, 544} {
		d := Drive{mock: func(c, b []byte, _ bool) error {
			switch c[0] {
			case 0x46:
				b[7] = 0x10
			case 0x51:
				b[2] = 2
				b[6] = 1
			case 0x43:
				be.PutUint16(b, 18)
				b[6] = 1
				b[14] = 170
				be.PutUint32(b[16:], uint32(toc))
			case 0x25:
				be.PutUint32(b, 543)
				be.PutUint32(b[4:], B)
			case 0x28:
			default:
				t.Fatalf("unexpected command %x", c[0])
			}
			return nil
		}}
		s, err := d.Probe()
		want := toc
		if toc == 543 {
			want = 544
		}
		if err != nil || s.End != want || s.Writable() == nil {
			t.Fatal(toc, s, err)
		}
	}
}

func TestUDFVolumeIdentity(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		id := byte(1)
		d := Drive{mock: func(c, b []byte, out bool) error {
			if out {
				t.Fatal("probe attempted write")
			}
			switch c[0] {
			case 0x46:
				if fallback {
					return os.ErrInvalid
				}
				b[7] = 0x10
			case 0x51:
				b[2] = 2
				b[6] = 1
			case 0x43:
				be.PutUint16(b, 18)
				b[6] = 1
				b[14] = 170
				be.PutUint32(b[16:], 768)
			case 0x25:
				be.PutUint32(b, 767)
				be.PutUint32(b[4:], B)
			case 0x28:
				switch be.Uint32(c[2:]) {
				case 16:
					copy(b[1:], "BEA01")
				case 256:
					b[0] = 2
					binary.LittleEndian.PutUint32(b[20:], 96)
				case 96:
					b[0] = 1
					b[72] = id
				case 767:
					b[0] = 2
				default:
					t.Fatal("unexpected sector", be.Uint32(c[2:]))
				}
			default:
				t.Fatal(c)
			}
			return nil
		}}
		probe := func() [32]byte {
			s, e := d.Probe()
			if e != nil || s.Writable() == nil {
				t.Fatal(fallback, s, e)
			}
			return s.Key
		}
		original := probe()
		if probe() != original {
			t.Fatal("unstable UDF fingerprint")
		}
		id++
		if probe() == original {
			t.Fatal("same size different UDF volume accepted", fallback)
		}
	}
}
