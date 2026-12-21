package mmc

import (
	"errors"
	"os"
	"testing"
)

type traySession struct {
	failPrevent         bool
	calls               []byte
	trayErr, releaseErr error
}

func (s *traySession) send(c, b []byte, out bool) error {
	if len(c) != 6 || c[0] != 0x1e || len(b) != 0 || out {
		return errors.New("unexpected transport command")
	}
	s.calls = append(s.calls, c[4])
	if s.failPrevent || c[4] == 0 {
		return s.trayErr
	}
	return nil
}
func (s *traySession) close() error {
	s.calls = append(s.calls, 2)
	return s.releaseErr
}
func TestCommandSessionRelease(t *testing.T) {
	for _, failPrevent := range []bool{false, true} {
		s := &traySession{failPrevent: failPrevent, trayErr: errors.New("tray"), releaseErr: errors.New("release")}
		d := &Drive{session: s, write: true}
		got, err := d.protectTray()
		want := []byte{1, 2}
		if failPrevent {
			if got != nil {
				t.Fatal("published drive without tray lock")
			}
		} else {
			if err != nil || got != d {
				t.Fatalf("open: %v", err)
			}
			err = d.Close()
			want = []byte{1, 0, 2}
		}
		if !errors.Is(err, s.trayErr) || !errors.Is(err, s.releaseErr) {
			t.Fatalf("lost failure: %v", err)
		}
		if d.canWrite() || !errors.Is(d.Ready(), os.ErrClosed) || d.Close() != nil || string(s.calls) != string(want) {
			t.Fatalf("unexpected call order or stale session: %v", s.calls)
		}
	}
}
