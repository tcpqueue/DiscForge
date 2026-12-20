package mmc

import (
	"fmt"
	"os"
	"testing"
)

func TestWriteSpeedMedium(t *testing.T) {
	for _, profile := range dataProfiles {
		t.Run(fmt.Sprintf("profile-%02x", profile), func(t *testing.T) {
			want := int64(1385000)
			switch profile {
			case 9, 10:
				want = 153600
			case 0x41, 0x43:
				want = 4495625
			}
			dir := t.TempDir()
			d, _ := makeTestMedium(profile)
			s, e := d.Probe()
			mustRecord(t, e)
			v := newTestVolume(t, 0x250)
			putTestFile(t, v, dir, "test", "speed")
			f, e := os.CreateTemp(dir, "track")
			mustRecord(t, e)
			defer f.Close()
			r, e := s.PrepareRecording(v, f, false)
			mustRecord(t, e)
			var started, finished, verified bool
			d.WriteProgress = func(stage string, done, total, oneX int64) {
				if oneX != want || stage != "正在写入光盘" || total <= 0 || done > total || finished {
					t.Fatalf("unexpected write sample %q %d/%d oneX=%d", stage, done, total, oneX)
				}
				started = started || done == 0
				finished = done == total
			}
			d.Progress = func(stage string, done, total int64) {
				if stage == "正在回读校验光盘" && done == total && total > 0 {
					verified = true
				}
			}
			mustRecord(t, d.WriteRecording(r, 0, true, nil))
			if !started || !finished || !verified {
				t.Fatalf("start=%t end=%t verify=%t", started, finished, verified)
			}
		})
	}
	if (Status{}).writeUnit() != 0 {
		t.Fatal("unknown profile has speed")
	}
}
