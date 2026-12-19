package app

import "testing"

func TestHistory(t *testing.T) {
	var h History[int]
	for i := 0; i < 15; i++ {
		h.Push(i)
	}
	for i := 14; i >= 3; i-- {
		if v, ok := h.Move(false, i+1); !ok || v != i {
			t.Fatal(i, v)
		}
	}
	if _, ok := h.Move(false, 3); ok {
		t.Fatal("limit")
	}
	if v, ok := h.Move(true, 3); !ok || v != 4 {
		t.Fatal(v)
	}
	h.Push(4)
	if _, ok := h.Move(true, 5); ok {
		t.Fatal("stale redo")
	}
	h.Clear()
	if len(h.Past)+len(h.Future) != 0 {
		t.Fatal("history retained")
	}
}
