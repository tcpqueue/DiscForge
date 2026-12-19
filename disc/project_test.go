package disc

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPortableDraft(t *testing.T) {
	for _, rev := range []int{0, 0x102, 0x150, 0x200, 0x201, 0x250, 0x260} {
		dir := t.TempDir()
		path := filepath.Join(dir, "项目.dfproj")
		v := New("ISO", "TEST")
		if rev != 0 {
			interopOK(t, v.SetUDFRevision(rev))
		}
		src := filepath.Join(dir, "示例")
		interopOK(t, os.Mkdir(src, 0700))
		file := filepath.Join(src, "原文.bin")
		data := []byte("draft")
		interopOK(t, os.WriteFile(file, data, 0600))
		_, e := v.Root.Add(src)
		interopOK(t, e)
		interopOK(t, v.SaveProject(path))
		interopOK(t, os.Remove(file))
		q, e := LoadProject(nil, path, nil)
		interopOK(t, e)
		if q.R != nil || q.End != 0 || q.UDFRevision() != rev || !q.Root.Pending() {
			t.Fatal(q)
		}
		out := new(bytes.Buffer)
		interopOK(t, q.Root.Kids[0].Kids[0].Stream(nil, out))
		if !bytes.Equal(data, out.Bytes()) {
			t.Fatal(out)
		}
		interopOK(t, q.Save(filepath.Join(dir, "draft.iso")))
		if _, _, e := New("ISO", "X").WithPending(q); e != nil {
			t.Fatal(e)
		}
		ctx, stop := context.WithCancel(context.Background())
		stop()
		if _, e := LoadProject(ctx, path, nil); !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
		raw, e := os.ReadFile(path)
		interopOK(t, e)
		if bytes.Contains(raw, []byte(dir)) {
			t.Fatal("private path")
		}
		for _, pos := range []int{0, 8, len(raw) - 1} {
			raw[pos] ^= 1
			interopOK(t, os.WriteFile(path, raw, 0600))
			raw[pos] ^= 1
			if _, e := LoadProject(nil, path, nil); e == nil {
				t.Fatal(pos)
			}
		}
	}
}
