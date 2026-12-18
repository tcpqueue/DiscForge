package disc

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMasteredSessions(t *testing.T) {
	v := New("UDF", "DiscForge")
	m := &mastered102{next: 16}
	copy(m.setID[:], cs("0123456789abcdefDiscForge"))
	m.setID[127] = 26
	v.v = &vat{revision: 0x102, plain: true, base: 288, identity: map[*Node]int{v.Root: 0}, master: m}
	var all bytes.Buffer
	dir := t.TempDir()
	starts := []int{0, 2816, 7040}
	for i, st := range starts {
		file := filepath.Join(dir, fmt.Sprintf("test%d.txt", i))
		if err := os.WriteFile(file, []byte(fmt.Sprintf("sample%d", i)), 0600); err != nil {
			t.Fatal(err)
		}
		when := sampleModified.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(file, when, when); err != nil {
			t.Fatal(err)
		}
		if _, e := v.Root.Add(file); e != nil {
			t.Fatal(e)
		}
		if i == 2 {
			if err := v.Root.Folder("文件夹"); err != nil {
				t.Fatal(err)
			}
			for k := 0; k < 65; k++ {
				if _, e := v.Root.Find("文件夹").Add(file); e != nil {
					t.Fatal(e)
				}
			}
		}
		all.Write(make([]byte, st*B-all.Len()))
		f, e := os.CreateTemp(dir, "img")
		if e != nil {
			t.Fatal(e)
		}
		if e = v.Prepare(f, st, 65536); e != nil {
			t.Fatal("stage", i, e)
		}
		f.Close()
		b, e := os.ReadFile(f.Name())
		if e != nil {
			t.Fatal(e)
		}
		all.Write(b)
		r := bytes.NewReader(all.Bytes())
		v, e = ReadSessions(r, starts[:i+1], all.Len()/B, nil)
		if e != nil || v.Start != st || !v.MasteredSession() || !v.Writable() {
			t.Fatal("read", i, e)
		}
		for j := 0; j <= i; j++ {
			var buf bytes.Buffer
			n := v.Root.Find(fmt.Sprintf("test%d.txt", j))
			if n == nil || !n.Time.Equal(sampleModified.Add(time.Duration(j)*time.Hour)) || n.Stream(r, &buf) != nil || buf.String() != fmt.Sprintf("sample%d", j) {
				t.Fatal(i, j)
			}
		}
		if path := os.Getenv("DF_SAMPLE_DIR"); path != "" {
			if err := os.WriteFile(filepath.Join(path, fmt.Sprintf("multi%d.iso", i)), all.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	b := all.Bytes()
	b[len(b)-B+4] ^= 1
	x, e := ReadSessions(bytes.NewReader(b), starts, len(b)/B, nil)
	if e != nil || x.Writable() {
		t.Fatal("bad trailer", e)
	}
	b[(starts[2]+256)*B+4] ^= 1
	if _, err := ReadSessions(bytes.NewReader(b), starts, len(b)/B, nil); err == nil {
		t.Fatal("corrupt last session fell back to stale view")
	}
}

func TestMasteredEditsAndRefusals(t *testing.T) {
	base := New("UDF", "映刻")
	base.v = &vat{revision: 0x102, plain: true, base: 288, identity: map[*Node]int{base.Root: 0}, master: &mastered102{next: 16}}
	tmp := t.TempDir()
	file := func(name, body string) string {
		p := filepath.Join(tmp, name)
		if e := os.WriteFile(p, []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	if e := base.Root.Stage([]string{file("替换.txt", "old"), file("隐藏.txt", "hidden"), file("保留.txt", "keep")}); e != nil {
		t.Fatal(e)
	}
	var buf bytes.Buffer
	if e := base.Build(&buf, 0, 65536); e != nil {
		t.Fatal(e)
	}
	end := buf.Len() / B
	open := func(raw []byte) *Volume {
		v, e := ReadProject(bytes.NewReader(raw), []int{0}, end, nil)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	v := open(buf.Bytes())
	if !v.MasteredSession() || v.CheckMedium([]int{0}, end, nil) != nil {
		t.Fatal("project not writable")
	}
	if !v.Root.Remove("隐藏.txt") {
		t.Fatal("missing old entry")
	}
	if e := v.Root.Stage([]string{file("替换.txt", "replacement"), file("空.txt", "")}); e != nil {
		t.Fatal(e)
	}
	start := end + 2048
	for _, tt := range []struct {
		name     string
		pos, cap int
	}{{"short", start, start + 600}, {"overlap", end - 16, 65536}, {"unaligned", start + 3, 65536}} {
		t.Run(tt.name, func(t *testing.T) {
			var track bytes.Buffer
			if v.Clone().Build(&track, tt.pos, tt.cap) == nil {
				t.Fatal("unsafe destination")
			}
		})
	}
	f, e := os.CreateTemp(tmp, "session")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if e = v.Prepare(f, start, 65536); e != nil {
		t.Fatal(e)
	}
	info, e := f.Stat()
	if e != nil {
		t.Fatal(e)
	}
	q, e := ReadProject(joined{v.R, f, int64(start) * B}, []int{0, start}, start+int(info.Size()/B), nil)
	if e != nil || !q.MasteredSession() || q.Root.Find("隐藏.txt") != nil {
		t.Fatal(e)
	}
	for name, want := range map[string]string{"保留.txt": "keep", "替换.txt": "replacement", "空.txt": ""} {
		var got bytes.Buffer
		n := q.Root.Find(name)
		if n == nil || n.Stream(q.R, &got) != nil || got.String() != want {
			t.Fatal("file mismatch", name)
		}
	}
	for _, tt := range []struct {
		name    string
		at, off int
		value   byte
	}{{"hard-protected-FSD", 288, 442, 1}, {"open-integrity", 64, 28, 0}, {"file-count", 64, 120, 15}, {"reserve-diverges", end - 280, 24, 42}, {"invalid-end", end - 1, 20, 44}} {
		t.Run(tt.name, func(t *testing.T) {
			raw := append([]byte{}, buf.Bytes()...)
			b := raw[tt.at*B:]
			b[tt.off] = tt.value
			tag102(b[:16+h(b, 10)], h(b, 0), u(b, 12))
			if open(raw).Writable() {
				t.Fatal("unsafe metadata accepted")
			}
		})
	}
}
