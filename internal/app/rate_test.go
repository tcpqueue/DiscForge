package app

import (
	"testing"
	"time"
)

func TestThroughput(t *testing.T) {
	var r Rate
	start := time.Unix(1, 0)
	r.Update(start, 0, true)
	r.Update(start.Add(time.Second), 512, false)
	if n, d := r.Estimate(start.Add(time.Second), 512, 2048); n != 512 || d != 3*time.Second {
		t.Fatal(n, d)
	}
	if n, _ := r.Estimate(start.Add(6*time.Second), 512, 2048); n != 0 {
		t.Fatal("stale sample")
	}
	r.Update(start.Add(7*time.Second), 1024, true)
	if n, _ := r.Estimate(start.Add(7*time.Second), 1024, 2048); n != 0 {
		t.Fatal("not reset")
	}
}
