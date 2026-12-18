package disc

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func Open(r io.ReaderAt, start, end int) (*Volume, error) {
	v, e := OpenUDF(r, end)
	if e == nil {
		return v, nil
	}
	q, x := OpenISO(r, start)
	if x == nil {
		if q.End > end {
			return nil, fmt.Errorf("ISO 镜像短于卷描述符声明的长度")
		}
		return q, nil
	}
	return nil, fmt.Errorf("UDF：%v；ISO：%v", e, x)
}
func (v *Volume) Clone() *Volume {
	c := *v
	if c.v != nil {
		x := *c.v
		x.mapping = append([]int(nil), x.mapping...)
		x.identity = map[*Node]int{}
		c.v = &x
	}
	var clone func(*Node) *Node
	clone = func(n *Node) *Node {
		k := *n
		if n.Original != nil {
			k.Original = clone(n.Original)
		}
		k.parent = nil
		k.Kids = nil
		k.Ext = append([]Extent{}, n.Ext...)
		if c.v != nil {
			if id, ok := v.v.identity[n]; ok {
				c.v.identity[&k] = id
			}
		}
		for _, t := range n.Kids {
			k.Kids = append(k.Kids, clone(t))
		}
		return &k
	}
	c.Root = clone(v.Root)
	return &c
}

type joined struct {
	base, tail io.ReaderAt
	offset     int64
}

func (j joined) ReadAt(p []byte, off int64) (int, error) {
	if off >= j.offset {
		return j.tail.ReadAt(p, off-j.offset)
	}
	if j.base == nil || off+int64(len(p)) > j.offset {
		return 0, io.ErrUnexpectedEOF
	}
	return j.base.ReadAt(p, off)
}
func (v *Volume) Prepare(f *os.File, start, capacity int) error {
	return v.PrepareTrack(f, start, capacity, 16)
}

// CD track starts need not be multiples of 16. Blu-ray transfers require
// whole 32-sector clusters, including the final VAT descriptor.
func (v *Volume) PrepareTrack(f *os.File, start, capacity, block int) (err error) {
	if (block != 1 && block != 16 && block != 32) || start < 0 || start%block != 0 {
		return fmt.Errorf("光驱报告的轨道起点未按写入块对齐")
	}
	if capacity-start < 320 {
		return fmt.Errorf("剩余容量不足")
	}
	defer caught(&err)
	copyV := v.Clone()
	copyV.trackBlock = block
	check(copyV.Build(f, start, capacity))
	v.Progress.Stage("正在同步并检查会话目录")
	check(f.Sync())
	st, e := f.Stat()
	check(e)
	end := start + int(st.Size()/B)
	r := joined{v.R, f, int64(start) * B}
	var q *Volume
	if v.Format == "ISO" {
		q, e = OpenISO(r, start)
	} else if v.MasteredSession() || v.v == nil && v.UDFRevision() < 0x200 {
		q, e = OpenUDFAt(r, start, end)
		if e == nil {
			_, e = q.inspectMaster()
		}
	} else {
		q, e = OpenUDFAt(r, v.Start, end)
	}
	check(e)
	need(q.UDFRevision() == v.UDFRevision(), "回读的文件系统版本与所选版本不同")
	verifyTree(copyV.Root, q, r, v.Progress)
	return
}
func verifyTree(root *Node, reopened *Volume, r io.ReaderAt, report Progress) {
	// Reading someone else's damaged media can use a backup. A newly
	// prepared image must be independently readable from its primary copy.
	need(!reopened.Recovered(), "新生成的 UDF 主目录校验失败，仅副本可读")
	var total int64
	root.Walk(func(n *Node) {
		if n.digest != nil {
			total += int64(n.Size)
		}
	})
	meter := report.Start("正在校验文件内容和目录", total)
	precision := time.Microsecond
	if reopened.Format == "ISO" {
		precision = time.Second
	}
	var verify func(*Node, *Node)
	verify = func(a, b *Node) {
		need(a.Dir == b.Dir && a.Size == b.Size && len(a.Kids) == len(b.Kids), "回读大小不符："+a.Name)
		if a != root {
			need(a.Time.Truncate(precision).Equal(b.Time), "回读修改时间不符："+a.Name)
		}
		if a.digest != nil {
			h := sha256.New()
			check(b.Stream(r, meter.Track(h)))
			need(bytes.Equal(a.digest, h.Sum(nil)), "SHA-256 不符："+a.Name)
		}
		for _, k := range a.Kids {
			z := b.Find(k.Name)
			need(z != nil && k.Name == z.Name, "目录不符："+k.Name)
			verify(k, z)
		}
	}
	verify(root, reopened.Root)
}

// Images are not limited by a single-layer DVD. Physical recordings
// always use the drive's NWA and capacity, never this image bound.
const maxUDFImageBlocks = 70000000

