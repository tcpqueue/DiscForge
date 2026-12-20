package disc

import (
	"bytes"
	"crypto/sha256"
	"discforge/internal/storage"
	"discforge/internal/transfer"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

func Open(r io.ReaderAt, start, end int) (*Volume, error) {
	return signatureCache{}.open(r, start, end)
}
func (cache signatureCache) open(r io.ReaderAt, start, end int) (*Volume, error) {
	v, e := OpenUDFAt(r, start, end)
	if e == nil {
		return v, nil
	}
	// A VAT continuation has no independent VRS or anchor. Only the
	// actual last VAT can link that track to the original partition.
	if start > 0 && end > start+16 {
		iso, udf, err := cache.scan(r, []int{start})
		if err == nil && !iso && !udf {
			if prior, err := OpenUDF(r, end); err == nil && prior.HasVAT() && prior.v.base < start {
				return prior, nil
			}
		}
	}
	q, x := OpenISO(r, start)
	if x == nil {
		if q.End > end {
			return nil, fmt.Errorf("%w：ISO 镜像短于卷描述符声明的长度", ErrCorruptMetadata)
		}
		return q, nil
	}
	return nil, fmt.Errorf("UDF：%w；ISO：%w", e, x)
}
func (v *Volume) Clone() *Volume {
	c := *v
	if c.v != nil {
		x := *c.v
		x.header = append([]byte(nil), x.header...)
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
	size, e := v.EstimateTrack(start, capacity, block)
	check(e)
	check(storage.Check(filepath.Dir(f.Name()), size))
	v.writeTrack(f, start, capacity, block, 0, size)
	return nil
}

// A physical recording stages only the new track. For a complete image
// the previous sessions are already in this file at their final offsets.
func (v *Volume) writeTrack(f *os.File, start, capacity, block int, offset, size int64) {
	copyV := v.Clone()
	copyV.trackBlock = block
	_, e := f.Seek(offset, 0)
	check(e)
	copyV.layout(f, start, capacity)
	v.Progress.Stage("正在同步并检查会话目录")
	check(f.Sync())
	st, e := f.Stat()
	check(e)
	need(st.Size() == offset+size, "生成的会话长度与预检结果不同")
	end := start + int(size/B)
	var r io.ReaderAt = f
	if offset == 0 && start != 0 {
		r = joined{v.R, f, int64(start) * B}
	}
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
	q.Context = v.Context
	verifyTree(copyV.Root, q, r, v.Progress)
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
		check(transfer.Err(reopened.Context))
		need(a.Dir == b.Dir && a.Size == b.Size && len(a.Kids) == len(b.Kids), "回读大小不符："+a.Name)
		if a != root {
			need(a.Time.Truncate(precision).Equal(b.Time), "回读修改时间不符："+a.Name)
		}
		if a.digest != nil {
			h := sha256.New()
			check(b.StreamContext(reopened.Context, r, meter.Track(h)))
			need(bytes.Equal(a.digest, h.Sum(nil)), "SHA-256 不符："+a.Name)
		}
		children := make(map[string]*Node, len(b.Kids))
		for _, k := range b.Kids {
			need(children[k.Name] == nil, "回读目录有重复项："+k.Name)
			children[k.Name] = k
		}
		for _, k := range a.Kids {
			z := children[k.Name]
			need(z != nil, "目录不符或名称重复："+k.Name)
			delete(children, k.Name)
			verify(k, z)
		}
	}
	verify(root, reopened.Root)
}

// Images are not limited by a single-layer DVD. Physical recordings
// always use the drive's NWA and capacity, never this image bound.
const maxUDFImageBlocks = 70000000

// WithSourceCheck returns a view whose outputs must pass a final source
// identity check. It does not change the original project or its tree.
func (v *Volume) WithSourceCheck(fn func() error) *Volume {
	c := *v
	c.checkSource = fn
	return &c
}
func (v *Volume) beforePublish() error {
	if err := transfer.Err(v.Context); err != nil {
		return err
	}
	if v.checkSource != nil {
		if err := v.checkSource(); err != nil {
			return err
		}
	}
	return transfer.Err(v.Context)
}

func (v *Volume) Save(path string) (err error) {
	defer caught(&err)
	// An image has no TOC telling readers to start at the latest track.
	// Repack these views at sector zero, leaving physical append unchanged.
	if v.MasteredSession() || v.HistoryTrack() > 0 || v.Start > 0 {
		c, e := v.Standalone()
		check(e)
		return c.Save(path)
	}
	need(!v.Mixed && !v.Partial && !v.Recovered(), "请先转存完整的当前目录")
	check(storage.NewOutput(path))
	tmp, e := os.CreateTemp(filepath.Dir(path), ".disc-*")
	check(e)
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	start := (v.End + 15) &^ 15
	capacity := maxUDFImageBlocks
	if v.Format == "ISO" {
		capacity = 2147483647
	}
	size, e := v.EstimateTrack(start, capacity, 16)
	check(e)
	offset := int64(start) * B
	total := offset + size
	check(storage.Check(filepath.Dir(path), total))
	if v.End > 0 {
		need(v.R != nil, "没有原镜像来源")
		prefix := int64(v.End) * B
		dst := v.Progress.Start("正在复制原镜像", prefix).Track(tmp)
		check(transfer.CopyN(v.Context, dst, io.NewSectionReader(v.R, 0, prefix), prefix))
	}
	v.writeTrack(tmp, start, capacity, 16, offset, size)
	if start > 0 && v.Format == "ISO" {
		_, e = tmp.WriteAt(read(tmp, start+16, 3*B), 16*B)
		check(e)
		q, e := Open(tmp, 0, start+int(size/B))
		check(e)
		need(q.Format == "ISO" && q.End == start+int(size/B), "新会话目录切换失败")
	}
	v.Progress.Stage("正在同步镜像文件")
	check(tmp.Sync())
	check(tmp.Close())
	check(v.beforePublish())
	check(storage.Publish(tmp.Name(), path))
	if v.Progress != nil {
		v.Progress("正在保存镜像", total, total)
	}
	return nil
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

func (v *Volume) Recover(old []*Volume) int { return v.recoverNames(old, false) }

// RecoverRockRidge changes only unambiguous file names, never directory
// membership or sector references. The caller previews all changes.
func (v *Volume) RecoverRockRidge(q *Volume) int { return v.recoverNames([]*Volume{q}, true) }
func (v *Volume) recoverNames(old []*Volume, preferRR bool) int {
	if v.Format != "ISO" {
		return 0
	}
	names := map[string]string{}
	key := func(n *Node) string { return fmt.Sprint(n.Ext) }
	for _, q := range old {
		if q == nil || q.Format != "ISO" {
			continue
		}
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
			if preferRR || short.MatchString(n.Name) {
				if a := names[key(n)]; a != "" && a != n.Name && len(wide(a)) <= 206 && len(a) <= 255 && (d.Find(a) == nil || d.Find(a) == n) {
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
func (v *Volume) CheckAppend() error { return v.checkAppend(signatureCache{}) }
func (v *Volume) checkAppend(cache signatureCache) (err error) {
	defer caught(&err)
	if !v.Writable() || v.Recovered() || v.Mixed || v.Partial || v.R == nil {
		return fmt.Errorf("只读、受保护或不完整的目录不能原盘追加")
	}
	starts := []int{v.Start}
	if v.historyTrack == 0 && v.Start != 0 {
		starts = append(starts, 0)
	}
	iso, udf, err := cache.scan(v.R, starts)
	if err != nil {
		return err
	}
	if v.Format == "ISO" && udf {
		return fmt.Errorf("检测到 UDF，拒绝写入 ISO 会话")
	}
	if v.Format == "UDF" && iso {
		return fmt.Errorf("检测到混合格式，需转存")
	}
	return nil
}

// Never share signature results across probes or across media.
type signatureCache map[int]struct{ iso, udf bool }

func ScanSessions(r io.ReaderAt, starts []int) (bool, bool, error) {
	return signatureCache{}.scan(r, starts)
}
func (cache signatureCache) scan(r io.ReaderAt, starts []int) (iso, udf bool, err error) {
	defer caught(&err)
	for _, l := range starts {
		f, ok := cache[l]
		if !ok {
			b := read(r, l+16, 16*B)
			for i := 0; i < len(b); i += B {
				switch string(b[i+1 : i+6]) {
				case "CD001":
					f.iso = true
				case "NSR02", "NSR03":
					f.udf = true
				}
			}
			cache[l] = f
		}
		iso = iso || f.iso
		udf = udf || f.udf
	}
	return
}

// Match Find's EqualFold semantics without rescanning the directory on
// every collision. SimpleFold cycles in ascending code point order.
func historyKey(name string) string {
	return strings.Map(func(r rune) rune {
		for {
			next := unicode.SimpleFold(r)
			if next <= r {
				return r
			}
			r = next
		}
	}, name)
}

func sameExtents(a, b []Extent) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	for i, x := range a {
		if x != b[i] {
			return false
		}
	}
	return true
}

func (v *Volume) MergeOther(other *Volume) (err error) {
	defer caught(&err)
	need(other != nil && other.Root != nil, "没有可合并的目录")
	kids := append([]*Node(nil), v.Root.Kids...)
	seen := make(map[string]*Node, len(kids))
	suffix := map[string]int{}
	for _, k := range kids {
		key := historyKey(k.Name)
		if seen[key] == nil {
			seen[key] = k
		}
	}
	for _, k := range other.Clone().Root.Kids {
		key := historyKey(k.Name)
		if old := seen[key]; old != nil {
			if sameExtents(old.Ext, k.Ext) {
				continue
			}
			// Display history even for nonportable names. Export validates each component.
			name, base := k.Name, key
			i := suffix[base]
			if i < 2 {
				i = 2
			}
			for seen[key] != nil {
				s := fmt.Sprintf(" (%d)", i)
				if valid(name) {
					k.Name = fitName(name, s)
				} else {
					k.Name = name + s
				}
				key = historyKey(k.Name)
				i++
			}
			suffix[base] = i
		}
		k.Other = true
		seen[key] = k
		kids = append(kids, k)
	}
	v.Root.Kids = kids
	v.bridge = false
	v.Mixed = true
	return nil
}
