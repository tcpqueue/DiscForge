package mmc

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestProgressSenseFieldOffsets(t *testing.T) {
	for _, tc := range []struct {
		kind, flag byte
		want       int
	}{
		{2, 0x80, 0x1234}, {2, 0, -1}, {0xa, 0, 0x3456},
	} {
		p := []byte{0x72, 2, 4, 4, 0, 0, 0, 8, tc.kind, 6, 0, 0, tc.flag, 0x12, 0x34, 0x56}
		var w *driveWait
		if !errors.As(commandFailure(0, 2, p), &w) || w.progress != tc.want {
			t.Fatalf("descriptor %x: %#v", tc.kind, w)
		}
		if waitSense(p[:15], "").progress != -1 {
			t.Fatal("truncated descriptor")
		}
		p[7] = 7
		if waitSense(p, "").progress != -1 {
			t.Fatal("past declared data")
		}
	}
}

func TestDriveRevokedOnEject(t *testing.T) {
	for _, errEject := range []error{nil, os.ErrPermission} {
		var after bool
		d := &Drive{write: true, locked: true, mock: func(c, b []byte, out bool) error {
			if after {
				t.Error("command after release", c[0])
			}
			if c[0] == 0x1b {
				after = true
				return errEject
			}
			return nil
		}}
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				buf := make([]byte, B)
				<-start
				for j := 0; j < 100; j++ {
					_, _ = d.ReadAt(buf, 0)
					_ = d.writeBlocks(0, buf)
				}
			}()
		}
		close(start)
		if e := d.Eject(); e != errEject {
			t.Fatal(e)
		}
		wg.Wait()
		if d.canWrite() || d.writeBlocks(0, make([]byte, B)) == nil || !errors.Is(d.cmd([]byte{0x2a}, nil, true), os.ErrClosed) {
			t.Fatal("stale writer")
		}
		mustRecord(t, d.Close())
	}
}

func TestCompactWithholdsUnverifiedBackup(t *testing.T) {
	d, m := makeTestMedium(0x12)
	v := newTestVolume(t, 0x201)
	dir := t.TempDir()
	putTestFile(t, v, dir, "keep", "saved")
	putTestFile(t, v, dir, "old", "old")
	for i := 0; i < 2; i++ {
		s, e := d.Probe()
		mustRecord(t, e)
		if i == 1 {
			v, e = d.ReadProject(s)
			mustRecord(t, e)
			if !v.Root.Remove("old") {
				t.Fatal("remove")
			}
		}
		r, e := s.PrepareRecording(v, revFile(t, 0), false)
		mustRecord(t, e)
		mustRecord(t, d.WriteRecording(r, 0, true, nil))
	}
	s, e := d.Probe()
	mustRecord(t, e)
	dest := filepath.Join(dir, "backup.iso")
	before := bytes.Clone(m.disk)
	compare := false
	d.Progress = func(stage string, done, total int64) {
		if stage == "正在逐扇区比对" && done == 0 {
			compare = true
			if _, e := os.Lstat(dest); !os.IsNotExist(e) {
				t.Error("published before verification")
			}
		}
	}
	prev := d.mock
	d.mock = func(c, b []byte, out bool) error {
		e := prev(c, b, out)
		if compare && c[0] == 0x28 && e == nil && len(b) > 0 {
			b[0] ^= 1
		}
		return e
	}
	if _, e = d.Compact(s, dest, revFile(t, 0), nil); e == nil || !compare || !bytes.Equal(before, m.disk) {
		t.Fatal("unsafe compaction", e)
	}
	if _, e = os.Lstat(dest); !os.IsNotExist(e) {
		t.Fatal("unverified backup retained", e)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, ".discforge-output-*")); len(leftovers) != 0 {
		t.Fatal(leftovers)
	}
}