func (v *Volume) Save(path string) (err error) {
	defer caught(&err)
	tmp, e := os.CreateTemp(filepath.Dir(path), ".disc-*")
	check(e)
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	start := (v.End + 15) &^ 15
	capacity := maxUDFImageBlocks
	if v.Format == "ISO" {
		capacity = 2147483647
	}
	check(v.Prepare(tmp, start, capacity))
	_, e = tmp.Seek(0, 0)
	check(e)
	out, e := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	check(e)
	ok := false
	defer func() {
		out.Close()
		if !ok {
			os.Remove(path)
		}
	}()
	info, e := tmp.Stat()
	check(e)
	dst := v.Progress.Start("正在保存镜像", int64(v.End)*B+info.Size()).Track(out)
	if start > 0 {
		_, e = io.CopyN(dst, io.NewSectionReader(v.R, 0, int64(v.End)*B), int64(v.End)*B)
		check(e)
		_, e = out.Seek(int64(start)*B, 0)
		check(e)
	}
	_, e = io.Copy(dst, tmp)
	check(e)
	if start > 0 && v.Format == "ISO" {
		_, e = out.WriteAt(read(tmp, 16, 3*B), 16*B)
		check(e)
	}
	v.Progress.Stage("正在同步镜像文件")
	check(out.Sync())
	check(out.Close())
	ok = true
	return
}
func (v *Volume) Writable() bool {
	return v.RandomWritable() || v.MasteredSession() || !v.Mixed && !v.Partial && (v.v == nil || (!v.v.plain && !v.v.protected))
}
func (n *Node) Folder(a string) error {
	if !valid(a) || n.Find(a) != nil || len(wide(a)) > 206 || len(a) > 255 {
		return fmt.Errorf("名称无效、过长或已存在")
	}
	n.Kids = append(n.Kids, &Node{Dir: true, NewDir: true, Name: a, Time: time.Now()})
	return nil
}

var short = regexp.MustCompile("(?i)(~[0-9]+(\\.[^.]+)?$|_{3,})")

func (v *Volume) Recover(old []*Volume) int {
	names := map[string]string{}
	key := func(n *Node) string { return fmt.Sprint(n.Ext) }
	for _, q := range old {
		q.Root.Walk(func(n *Node) {
			if !n.Dir && n.Size > 0 && len(n.Ext) > 0 && valid(n.Name) && !short.MatchString(n.Name) {
				if last, ok := names[key(n)]; ok && last != n.Name {
					names[key(n)] = ""
				} else {
					names[key(n)] = n.Name
				}
			}
		})
	}
	count := 0
	v.Root.Walk(func(d *Node) {
		for _, n := range d.Kids {
			if n.Dir || n.Source != "" {
				continue
			}
			if short.MatchString(n.Name) {
				if a := names[key(n)]; a != "" && len(wide(a)) <= 206 && len(a) <= 255 && d.Find(a) == nil {
					n.Name = a
					count++
				}
			} else if strings.HasSuffix(n.Name, ";1") && valid(strings.TrimSuffix(n.Name, ";1")) && d.Find(strings.TrimSuffix(n.Name, ";1")) == nil {
				n.Name = strings.TrimSuffix(n.Name, ";1")
				count++
			}
		}
	})
	return count
}
func (v *Volume) CheckAppend() (err error) {
	defer caught(&err)
	if v.Recovered() || v.Mixed || v.Partial {
		return fmt.Errorf("从副本恢复、合并或部分读取的目录不能原盘追加")
	}
	starts := []int{v.Start}
	if v.historyTrack == 0 && v.Start != 0 {
		starts = append(starts, 0)
	}
	for _, start := range starts {
		signatures := read(v.R, start+16, 16*B)
		for i := 0; i < len(signatures); i += B {
			id := string(signatures[i+1 : i+6])
			if v.Format == "ISO" && (id == "NSR02" || id == "NSR03") {
				return fmt.Errorf("检测到 UDF，拒绝写入 ISO 会话")
			}
			if v.Format == "UDF" && id == "CD001" {
				return fmt.Errorf("检测到混合格式，需转存")
			}
		}
	}
	return
}

// ScanSessions reads session signatures, not payloads.
func ScanSessions(r io.ReaderAt, starts []int) (hasISO, hasUDF bool, err error) {
	defer caught(&err)
	for _, l := range starts {
		b := read(r, l+16, 16*B)
		for i := 0; i < len(b); i += B {
			switch string(b[i+1 : i+6]) {
			case "CD001":
				hasISO = true
			case "NSR02", "NSR03":
				hasUDF = true
			}
		}
	}
	return
}
func (v *Volume) MergeOther(other *Volume) {
	v.Mixed = true
	for _, k := range other.Root.Kids {
		k.Other = true
		if v.Root.Find(k.Name) == nil {
			v.Root.Kids = append(v.Root.Kids, k)
		} else {
			old := v.Root.Find(k.Name)
			if len(old.Ext) > 0 && fmt.Sprint(old.Ext) == fmt.Sprint(k.Ext) {
				continue
			}
			c := *k
			c.Name = SafeName(v.Root, k.Name)
			v.Root.Kids = append(v.Root.Kids, &c)
		}
	}
}
