// Package disc builds append-only ISO9660 and UDF sessions in 2048-byte sectors.
package disc

import (
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
)

const B = 2048

var le = binary.LittleEndian
var be = binary.BigEndian

func u(b []byte, i int) int { return int(le.Uint32(b[i:])) }
func h(b []byte, i int) int { return int(le.Uint16(b[i:])) }
func w(b []byte, i, n int)  { le.PutUint32(b[i:], uint32(n)) }
func s(b []byte, i, n int)  { le.PutUint16(b[i:], uint16(n)) }
func wide(a string) []byte {
	var b []byte
	for _, c := range utf16.Encode([]rune(a)) {
		b = append(b, byte(c>>8), byte(c))
	}
	return b
}
func text(b []byte) string {
	var a []uint16
	for len(b) >= 2 {
		a = append(a, be.Uint16(b))
		b = b[2:]
	}
	return string(utf16.Decode(a))
}
func need(ok bool, msg string) {
	if !ok {
		panic(fmt.Errorf("%s", msg))
	}
}
func check(e error) {
	if e != nil {
		panic(e)
	}
}
func caught(e *error) {
	if x := recover(); x != nil {
		*e = fmt.Errorf("%v", x)
	}
}
func blocks(n int) int { return (n + B - 1) / B }
func read(r io.ReaderAt, lba, n int) []byte {
	need(n >= 0 && n <= 32<<20 && lba >= 0 && lba < 1<<31, "目录或扇区越界")
	b := make([]byte, n)
	_, e := r.ReadAt(b, int64(lba)*B)
	check(e)
	return b
}

type Extent struct{ LBA, Size int }
type Node struct {
	repack       bool
	NewDir       bool
	Other        bool
	Mounted      bool
	Original     *Node
	Name, Source string
	Dir          bool
	Size         int
	Time         time.Time
	Ext          []Extent
	Inline       []byte
	Kids         []*Node
	parent       *Node
	id           int
	digest       []byte
}
type Volume struct {
	historyTrack, historyEnd int
	historyFormat            string
	Mixed                    bool
	Partial                  bool
	Root                     *Node
	Label, Format            string
	Start, End               int
	R                        io.ReaderAt
	v                        *vat
}

func New(format, label string) *Volume {
	return &Volume{Root: &Node{Dir: true}, Format: format, Label: label}
}
func (n *Node) Find(name string) *Node {
	for _, k := range n.Kids {
		if strings.EqualFold(name, k.Name) {
			return k
		}
	}
	return nil
}
func (n *Node) Remove(name string) bool {
	for i, k := range n.Kids {
		if name == k.Name {
			n.Kids = append(n.Kids[:i], n.Kids[i+1:]...)
			return true
		}
	}
	return false
}
func valid(a string) bool {
	if a == "" || strings.TrimRight(a, " .") != a || strings.ContainsAny(a, "/\\:*?\"<>|\x00") || strings.IndexFunc(a, func(r rune) bool { return r < 32 }) >= 0 {
		return false
	}
	q := strings.ToUpper(strings.Split(a, ".")[0])
	switch q {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}
	return !(len(q) == 4 && (q[:3] == "COM" || q[:3] == "LPT") && q[3] >= '0' && q[3] <= '9')
}
func shorten(a string) string {
	for len(a) > 255 || len(wide(a)) > 206 {
		ext := filepath.Ext(a)
		if len(ext) > 40 || ext == a {
			ext = ""
		}
		r := []rune(strings.TrimSuffix(a, ext))
		a = string(r[:len(r)-1]) + ext
	}
	return strings.TrimRight(a, " .")
}
func SafeName(parent *Node, a string) string {
	need(valid(a), "不兼容 Windows 的名称："+a)
	b := shorten(a)
	for i := 2; parent.Find(b) != nil; i++ {
		ext := filepath.Ext(b)
		if len(ext) > 40 {
			ext = ""
		}
		suffix := fmt.Sprintf(" (%d)", i) + ext
		base := []rune(strings.TrimSuffix(a, ext))
		for len(wide(string(base)+suffix)) > 206 || len(string(base)+suffix) > 255 {
			base = base[:len(base)-1]
		}
		b = string(base) + suffix
	}
	return b
}
func (n *Node) Add(path string) (out *Node, err error) {
	defer caught(&err)
	fi, e := os.Lstat(path)
	check(e)
	need(fi.IsDir() || fi.Mode().IsRegular(), "不支持链接或特殊文件："+path)
	k := &Node{Name: SafeName(n, fi.Name()), Time: fi.ModTime(), Dir: fi.IsDir(), Source: path, Size: int(fi.Size())}
	if k.Dir {
		k.Size = 0
		ls, e := os.ReadDir(path)
		check(e)
		for _, x := range ls {
			_, e = k.Add(filepath.Join(path, x.Name()))
			check(e)
		}
	}
	n.Kids = append(n.Kids, k)
	return k, nil
}
func (n *Node) Walk(fn func(*Node)) {
	fn(n)
	for _, k := range n.Kids {
		k.Walk(fn)
	}
}
func (n *Node) link() {
	n.parent = n
	n.Walk(func(d *Node) {
		sort.Slice(d.Kids, func(i, j int) bool { return d.Kids[i].Name < d.Kids[j].Name })
		for _, k := range d.Kids {
			k.parent = d
		}
	})
}
func (n *Node) Stream(r io.ReaderAt, out io.Writer) error {
	if n.Source != "" {
		f, e := os.Open(n.Source)
		if e != nil {
			return e
		}
		defer f.Close()
		_, e = io.CopyN(out, f, int64(n.Size))
		return e
	}
	if n.Inline != nil {
		_, e := out.Write(n.Inline)
		return e
	}
	total := 0
	for _, x := range n.Ext {
		_, e := io.CopyN(out, io.NewSectionReader(r, int64(x.LBA)*B, int64(x.Size)), int64(x.Size))
		if e != nil {
			return e
		}
		total += x.Size
	}
	if total != n.Size {
		return io.ErrUnexpectedEOF
	}
	return nil
}
func (n *Node) Export(r io.ReaderAt, dst string) (err error) {
	defer caught(&err)
	need(valid(n.Name), "不安全的导出路径："+n.Name)
	p := filepath.Join(dst, n.Name)
	if n.Dir {
		check(os.Mkdir(p, 0755))
		for _, k := range n.Kids {
			check(k.Export(r, p))
		}
	} else {
		f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		check(e)
		e = n.Stream(r, f)
		ce := f.Close()
		if e != nil || ce != nil {
			os.Remove(p)
		}
		check(e)
		check(ce)
	}
	return
}

