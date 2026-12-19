package disc

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestRevisionRoundTrip(t *testing.T) {
	for _, rev := range []int{0x102, 0x150, 0x200, 0x201, 0x250, 0x260} {
		t.Run(RevisionName(rev), func(t *testing.T) {
			dir := t.TempDir()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			write := func(name, body string) string {
				p := filepath.Join(dir, name)
				must(os.WriteFile(p, []byte(body), 0600))
				must(os.Chtimes(p, sampleModified, sampleModified))
				return p
			}
			v := New("ISO", "映刻")
			must(v.SetUDFRevision(rev))
			must(v.Root.Stage([]string{write("保留.txt", "keep"), write("隐藏.txt", "hide")}))
			must(v.Root.Folder("目录"))
			// Force a multi-sector directory along with an empty file.
			p := write("empty", "")
			for i := 0; i < 88; i++ {
				n, e := v.Root.Find("目录").Add(p)
				must(e)
				n.Name = fmt.Sprintf("示例-%03d.txt", i)
			}
			sample := func(what string, raw []byte) {
				if dst := os.Getenv("DF_REV_SAMPLES"); dst != "" {
					must(os.WriteFile(filepath.Join(dst, fmt.Sprintf("r%x-%s.iso", rev, what)), raw, 0600))
				}
			}
			open := func(raw []byte, starts []int) *Volume {
				q, e := ReadProject(bytes.NewReader(raw), starts, len(raw)/B, nil)
				must(e)
				if q.UDFRevision() != rev || q.Label != "映刻" || q.Root.Find("目录").Find("示例-087.txt") == nil {
					t.Fatal("revision, label or directory mismatch")
				}
				n := q.Root.Find("保留.txt")
				var got bytes.Buffer
				if n == nil || n.Stream(q.R, &got) != nil || got.String() != "keep" || !n.Time.Equal(sampleModified) {
					t.Fatal("lost source")
				}
				if q.SetUDFRevision(0x201) == nil {
					t.Fatal("revision changed on existing disc")
				}
				return q
			}
			first := filepath.Join(dir, "first.iso")
			must(v.Save(first))
			raw, e := os.ReadFile(first)
			must(e)
			sample("new", raw)
			q := open(raw, []int{0})
			if !q.Writable() || q.MasteredSession() != (rev < 0x200) {
				t.Fatalf("wrong first layout %s", q.FormatName())
			}
			if !q.Root.Remove("隐藏.txt") {
				t.Fatal("hide failed")
			}
			must(q.Root.Stage([]string{write("新增.txt", "added")}))
			next := len(raw)/B + 128
			f, e := os.CreateTemp(dir, "session")
			must(e)
			must(q.Prepare(f, next, 2295104))
			must(f.Close())
			out, e := os.ReadFile(f.Name())
			must(e)
			all := append(append(append([]byte{}, raw...), make([]byte, 128*B)...), out...)
			updated := open(all, []int{0, next})
			if updated.Root.Find("新增.txt") == nil || updated.Root.Find("隐藏.txt") != nil || !updated.Writable() {
				t.Fatal("wrong second session")
			}
			sample("append", all)
			name := filepath.Join(dir, "readonly.iso")
			must(updated.MasterUDF(name))
			final, e := os.ReadFile(name)
			must(e)
			z, e := OpenUDF(bytes.NewReader(final), len(final)/B)
			must(e)
			if z.UDFRevision() != rev || z.Writable() || z.Root.Find("新增.txt") == nil || z.Root.Find("隐藏.txt") != nil || z.v.metadata != (rev >= 0x250) {
				t.Fatal("wrong mastered layout")
			}
			for name, want := range map[string]string{"保留.txt": "keep", "新增.txt": "added"} {
				var got bytes.Buffer
				must(z.Root.Find(name).Stream(z.R, &got))
				if got.String() != want {
					t.Fatalf("mastered data mismatch for %s: %q", name, got.Bytes())
				}
			}
			sample("master", final)
			if rev >= 0x250 {
				b := final[97*B:][:510]
				a, c := u(b, 486), u(b, 490)
				primary, mirror := final[(272+a)*B:], final[(272+c)*B:]
				length := u(primary, 216)
				p1, p2 := (272+u(primary, 220))*B, (272+u(mirror, 220))*B
				if primary[27] != 250 || mirror[27] != 251 || p1 == p2 || length == 0 || !bytes.Equal(final[p1:p1+length], final[p2:p2+length]) {
					t.Fatal("metadata mirror")
				}
				for _, offset := range []int{486, 498, 502} {
					x := append([]byte{}, final...)
					l := x[97*B:][:510]
					w(l, offset, 0xffffffff)
					tag(l, 6, 97)
					q, err := OpenUDF(bytes.NewReader(x), len(x)/B)
					if offset == 486 {
						if err != nil || !q.Recovered() || q.Writable() {
							t.Fatalf("metadata mirror: %v", err)
						}
					} else if err == nil {
						t.Fatalf("bad map accepted %d", offset)
					}
				}
			}
		})
	}
}
func TestRejectRevision(t *testing.T) {
	v := New("ISO", "test")
	if v.SetUDFRevision(0x203) == nil || v.Format != "ISO" {
		t.Fatal("unknown revision")
	}
}

