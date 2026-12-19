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

func TestArchiveVerification(t *testing.T) {
	v := New("ISO", "x")
	a := &Node{Name: "中文 文件", Inline: []byte("abc"), Size: 3}
	v.Root.Kids = []*Node{{Name: "folder", Dir: true, Kids: []*Node{a}}}
	path := filepath.Join(t.TempDir(), "SHA256SUMS")
	_, e := v.SaveManifest(path)
	interopOK(t, e)
	_, e = v.CheckManifest(path)
	interopOK(t, e)
	raw, e := os.ReadFile(path)
	interopOK(t, e)
	if !strings.HasPrefix(string(raw), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  folder/") {
		t.Fatal(string(raw))
	}
	a.Inline[0] = 'z'
	if _, e = v.CheckManifest(path); e == nil {
		t.Fatal("digest mismatch")
	}
	a.Inline[0] = 'a'
	for _, bad := range []string{"", string(raw) + string(raw), string(raw[:66]) + "../secret\n"} {
		interopOK(t, os.WriteFile(path, []byte(bad), 0600))
		if _, e = v.CheckManifest(path); e == nil {
			t.Fatal("invalid manifest")
		}
	}
	const n = 600 * B
	data := make([]byte, n)
	x := bytes.NewReader(data)
	y := bytes.NewReader(make([]byte, n))
	interopOK(t, CompareSectors(nil, x, n, y, n, nil))
	data[599*B+15] = 1
	if e = CompareSectors(nil, x, n, y, n, nil); e == nil || !strings.Contains(e.Error(), "599") {
		t.Fatal(e)
	}
	ctx, c := context.WithCancel(context.Background())
	c()
	if !errors.Is(CompareSectors(ctx, x, n, y, n, nil), context.Canceled) {
		t.Fatal("cancel")
	}
	if CompareSectors(nil, x, n, y, n-1, nil) == nil {
		t.Fatal("different sizes")
	}
}