type writer struct {
	out io.Writer
	pos int
}

func (a *writer) put(b []byte) int {
	p := a.pos
	_, e := a.out.Write(b)
	check(e)
	a.pad(len(b))
	a.pos += blocks(len(b))
	return p
}
func (a *writer) pad(n int) {
	if n%B != 0 {
		_, e := a.out.Write(make([]byte, B-n%B))
		check(e)
	}
}
func (a *writer) files(v *Volume) {
	v.Root.Walk(func(n *Node) {
		if n.Dir || n.Source == "" && n.Inline == nil && !n.repack {
			return
		}
		hash := md5.New()
		dest := io.MultiWriter(a.out, hash)
		if n.Source != "" {
			f, e := os.Open(n.Source)
			check(e)
			defer f.Close()
			info, e := f.Stat()
			check(e)
			need(info.Mode().IsRegular() && info.Size() == int64(n.Size) && info.ModTime().Equal(n.Time), "源文件已变化："+n.Name)
			_, e = io.CopyN(dest, f, int64(n.Size))
			check(e)
		} else {
			check(n.Stream(v.R, dest))
		}
		n.digest = hash.Sum(nil)
		a.pad(n.Size)
		n.Ext = nil
		for left := n.Size; left > 0; {
			l := left
			if l > 0x3ffff800 {
				l = 0x3ffff800
			}
			n.Ext = append(n.Ext, Extent{a.pos, l})
			a.pos += blocks(l)
			left -= l
		}
	})
}
func (v *Volume) Build(out io.Writer, start, capacity int) (err error) {
	defer caught(&err)
	need(start >= v.End && (start%16 == 0 || v.Format == "ISO"), "写入位置不安全")
	check(v.ValidateLabel())
	v.Root.link()
	a := &writer{out, start}
	if v.Format == "ISO" {
		a.iso(v)
	} else {
		need(v.Format == "UDF", "不支持此格式")
		if v.MasteredSession() {
			a.addMastered(v, capacity)
		} else {
			a.udf(v, capacity)
		}
	}
	need(a.pos <= capacity, "光盘空间不足")
	return
}

func (v *Volume) ValidateLabel() error {
	if v.Label == "" || len(wide(v.Label)) > 32 || len(v.Label) > 32 || v.Format == "UDF" && len(wide(v.Label)) > 30 || strings.ContainsAny(v.Label, "\x00\r\n") {
		return fmt.Errorf("卷标需为 1 到 16 个 UTF-16 单元，最多 32 字节。UDF 最多 15 个 UTF-16 单元。")
	}
	return nil
}
