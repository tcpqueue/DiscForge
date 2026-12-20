package storage

import (
	"errors"
	"reflect"
	"testing"
)

func TestPairQuotas(t *testing.T) {
	for _, c := range []struct {
		x, y  string
		first int64
	}{{"", "", 2}, {"a", "b", 2}, {"a", "a", 5}} {
		seen := map[string]int64{}
		fail := errors.New("second volume full")
		e := checkPair("stage", 2, "output", 3, c.x, c.y, func(path string, size int64) error {
			seen[path] = size
			if path == "output" {
				return fail
			}
			return nil
		})
		if !errors.Is(e, fail) || !reflect.DeepEqual(seen, map[string]int64{"stage": c.first, "output": 3}) {
			t.Fatal(e, seen)
		}
	}
}
