package mmc

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func revFile(t *testing.T, blocks int) *os.File {
	t.Helper()
	f, e := os.CreateTemp(t.TempDir(), "sim-")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { f.Close() })
	if e = f.Truncate(int64(blocks * B)); e != nil {
		t.Fatal(e)
	}
	return f
}
func TestReviewDamageAndBUFE(t *testing.T) {
	for _, flag := range []byte{0, 16, 32, 48} {
		d, m := makeTestMedium(9)
		var selectBuf byte
		d.mock = func(c, b []byte, out bool) error {
			e := m.command(c, b, out)
			if c[0] == 0x52 {
				b[5] = flag
			}
			if c[0] == 0x5a {
				b[10] = 0x40
			}
			if c[0] == 0x55 {
				selectBuf = b[10] & 0x40
			}
			return e
		}
		s, e := d.Probe()
		if e != nil {
			t.Fatal(e)
		}
		setup := d.setup(s, false, 0)
		burn := d.BurnVerified(s, revFile(t, 320), false, 0, true, func(string) {})
		t.Logf("CD-R byte5=%02x writable=%t setupOK=%t burnOK=%t packets=%d BUFE=40->%02x", flag, s.Writable() == nil, setup == nil, burn == nil, m.writes, selectBuf)
		if flag&0x20 != 0 {
			if burn == nil || setup == nil || m.writes != 0 {
				t.Fatal("damaged track accepted")
			}
		} else if burn != nil || setup != nil || m.writes == 0 || selectBuf != 0x40 {
			t.Fatal("write rejected or BUFE lost")
		}
	}
}

func TestReviewRepair(t *testing.T) {
	for _, flag := range []byte{0, 16, 32, 48} {
		var closes int
		d := Drive{write: true, mock: func(c, b []byte, out bool) error {
			switch c[0] {
			case 0x46:
				b[7] = 0x1b
			case 0x51:
				b[2], b[6] = 5, 1
			case 0x43:
				return fmt.Errorf("simulated no TOC")
			case 0x52:
				b[2], b[5], b[7] = 1, flag, 2
				be.PutUint32(b[28:], 1023)
			case 0x5b:
				closes++
			default:
				t.Fatalf("unexpected %x", c[0])
			}
			return nil
		}}
		s, e := d.Probe()
		var repaired bool
		if e == nil {
			repaired = d.Maintenance(s, false) == nil
		}
		t.Logf("DVD+R byte5=%02x probeOK=%t repairOK=%t closeCommands=%d", flag, e == nil, repaired, closes)
		if flag&0x20 != 0 {
			if repaired || closes != 0 {
				t.Fatal("damaged track closed")
			}
		} else if !repaired || closes != 2 {
			t.Fatal("wrongly refused repair")
		}
	}
}

func TestReviewFormat(t *testing.T) {
	f := make([]byte, 44)
	f[3], f[8] = 40, 1
	for i, typ := range []byte{0x13, 0x15, 0, 0x10} {
		be.PutUint32(f[12+8*i:], 4096)
		f[16+i*8] = typ << 2
	}
	s := Status{Profile: 0x13}
	b, e := formatDescriptor(s, f)
	if e != nil || b[8]>>2 != 0x10 || b[1]&2 == 0 {
		t.Fatal(b, e)
	}
	f[3] = 16
	if _, e = formatDescriptor(s, f); e == nil {
		t.Fatal("accepted grow")
	}
}
func TestReviewControls(t *testing.T) {
	for _, profile := range []byte{0x41, 0x1a} {
		d, m := makeTestMedium(profile)
		rateCommands := 0
		d.mock = func(c, b []byte, out bool) error {
			if c[0] == 0xb6 || c[0] == 0xbb {
				rateCommands++
			}
			return m.command(c, b, out)
		}
		s, e := d.Probe()
		if e != nil {
			t.Fatal(e)
		}
		e = d.BurnVerified(s, revFile(t, 336), false, 4, true, func(string) {})
		t.Logf("invalid stage profile %x, speedCommands=%d writes=%d result=%v", profile, rateCommands, m.writes, e)
		if e == nil || m.writes != 0 || rateCommands != 0 {
			t.Fatal("preflight mismatch")
		}
	}
	d, m := makeTestMedium(0x1b)
	s, e := d.Probe()
	if e != nil {
		t.Fatal(e)
	}
	f := revFile(t, 320)
	if err := d.BurnVerified(s, f, false, 0, true, nil); err != nil || m.writes == 0 {
		t.Fatal(err)
	}
}