// Set DF_UDF_REFERENCES to a directory of blank mkudffs DVD-R images.
// Each reference is read as a file and remains unmodified.
func TestReferenceRevisions(t *testing.T) {
	ref := os.Getenv("DF_UDF_REFERENCES")

	for _, rev := range []int{0x150, 0x200, 0x201, 0x250, 0x260} {
		t.Run(RevisionName(rev), func(t *testing.T) {
			must := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			name := fmt.Sprintf("ref%x.%02x.img", rev>>8, rev&255)
			var b []byte
			var e error
			if ref == "" {
				compressed, err := os.Open(filepath.Join("testdata", name+".gz"))
				must(err)
				defer compressed.Close()
				r, err := gzip.NewReader(compressed)
				must(err)
				b, e = io.ReadAll(io.LimitReader(r, 288*B+1))
				must(e)
				must(r.Close())
				if len(b) != 288*B {
					t.Fatal("unexpected reference size")
				}
			} else {
				b, e = os.ReadFile(filepath.Join(ref, name))
				must(e)
			}
			dir := t.TempDir()
			for round := 0; round <= 2; round++ {
				v, e := OpenUDF(bytes.NewReader(b), len(b)/B)
				must(e)
				if !v.Writable() || v.UDFRevision() != rev || !v.HasVAT() {
					t.Fatalf("unexpected source revision or protected VAT (%d): %s", round, v.FormatName())
				}
				for j := 0; j < round; j++ {
					n := v.Root.Find(fmt.Sprintf("文件%d.txt", j))
					var got bytes.Buffer
					if n == nil || n.Stream(v.R, &got) != nil || got.String() != "test" {
						t.Fatal("VAT content mismatch")
					}
				}
				if round == 2 {
					if v.Label != "测试光盘" || len(v.Root.Kids) != 472 {
						t.Fatal("wrong VAT or label", v.Label, len(v.Root.Kids))
					}
					if dst := os.Getenv("DF_REV_SAMPLES"); dst != "" {
						must(os.WriteFile(filepath.Join(dst, fmt.Sprintf("vat%x.iso", rev)), b, 0600))
					}
					break
				}
				v.Label = "测试光盘"
				p := filepath.Join(dir, fmt.Sprintf("文件%d.txt", round))
				must(os.WriteFile(p, []byte("test"), 0600))
				must(v.Root.Stage([]string{p}))
				if round == 1 {
					for i := 0; i < 470; i++ {
						must(v.Root.Folder(fmt.Sprintf("文件夹%03d", i)))
					}
				}
				path := filepath.Join(dir, fmt.Sprintf("appended%d.iso", round))
				must(v.Save(path))
				out, e := os.ReadFile(path)
				must(e)
				if !bytes.HasPrefix(out, b) {
					t.Fatal("overwrote source session")
				}
				b = out
			}
		})
	}
}
