package disc

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExclusivePublication(t *testing.T) {
	for _, mode := range []string{"ISO", "VAT", "Master"} {
		for _, cancel := range []bool{true, false} {
			dir := t.TempDir()
			path := filepath.Join(dir, "保留.iso")
			ctx, stop := context.WithCancel(context.Background())
			v := New("UDF", "Test")
			if mode == "ISO" {
				v.Format = "ISO"
			}
			v.Context = ctx
			once := false
			v.Progress = func(stage string, done, total int64) {
				if !once {
					once = true
					if cancel {
						stop()
					} else {
						interopOK(t, os.WriteFile(path, []byte("original"), 0600))
					}
				}
			}
			save := v.Save
			if mode == "Master" {
				save = v.MasterUDF
			}
			err := save(path)
			stop()
			files, e := os.ReadDir(dir)
			interopOK(t, e)
			if cancel {
				if !errors.Is(err, context.Canceled) || len(files) != 0 {
					t.Fatal(mode, err, files)
				}
			} else {
				b, e := os.ReadFile(path)
				interopOK(t, e)
				if !errors.Is(err, os.ErrExist) || len(files) != 1 || string(b) != "original" {
					t.Fatal(mode, err, files)
				}
			}
		}
	}
}
func TestDirectoryCollisions(t *testing.T) {
	const blocks = 2048
	b := make([]byte, blocks*B)
	for i := 0; i < 4; i++ {
		b[(2+512*i)*B] = byte(i)
	}
	src := &countedDisc{bytes.NewReader(b), 0, -1}
	r := &directoryReader{source: src, end: blocks}
	buf := make([]byte, B)
	for k := 0; k < 10; k++ {
		for i := 0; i < 4; i++ {
			_, e := r.ReadAt(buf, int64(2+512*i)*B)
			interopOK(t, e)
			if buf[0] != byte(i) {
				t.Fatal(i)
			}
		}
	}
	if src.requests != 4 {
		t.Fatal(src.requests)
	}
}
func TestSessionSignaturesRefresh(t *testing.T) {
	b := make([]byte, 32*B)
	copy(b[16*B+1:], "CD001")
	src := &countedDisc{bytes.NewReader(b), 0, -1}
	v := New("ISO", "Test")
	v.R = src
	interopOK(t, v.CheckMedium([]int{0}, 32, nil))
	if src.requests != 1 {
		t.Fatal(src.requests)
	}
	copy(b[16*B+1:], "NSR02")
	if e := v.CheckMedium([]int{0}, 32, nil); e == nil || strings.Contains(e.Error(), "runtime error") {
		t.Fatal(e)
	}
	if src.requests != 2 {
		t.Fatal(src.requests)
	}
}
