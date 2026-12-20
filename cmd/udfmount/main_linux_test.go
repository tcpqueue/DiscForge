package main

import (
	"os"
	"strconv"
	"testing"
)

func TestCaller(t *testing.T) {
	for _, s := range []string{"", " 1", "-1", "01", "1,gid=0", "4294967295"} {
		if _, _, e := caller(s); e == nil {
			t.Fatal("invalid UID", s)
		}
	}
	uid, _, e := caller(strconv.Itoa(os.Getuid()))
	if e != nil || int(uid) != os.Getuid() {
		t.Fatal(uid, e)
	}
}
