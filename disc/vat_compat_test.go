package disc

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Check the image with both possible end addresses. A reader that sees one
// sector less must see the current generation, including an external VAT.
func TestVATClosingCopies(t *testing.T) {
	var image bytes.Buffer
	v := New("UDF", "追加测试")
	for pass, count := range []int{1, 425} {
		for i := len(v.Root.Kids); i < count; i++ {
			if err := v.Root.Folder(fmt.Sprintf("目录%03d", i)); err != nil {
				t.Fatal(err)
			}
		}
		start := image.Len() / B
		if err := v.Build(&image, start, 65536); err != nil {
			t.Fatal(err)
		}
		data := image.Bytes()
		n := len(data)/B - 1
		sector := func(i int) []byte { return data[i*B : (i+1)*B] }
		a := sector(n - 256)
		if (n+1)%16 != 0 || !good(a) || h(a, 0) != 2 || u(a, 12) != n-256 || !bytes.Equal(a[16:512], sector(256)[16:512]) {
			t.Fatal("invalid closing anchor")
		}
		last := sector(n)
		if (h(last, 34)&7 == 3) != (pass == 0) {
			t.Fatal("expected inline VAT followed by external VAT")
		}
		for _, end := range []int{n, n + 1} {
			q, err := OpenUDF(bytes.NewReader(data[:end*B]), end)
			if err != nil {
				t.Fatal(pass, end, err)
			}
			entry := sector(end - 1)
			if !good(entry) || h(entry, 0) != 266 || entry[27] != 248 || u(entry, 12) != end-1-q.v.base || !bytes.Equal(last[16:], entry[16:]) {
				t.Fatal("invalid VAT ICB", pass, end)
			}
			prev := 0xffffffff
			if start != 0 {
				prev = start - 1 - q.v.base
			}
			if u(q.v.header, 132) != prev || q.Label != v.Label || len(q.Root.Kids) != count || q.Root.Find(fmt.Sprintf("目录%03d", count-1)) == nil {
				t.Fatal("wrong VAT generation", pass, end)
			}
			if end == n+1 {
				v = q
			}
		}
	}
}

func TestVATClosingCapacity(t *testing.T) {
	v := New("UDF", "capacity")
	var image bytes.Buffer
	if err := v.Clone().Build(&image, 0, 65536); err != nil {
		t.Fatal(err)
	}
	end := image.Len() / B
	if err := v.Clone().Build(io.Discard, 0, end-1); err == nil {
		t.Fatal("missing closing space")
	}
	if err := v.Clone().Build(io.Discard, 0, end); err != nil {
		t.Fatal(err)
	}
}

func TestVATLegacyResave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "原文件.txt")
	const contents = "legacy"
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	v := New("UDF", "旧镜像")
	if err := v.Root.Stage([]string{path}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := v.Build(&out, 0, 65536); err != nil {
		t.Fatal(err)
	}
	// Recreate the original single-ICB layout, with no closing anchor.
	legacy := make([]byte, 320*B)
	copy(legacy, out.Bytes()[:(out.Len()/B-257)*B])
	copy(legacy[319*B:], relocatedTag(out.Bytes()[out.Len()-B:], 319-272))
	old, err := OpenUDF(bytes.NewReader(legacy), 320)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "upgraded.iso")
	if err = old.Save(dst); err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(image, legacy) {
		t.Fatal("old session changed")
	}
	for _, end := range []int{len(image)/B - 1, len(image) / B} {
		q, err := OpenUDF(bytes.NewReader(image[:end*B]), end)
		if err != nil {
			t.Fatal(err)
		}
		file := q.Root.Find("原文件.txt")
		var got bytes.Buffer
		if file == nil || file.Stream(q.R, &got) != nil || got.String() != contents || u(q.v.header, 132) != 319-q.v.base {
			t.Fatal("legacy data or history lost")
		}
	}
}
