// Package disc builds append-only ISO9660 and UDF sessions in 2048-byte sectors.
package disc

import (
	"context"
	"crypto/sha256"
	"discforge/internal/transfer"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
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
		panic(invalidData(msg))
	}
}
func check(e error) {
	if e != nil {
		panic(e)
	}
}
func caught(e *error) {
	if x := recover(); x != nil {
		switch cause := x.(type) {
		case runtime.Error:
			*e = fmt.Errorf("处理镜像或目录时发生内部错误，操作已停止")
		case error:
			*e = cause
		default:
			*e = fmt.Errorf("%v", x)
		}
	}
}
func blocks(n int) int { return int((int64(n) + B - 1) / B) }
func read(r io.ReaderAt, lba, n int) []byte {
	need(n >= 0 && n <= 32<<20 && lba >= 0 && int64(lba) < 1<<31, "目录或扇区越界")
	b := make([]byte, n)
	got, e := r.ReadAt(b, int64(lba)*B)
	check(e)
	need(got == n, "返回的扇区数据不完整")
	return b
}

type Extent struct{ LBA, Size int }
type Node struct {
	copyReader   io.ReaderAt // source extents when staging a second drive into an existing disc
	repack       bool
	draft        *draftPart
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
	sourceInfo   os.FileInfo
}
type Volume struct {
	payload                  func(start, blocks int)
	joliet, rockRidge        bool
	checkSource              func() error
	bridge                   bool
	bridgeKey                [32]byte
	detached                 bool            // private repack plan, all visible files get new extents
	Context                  context.Context // nil when the caller has no cancellation scope
	trackBlock               int             // set only on a private recording clone
	random                   *RandomUDF
	Progress                 Progress
	historyTrack, historyEnd int
	historyFormat            string
	newRevision              int
	Mixed                    bool
	Partial                  bool
	Root                     *Node
	Label, Format            string
	Start, End               int
	R                        io.ReaderAt
	v                        *vat
}

func New(format, label string) *Volume {
	return &Volume{Root: &Node{Dir: true, Time: time.Now()}, Format: format, Label: label}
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
	if !utf8.ValidString(a) || a == "" || strings.TrimRight(a, " .") != a || strings.ContainsAny(a, "/\\:*?\"<>|\x00") || strings.IndexFunc(a, func(r rune) bool { return r < 32 }) >= 0 {
		return false
	}
	base, _, _ := strings.Cut(a, ".")
	q := strings.ToUpper(strings.TrimRight(base, " "))
	switch q {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "COM¹", "COM²", "COM³", "LPT¹", "LPT²", "LPT³":
		return false
	}
	return !(len(q) == 4 && (q[:3] == "COM" || q[:3] == "LPT") && q[3] >= '0' && q[3] <= '9')
}

const maxJolietBytes = 206

// ISO readers strip one version suffix from files. A literal suffix
// needs a second one on the disc. Directories are never versioned.
func escapeVersion(a string, dir bool) bool {
	return !dir && strings.HasSuffix(a, ";1")
}
func jolietBytes(a string, dir bool) int {
	n := len(wide(a))
	if escapeVersion(a, dir) {
		n += 4
	}
	return n
}

