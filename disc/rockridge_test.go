package disc

import (
	"bytes"
	"testing"
	"time"
)

func TestRockRidgePriority(t *testing.T) {
	q := New("ISO", "NAMES")
	q.Root.Kids = []*Node{{Name: "原名.txt", Size: 4, Inline: []byte("data"), Time: time.Now()}}
	var image bytes.Buffer
	interopOK(t, q.Build(&image, 0, 4096))
	raw := image.Bytes()
	joliet := bytes.Index(raw, wide("原名.txt"))
	if joliet < 0 {
		t.Fatal("missing Joliet")
	}
	copy(raw[joliet:], wide("短名.txt"))
	r := bytes.NewReader(raw)
	iso, e := OpenISO(r, 0)
	interopOK(t, e)
	rr, e := OpenRockRidge(r, 0)
	interopOK(t, e)
	if iso.Root.Find("短名.txt") == nil || rr.Root.Find("原名.txt") == nil || iso.RecoverRockRidge(rr) != 1 || iso.Root.Find("原名.txt") == nil {
		t.Fatal("name priority")
	}
	if iso.RecoverRockRidge(rr) != 0 {
		t.Fatal("spurious edit")
	}
}