func TestReviewISOCommit(t *testing.T) {
	d, m := makeTestMedium(0x1a)
	v := newTestVolume(t, 0)
	for i := 0; i < 2; i++ {
		s, e := d.Probe()
		mustRecord(t, e)
		mustRecord(t, v.Root.Folder(fmt.Sprintf("folder%d", i)))
		f := revFile(t, 0)
		rec, e := s.PrepareRecording(v, f, false)
		mustRecord(t, e)
		var changed bool
		status := func(msg string) {
			if msg == "校验完成，切换 ISO 目录" {
				if _, err := f.WriteAt([]byte("UPDATED"), 16*B+40); err != nil {
					t.Fatal(err)
				}
				changed = true
			}
		}
		oldHead := string(m.disk[:32*B])
		e = d.WriteRecording(rec, 0, true, status)
		if i == 0 {
			mustRecord(t, e)
		}
		if i == 1 {
			inHead := string(m.disk[16*B+40 : 16*B+47])
			inVerified := string(m.disk[(s.Next+16)*B+40 : (s.Next+16)*B+47])
			t.Logf("post-verify change=%t head=%q verified session=%q WriteRecording err=%v", changed, inHead, inVerified, e)
			if !changed || e == nil || string(m.disk[:32*B]) != oldHead {
				t.Fatal("unverified data committed")
			}
		}
		v, e = d.ReadProject(func() Status { x, err := d.Probe(); mustRecord(t, err); return x }())
		mustRecord(t, e)
	}
}

func TestReviewResponse(t *testing.T) {
	page := make([]byte, 128)
	be.PutUint16(page, 220)
	page[8] = 5
	page[9] = 50
	mustRecord(t, checkTransfer(0x5a, page, 60, false))
	page[9] = 70
	t.Logf("same but incomplete page: %v", checkTransfer(0x5a, page, 60, false))
	if checkTransfer(0x5a, page, 60, false) == nil {
		t.Fatal("short page not rejected")
	}
}

func TestReviewTrayAndClose(t *testing.T) {
	var calls []byte
	started, finish := make(chan struct{}), make(chan struct{})
	d := &Drive{write: true, mock: func(c, b []byte, out bool) error {
		switch c[0] {
		case 0x1e:
			calls = append(calls, c[4])
		case 0:
			close(started)
			<-finish
		default:
			t.Errorf("unexpected %x", c)
		}
		return nil
	}}
	_, err := d.protectTray()
	mustRecord(t, err)
	ready, closed := make(chan error), make(chan error)
	go func() { ready <- d.Ready() }()
	<-started
	go func() { closed <- d.Close() }()
	close(finish)
	mustRecord(t, <-ready)
	mustRecord(t, <-closed)
	if d.Ready() != os.ErrClosed || len(calls) != 2 || calls[0] != 1 || calls[1] != 0 {
		t.Fatal(calls)
	}
}
func TestReviewSense(t *testing.T) {
	data := []byte{0x72, 1, 0, 0, 0, 0, 0, 0}
	if commandFailure(0x28, 2, data) != nil || commandFailure(0x2a, 2, data) == nil {
		t.Fatal("recovered error")
	}
	data = []byte{0x72, 2, 4, 4, 0, 0, 0, 8, 0xa, 6, 0, 0, 0, 0, 0x80, 0}
	var e *driveWait
	if !errors.As(commandFailure(0, 2, data), &e) || e.progress != 32768 {
		t.Fatal(e)
	}
	for _, op := range []byte{0x23, 0x43} {
		calls := 0
		d := &Drive{mock: func(c, b []byte, out bool) error {
			calls++
			if op == 0x23 {
				b[3] = 24
			} else {
				be.PutUint16(b, 26)
			}
			return checkTransfer(op, b, len(b), false)
		}}
		b, e := d.get(op, 0, 0, 12)
		if e != nil || calls != 2 || len(b) != 28 {
			t.Fatal(calls, e)
		}
	}
}
func TestReviewClosedCD(t *testing.T) {
	for _, profile := range []byte{8, 9, 10} {
		checkClosedCD(t, profile)
	}
}
func checkClosedCD(t *testing.T, profile byte) {
	d, m := makeTestMedium(profile)
	m.starts = []int{0}
	m.ends = []int{640}
	m.next = 640
	m.sealed = true
	d.mock = func(c, b []byte, out bool) error {
		if c[0] == 0x28 && be.Uint32(c[2:]) == 639 {
			return commandFailure(0x28, 2, []byte{0x72, 3, 0x11, 0, 0, 0, 0, 0})
		}
		return m.command(c, b, out)
	}
	s, e := d.Probe()
	if e != nil || !s.ReadOnly || s.Writable() == nil {
		t.Fatal(e, s)
	}
}

func TestReviewMaintenanceProgress(t *testing.T) {
	d, m := makeTestMedium(0x1a)
	first := true
	reads := 0
	d.mock = func(c, b []byte, out bool) error {
		switch c[0] {
		case 0:
			if first {
				first = false
				return &driveWait{"format", 32768}
			}
			return nil
		case 0x51:
			reads++
			if e := m.command(c, b, out); e != nil {
				return e
			}
			if reads == 1 {
				b[7] = 2
			} else {
				b[7] = 3
			}
			return nil
		}
		return m.command(c, b, out)
	}
	var events []string
	d.Progress = func(stage string, done, total int64) {
		if done != 32768 || total != 65536 {
			t.Fatal(done, total)
		}
		events = append(events, "progress")
	}
	err := d.waitMaintenance(Status{Profile: 0x1a}, false, func(msg string) { events = append(events, "report") }, time.Now().Add(time.Second), 0)
	if err != nil || reads < 3 || fmt.Sprint(events) != "[progress report]" {
		t.Fatal(err, reads, events)
	}
	if d.waitMaintenance(Status{}, false, func(string) {}, time.Now().Add(-time.Second), 0) == nil {
		t.Fatal("deadline")
	}
}
