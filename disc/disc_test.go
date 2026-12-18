package disc

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRound(t *testing.T) {
	for _, format := range []string{"ISO", "UDF"} {
		t.Run(format, func(t *testing.T) {
			dir := t.TempDir()
			v := New(format, "测试光盘")
			data := []byte(strings.Repeat("麒麟测试", 320))
			var b bytes.Buffer
			for i := 0; i < 3; i++ {
				name := fmt.Sprintf("目录%d", i)
				p := filepath.Join(dir, name)
				os.Mkdir(p, 0700)
				for j := 0; j < 42; j++ {
					os.WriteFile(filepath.Join(p, fmt.Sprintf("%02d中文表格.xlsx", j)), data, 0600)
				}
				if _, e := v.Root.Add(p); e != nil {
					t.Fatal(e)
				}
				if i == 2 {
					v.Root.Remove("目录0")
				}
				start := b.Len() / B
				if e := v.Build(&b, start, 65536); e != nil {
					t.Fatal(e)
				}
				var e error
				r := bytes.NewReader(b.Bytes())
				if format == "ISO" {
					v, e = OpenISO(r, start)
				} else {
					v, e = OpenUDF(r, b.Len()/B)
				}
				if e != nil {
					t.Fatal(i, e)
				}
				if i == 2 && v.Root.Find("目录0") != nil {
					t.Fatal("未隐藏")
				}
				for _, d := range v.Root.Kids {
					if len(d.Kids) != 42 {
						t.Fatal("数量不符")
					}
					for _, k := range d.Kids {
						var out bytes.Buffer
						if k.Stream(r, &out) != nil || !bytes.Equal(data, out.Bytes()) {
							t.Fatal(k.Name)
						}
					}
				}
				if os.Getenv("FIXTURE") != "" {
					os.WriteFile(fmt.Sprintf("../lab/%s%d.img", format, i), b.Bytes(), 0600)
				}
			}
		})
	}
}
func TestExternal(t *testing.T) {
	f, e := os.Open("../lab/base.img")
	if e != nil {
		t.Skip()
	}
	defer f.Close()
	v, e := OpenUDF(f, 288)
	if e != nil {
		t.Fatal(e)
	}
	t.Log(v.Label)
}
func TestMaster(t *testing.T) {
	dir := t.TempDir()
	v := New("UDF", "光盘测试")
	for i := 0; i < 60; i++ {
		p := filepath.Join(dir, fmt.Sprintf("中文文件%d.txt", i))
		os.WriteFile(p, []byte("测试数据"), 0600)
		v.Root.Add(p)
	}
	p := filepath.Join(dir, "master.iso")
	if e := v.MasterUDF(p); e != nil {
		t.Fatal(e)
	}
	if os.Getenv("FIXTURE") != "" {
		b, _ := os.ReadFile(p)
		os.WriteFile("../lab/master.iso", b, 0600)
	}
}
func TestSave(t *testing.T) {
	for _, format := range []string{"ISO", "UDF"} {
		dir := t.TempDir()
		v := New(format, "目录")
		p := filepath.Join(dir, strings.Repeat("x", 120)+".txt")
		os.WriteFile(p, []byte("DATA"), 0644)
		for i := 0; i < 3; i++ {
			if _, e := v.Root.Add(p); e != nil {
				t.Fatal(e)
			}
			if i == 2 {
				v.Root.Remove(v.Root.Kids[0].Name)
			}
			path := filepath.Join(dir, fmt.Sprint(i))
			if e := v.Save(path); e != nil {
				t.Fatal(e)
			}
			if v.Save(path) == nil {
				t.Fatal("overwrote user file")
			}
			f, e := os.Open(path)
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			s, _ := f.Stat()
			v, e = Open(f, 0, int(s.Size()/B))
			if e != nil {
				t.Fatal(e)
			}
			for _, k := range v.Root.Kids {
				if len(wide(k.Name)) > 206 || !strings.HasSuffix(k.Name, ".txt") {
					t.Fatal(k.Name)
				}
			}
		}
		if len(v.Root.Kids) != 2 {
			t.Fatal("wrong count")
		}
	}
}
func TestBadVAT(t *testing.T) {
	v := New("UDF", "test")
	var b bytes.Buffer
	if e := v.Build(&b, 0, 600); e != nil {
		t.Fatal(e)
	}
	d := b.Bytes()
	d[len(d)-B+24] ^= 1
	if _, e := OpenUDF(bytes.NewReader(d), len(d)/B); e == nil {
		t.Fatal("corrupt VAT accepted")
	}
}
func TestTraversal(t *testing.T) {
	n := Node{Name: "../x"}
	if n.Export(nil, t.TempDir()) == nil {
		t.Fatal("unsafe path")
	}
}
func TestLongNameRecovery(t *testing.T) {
	n := &Node{Name: "DATA~1.xls", Size: 100, Ext: []Extent{{42, 100}}}
	old := New("ISO", "Old")
	v := New("ISO", "New")
	old.Root.Kids = []*Node{n}
	x := *n
	x.Name = "原始名称.xls"
	v.Root.Kids = []*Node{&x}
	if old.Recover([]*Volume{v}) != 1 || n.Name != x.Name {
		t.Fatal(n)
	}
}
func TestLargeFile(t *testing.T) {
	if os.Getenv("LARGE") == "" {
		t.Skip("set LARGE=1 to stream 5 GiB")
	}
	dir := t.TempDir()
	name := filepath.Join(dir, "大文件.bin")
	f, e := os.Create(name)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(5<<30 + 41); e != nil {
		t.Fatal(e)
	}
	f.Close()
	for _, kind := range []string{"UDF", "ISO"} {
		v := New(kind, "TEST")
		if _, e = v.Root.Add(name); e != nil {
			t.Fatal(e)
		}
		out, e := os.CreateTemp(dir, "large")
		if e != nil {
			t.Fatal(e)
		}
		if e = v.Prepare(out, 0, maxUDFImageBlocks); e != nil {
			t.Fatal(kind, e)
		}
		out.Close()
		os.Remove(out.Name())
	}
}
func TestVATGap(t *testing.T) {
	f, e := os.Open("../lab/base.img")
	if e != nil {
		t.Skip()
	}
	defer f.Close()
	v, e := OpenUDF(f, 288)
	if e != nil {
		t.Fatal(e)
	}
	v.Root.Folder("追加文件夹")
	out, e := os.CreateTemp(t.TempDir(), "append")
	if e != nil {
		t.Fatal(e)
	}
	defer out.Close()
	if e = v.Prepare(out, 2336, 65536); e != nil {
		t.Fatal(e)
	}
}
func TestNameCollisions(t *testing.T) {
	d := &Node{Dir: true}
	a := strings.Repeat("测", 100) + ".xlsx"
	for i := 0; i < 20; i++ {
		s := SafeName(d, a)
		if len(s) > 255 || len(wide(s)) > 206 || !strings.HasSuffix(s, ".xlsx") || d.Find(s) != nil {
			t.Fatal(s)
		}
		d.Kids = append(d.Kids, &Node{Name: s})
	}
}
func TestMultiSessionGap(t *testing.T) {
	for _, kind := range []string{"ISO", "UDF"} {
		dir := t.TempDir()
		p := filepath.Join(dir, "数据.txt")
		os.WriteFile(p, []byte("data"), 0600)
		q := New(kind, "TEST")
		q.Root.Add(p)
		var b bytes.Buffer
		if e := q.Build(&b, 0, 65536); e != nil {
			t.Fatal(e)
		}
		end := b.Len() / B
		v, e := Open(bytes.NewReader(b.Bytes()), 0, end)
		if e != nil {
			t.Fatal(e)
		}
		v.Root.Add(p)
		b.Write(make([]byte, 2048*B))
		start := b.Len() / B
		if e = v.Build(&b, start, 65536); e != nil {
			t.Fatal(e)
		}
		r := bytes.NewReader(b.Bytes())
		after, e := Open(r, start, b.Len()/B)
		if e != nil || len(after.Root.Kids) != 2 {
			t.Fatal(e)
		}
		for _, k := range after.Root.Kids {
			var out bytes.Buffer
			if k.Stream(r, &out) != nil || out.String() != "data" {
				t.Fatal(k.Name)
			}
		}
		if os.Getenv("FIXTURE") != "" {
			os.WriteFile("../lab/gap"+kind+".iso", b.Bytes(), 0600)
		}
	}
}
