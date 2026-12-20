package main

import (
	"strings"
	"testing"
	"time"
)

func TestWriteSpeedDisplay(t *testing.T) {
	now := time.Unix(1700000000, 0)
	fits := func(string) bool { return true }
	var p progressState
	for _, tc := range []struct {
		oneX, x int64
		want    string
	}{
		{153600, 16, "2.46 MB/s  ·  16.00X"},
		{1385000, 8, "11.08 MB/s  ·  8.00X"},
		{1385000, 16, "22.16 MB/s  ·  16.00X"},
		{4495625, 2, "8.99 MB/s  ·  2.00X"},
	} {
		n := tc.oneX * tc.x
		p.update(now, "写入", 0, 4*n, tc.oneX)
		if s := p.detail(now, "", fits); strings.Contains(s, "X") {
			t.Fatal("stale initial speed", s)
		}
		now = now.Add(time.Second)
		p.update(now, "写入", n, 4*n, tc.oneX)
		if s := p.detail(now, "", fits); s != "25%    "+tc.want+"    剩余约 00:00:03" {
			t.Fatalf("wrong full speed display %q", s)
		}
		if s := p.detail(now, "", func(s string) bool { return !strings.Contains(s, "剩余") }); s != "25%    "+tc.want {
			t.Fatal("lost speed before ETA", s)
		}
		if s := p.detail(now, "", func(s string) bool { return s == tc.want }); s != tc.want {
			t.Fatal("narrow display", s)
		}
		if s := p.detail(now.Add(5*time.Second), "", fits); strings.Contains(s, "X") {
			t.Fatal("stale after stall", s)
		}
	}
	p.update(now, "校验", 0, 200, 0)
	now = now.Add(time.Second)
	p.update(now, "校验", 100, 200, 0)
	if s := p.detail(now, "", fits); strings.Contains(s, "X") || !strings.Contains(s, "/s") {
		t.Fatal("readback speed", s)
	}
	p.update(now, "正在格式化", 0, 65536, 0)
	p.update(now.Add(time.Second), "正在格式化", 32768, 65536, 0)
	if s := p.detail(now.Add(time.Second), "已用 00:01", fits); s != "50%    已用 00:01" {
		t.Fatal("hardware progress is not a byte count", s)
	}
}
