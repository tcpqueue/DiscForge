package app

import (
	"discforge/disc"
	"discforge/mmc"
	"testing"
)

func TestCopyTargetBinding(t *testing.T) {
	s := mmc.Status{Profile: 0x43, Total: 8192, Free: 8192, Valid: true, Key: [32]byte{11}}
	p := CopyTarget{Path: "target", Medium: s}
	if !p.matches("target", s) || p.matches("another", s) {
		t.Fatal("path binding")
	}
	change := s
	change.Key[1]++
	if p.matches("target", change) {
		t.Fatal("accepted swapped media")
	}
	change = s
	change.Next = 32
	if p.matches("target", change) {
		t.Fatal("accepted new position")
	}
	v := disc.New("UDF", "SOURCE")
	if p.CopyRevision(v, false) != 0x250 || p.CopyRevision(v, true) != 0x201 {
		t.Fatal("blank BD policy")
	}
	p.Medium.State = 1
	p.Revision = 0x150
	if p.CopyRevision(v, false) != 0x150 || p.CopyRevision(v, true) != 0x150 {
		t.Fatal("append changed target format")
	}
	p.Medium.State = 0
	p.Medium.Profile = 0x1a
	if p.CopyRevision(v, false) != 0x201 {
		t.Fatal("non-BD converted")
	}
}