// Keep the original extension and reserve the collision suffix before truncating.
func fitName(a, suffix string, dir bool) string {
	ext := filepath.Ext(a)
	if len(ext) > 40 || ext == a {
		ext = ""
	}
	if ext == "" && len(a) > 2 && escapeVersion(a, dir) {
		ext = ";1"
	}
	tail := suffix + ext
	size, units := len(tail), jolietBytes(tail, dir)
	var stem strings.Builder
	for _, r := range strings.TrimSuffix(a, ext) {
		size += utf8.RuneLen(r)
		units += 2
		if r > 0xffff {
			units += 2
		}
		if size > 255 || units > maxJolietBytes {
			break
		}
		stem.WriteRune(r)
	}
	base := stem.String()
	if suffix == "" && ext == "" {
		base = strings.TrimRight(base, " .")
		// Truncation itself may expose an embedded version suffix.
		if escapeVersion(base, dir) && jolietBytes(base, dir) > maxJolietBytes {
			return fitName(base, "", dir)
		}
	}
	if base == "" || !valid(base+tail) {
		base = "_"
	}
	return base + tail
}
func shorten(a string) string                { return fitName(a, "", false) }
func SafeName(parent *Node, a string) string { return safeName(parent, a, false) }
func safeName(parent *Node, a string, dir bool) string {
	need(valid(a), "不兼容 Windows 的名称："+a)
	b := fitName(a, "", dir)
	for i := 2; parent.Find(b) != nil; i++ {
		b = fitName(a, fmt.Sprintf(" (%d)", i), dir)
	}
	return b
}
func (n *Node) Add(path string) (out *Node, err error) {
	return n.AddContext(nil, path)
}
func (n *Node) AddContext(ctx context.Context, path string) (out *Node, err error) {
	if e := transfer.Err(ctx); e != nil {
		return nil, e
	}
	defer caught(&err)
	fi, e := os.Lstat(path)
	check(e)
	need(fi.IsDir() || fi.Mode().IsRegular(), "不支持链接或特殊文件："+path)
	if runtime.GOOS == "windows" && !fi.IsDir() {
		// Windows Lstat may defer file-ID lookup until the first SameFile call.
		// Snapshot the identity while staging, before a path can be replaced.
		f, err := os.Open(path)
		check(err)
		actual, err := f.Stat()
		closeErr := f.Close()
		check(err)
		check(closeErr)
		need(actual.Mode().IsRegular() && os.SameFile(fi, actual) && actual.Size() == fi.Size() && actual.ModTime().Equal(fi.ModTime()), "添加时源文件发生变化："+path)
		fi = actual
	}
	k := &Node{sourceInfo: fi, Name: safeName(n, fi.Name(), fi.IsDir()), Time: fi.ModTime(), Dir: fi.IsDir(), Source: path, Size: int(fi.Size())}
	if k.Dir {
		k.Size = 0
		ls, e := os.ReadDir(path)
		check(e)
		for _, x := range ls {
			_, e = k.AddContext(ctx, filepath.Join(path, x.Name()))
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

// Check both the path and the open handle. A pending file may have been
// replaced by a link or by a different file with the same size and time.
func (n *Node) openSource() (*os.File, error) {
	info, err := os.Lstat(n.Source)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || n.sourceInfo != nil && !os.SameFile(info, n.sourceInfo) {
		return nil, fmt.Errorf("源文件已被替换，请重新添加：%s", n.Name)
	}
	f, err := os.Open(n.Source)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(info, st) || st.Size() != int64(n.Size) || !st.ModTime().Equal(n.Time) {
		f.Close()
		return nil, fmt.Errorf("源文件已变化，请重新添加：%s", n.Name)
	}
	return f, nil
}
func (n *Node) Stream(r io.ReaderAt, out io.Writer) error { return n.StreamContext(nil, r, out) }
func (n *Node) StreamContext(ctx context.Context, r io.ReaderAt, out io.Writer) error {
	if e := transfer.Err(ctx); e != nil {
		return e
	}
	if n.draft != nil {
		return n.readDraft(ctx, out)
	}
	if n.copyReader != nil {
		r = n.copyReader
	}
	if n.Source != "" {
		f, e := n.openSource()
		if e != nil {
			return e
		}
		defer f.Close()
		if e = transfer.CopyN(ctx, out, f, int64(n.Size)); e != nil {
			return e
		}
		// A writer can still modify the file after the initial stat.
		st, e := f.Stat()
		if e != nil {
			return e
		}
		now, e := os.Lstat(n.Source)
		if e != nil {
			return e
		}
		if !now.Mode().IsRegular() || !os.SameFile(now, st) || st.Size() != int64(n.Size) || !st.ModTime().Equal(n.Time) {
			return fmt.Errorf("读取时源文件已变化，请重新添加：%s", n.Name)
		}
		return nil
	}
	if n.Inline != nil {
		_, e := out.Write(n.Inline)
		return e
	}
	total := 0
	for _, x := range n.Ext {
		e := transfer.CopyN(ctx, out, io.NewSectionReader(r, int64(x.LBA)*B, int64(x.Size)), int64(x.Size))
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
func (n *Node) Export(r io.ReaderAt, dst string) error {
	return n.ExportTo(r, dst, nil)
}

func (n *Node) ExportTo(r io.ReaderAt, dst string, meter *Meter) error {
	return n.ExportContext(nil, r, dst, meter)
}
func (n *Node) ExportContext(ctx context.Context, r io.ReaderAt, dst string, meter *Meter) (err error) {
	defer caught(&err)
	check(transfer.Err(ctx))
	need(valid(n.Name), "不安全的导出路径："+n.Name)
	p := filepath.Join(dst, n.Name)
	if n.Dir {
		check(os.Mkdir(p, 0755))
		for _, k := range n.Kids {
			check(k.ExportContext(ctx, r, p, meter))
		}
	} else {
		f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		check(e)
		e = n.StreamContext(ctx, r, meter.Track(f))
		ce := f.Close()
		if e != nil || ce != nil {
			os.Remove(p)
		}
		check(e)
		check(ce)
	}
	// Transfer projects stage the exported copies as their new sources.
	// Set directory times last, after creating their children.
	if !n.Time.IsZero() {
		if e := os.Chtimes(p, time.Time{}, n.Time); e != nil {
			return fmt.Errorf("已复制 %s，无法保留修改时间：%w", n.Name, e)
		}
	}
	return
}

type writer struct {
	meter *Meter
	out   io.Writer
	pos   int
}

func (a *writer) put(b []byte) int {
	p := a.pos
	if a.out != nil {
		n, e := a.out.Write(b)
		check(e)
		need(n == len(b), "镜像写入不完整")
		a.pad(len(b))
	}
	a.pos += blocks(len(b))
	return p
}
func (a *writer) pad(n int) {
	if n%B != 0 {
		_, e := a.out.Write(make([]byte, B-n%B))
		check(e)
	}
}

// WithPayloadObserver reports the absolute sector span of each newly
// staged file. Layout estimates and references to old data do not fire it.
func (v *Volume) WithPayloadObserver(f func(start, blocks int)) *Volume {
	c := *v
	c.payload = f
	return &c
}

func (n *Node) needsData() bool { return !n.Dir && (n.Source != "" || n.Inline != nil || n.repack) }
func (a *writer) files(v *Volume) {
	v.Root.Walk(func(n *Node) {
		if !n.needsData() {
			return
		}
		if a.out != nil {
			hash := sha256.New()
			dest := a.meter.Track(io.MultiWriter(a.out, hash))
			check(n.StreamContext(v.Context, v.R, dest))
			n.digest = hash.Sum(nil)
			a.pad(n.Size)
			if v.payload != nil && n.Size > 0 {
				v.payload(a.pos, blocks(n.Size))
			}
		}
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
	need(out != nil, "没有镜像输出")
	_, e := v.EstimateTrack(start, capacity, v.trackBlock)
	check(e)
	v.layout(out, start, capacity)
	return nil
}

// Run the same directory, extent, padding and anchor layout without
// consuming a payload or mutating the project.
func (v *Volume) EstimateTrack(start, capacity, block int) (size int64, err error) {
	defer caught(&err)
	c := v.Clone()
	c.Progress = nil
	c.trackBlock = block
	return int64(c.layout(nil, start, capacity)-start) * B, nil
}
func (v *Volume) layout(out io.Writer, start, capacity int) int {
	check(transfer.Err(v.Context))
	need(v.random == nil, "随机写入 UDF 请使用专用目录更新流程")
	need(start >= v.End && (start%16 == 0 || v.trackBlock == 1 || v.Format == "ISO"), "写入位置不安全")
	check(v.ValidateLabel())
	need(capacity >= start && capacity <= 1<<31-1, "目标容量异常")
	available := capacity - start
	var total int64
	v.Root.Walk(func(n *Node) {
		if n.needsData() {
			need(n.Size >= 0 && int64(n.Size) <= int64(available)*B, "源文件超出剩余容量")
			available -= blocks(n.Size)
			if !v.MasteredSession() || n.Source != "" || n.repack {
				total += int64(n.Size)
			}
		}
	})
	v.Root.link()
	a := &writer{out: out, pos: start, meter: v.Progress.Start("正在生成镜像数据", total)}
	if v.Format == "ISO" {
		a.iso(v)
	} else {
		need(v.Format == "UDF", "不支持此格式")
		revision := v.UDFRevision()
		need(knownRevision(revision), "未支持该 UDF 修订版，不能写入")
		if v.v == nil && revision < 0x200 {
			need(start == 0, "新建 UDF 会话必须从空白盘开始")
			c := *v
			c.v = &vat{plain: true, revision: revision, base: 288, identity: map[*Node]int{v.Root: 0}, master: &mastered102{next: 16}}
			a.addMastered(&c, capacity)
		} else if v.MasteredSession() {
			a.addMastered(v, capacity)
		} else {
			a.udf(v, capacity)
		}
	}
	need(a.pos <= capacity, "光盘空间不足")
	return a.pos
}

func (v *Volume) ValidateLabel() error {
	if v.Label == "" || len(wide(v.Label)) > 32 || v.Format == "UDF" && len(wide(v.Label)) > 30 || strings.ContainsAny(v.Label, "\x00\r\n") {
		return fmt.Errorf("卷标不能为空。ISO 最多 16 个 UTF-16 单元，UDF 最多 15 个 UTF-16 单元。")
	}
	return nil
}
