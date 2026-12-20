package disc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"discforge/internal/storage"
	"discforge/internal/transfer"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// A portable draft contains a flat stream of file bytes and a bounded index,
// never absolute source names or instructions to open another file/device.
// All offsets are reconstructed in order; a draft is always a new project.
const projectMagic = "DFPROJ1\n"
const maxIndex = 32 << 20
const maxDraftEntries = 150000

type draftPart struct {
	off int64
	sum [32]byte
}
type draftEntry struct {
	Parent int
	Name   string
	Time   time.Time
	Dir    bool
	Size   int
	SHA256 string
}
type draftIndex struct {
	Format, Label string
	Revision      int
	Entries       []draftEntry
}

func (n *Node) readDraft(ctx context.Context, out io.Writer) error {
	st, e := os.Lstat(n.Source)
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() || !os.SameFile(n.sourceInfo, st) {
		return fmt.Errorf("草稿已被替换，请重新打开")
	}
	f, e := os.Open(n.Source)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e = f.Stat()
	if e != nil {
		return e
	}
	if !os.SameFile(n.sourceInfo, st) || n.sourceInfo.Size() != st.Size() || !st.ModTime().Equal(n.sourceInfo.ModTime()) {
		return fmt.Errorf("草稿已更改，请重新打开")
	}
	return n.copyPart(ctx, f, out)
}
func (n *Node) copyPart(ctx context.Context, r io.ReaderAt, out io.Writer) error {
	h := sha256.New()
	if e := transfer.CopyN(ctx, io.MultiWriter(out, h), io.NewSectionReader(r, n.draft.off, int64(n.Size)), int64(n.Size)); e != nil {
		return e
	}
	if !bytes.Equal(h.Sum(nil), n.draft.sum[:]) {
		return fmt.Errorf("草稿内容校验失败：%s", n.Name)
	}
	return nil
}
func draftName(a string, dir bool) bool {
	return len(a) <= 255 && valid(a) && jolietBytes(a, dir) <= maxJolietBytes && len(cs(a)) <= 255
}
func (v *Volume) SaveProject(path string) (err error) {
	defer caught(&err)
	check(storage.NewOutput(path))
	check(v.ValidateLabel())
	need(v.Format == "ISO" || v.Format == "UDF" && knownRevision(v.UDFRevision()), "不支持的项目格式")
	idx := draftIndex{Format: v.Format, Label: v.Label, Revision: v.UDFRevision()}
	var nodes []*Node
	var total int64
	var walk func(*Node, int, int)
	walk = func(n *Node, parent, depth int) {
		need(depth < 100 && len(nodes) < maxDraftEntries, "草稿层级或项目数过多")
		check(transfer.Err(v.Context))
		need(n.Size >= 0 && int64(n.Size) <= 1<<43, "草稿文件过大")
		if n != v.Root {
			need(draftName(n.Name, n.Dir), "草稿名称无效："+n.Name)
		}
		size := n.Size
		if n.Dir {
			size = 0
		} else {
			total += int64(size)
		}
		id := len(nodes)
		nodes = append(nodes, n)
		idx.Entries = append(idx.Entries, draftEntry{parent, n.Name, n.Time, n.Dir, size, ""})
		for _, k := range n.Kids {
			walk(k, id, depth+1)
		}
	}
	walk(v.Root, -1, 0)
	encode := func() []byte {
		b, e := json.Marshal(idx)
		check(e)
		need(len(b) <= maxIndex, "草稿目录过大")
		return b
	}
	estimate := int64(len(encode())) + 64*int64(len(nodes)) + 44
	check(storage.Check(filepath.Dir(path), total+estimate))
	f, e := os.CreateTemp(filepath.Dir(path), ".dfproj-*")
	check(e)
	defer os.Remove(f.Name())
	defer f.Close()
	_, e = io.WriteString(f, projectMagic)
	check(e)
	m := v.Progress.Start("正在保存草稿文件", total)
	for i, n := range nodes {
		if n.Dir {
			continue
		}
		h := sha256.New()
		check(n.StreamContext(v.Context, v.R, m.Track(io.MultiWriter(f, h))))
		idx.Entries[i].SHA256 = hex.EncodeToString(h.Sum(nil))
	}
	b := encode()
	hash := sha256.Sum256(b)
	_, e = f.Write(b)
	check(e)
	var length [4]byte
	le.PutUint32(length[:], uint32(len(b)))
	_, e = f.Write(length[:])
	check(e)
	_, e = f.Write(hash[:])
	check(e)
	check(f.Sync())
	check(f.Close())
	_, e = LoadProject(v.Context, f.Name(), v.Progress)
	check(e)
	check(v.beforePublish())
	return storage.Publish(f.Name(), path)
}

// Decode the array incrementally. The byte limit alone cannot bound the
// number of Go structs allocated for compact JSON values such as null.
func decodeDraftIndex(ctx context.Context, r io.Reader) draftIndex {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	expect := func(delim json.Delim) {
		t, err := d.Token()
		check(err)
		need(t == delim, "无效草稿目录结构")
	}
	var idx draftIndex
	expect('{')
	seen := make(map[string]bool)
	for d.More() {
		t, err := d.Token()
		check(err)
		key, ok := t.(string)
		need(ok && !seen[key], "草稿目录字段无效或重复")
		seen[key] = true
		switch key {
		case "Format":
			check(d.Decode(&idx.Format))
		case "Label":
			check(d.Decode(&idx.Label))
		case "Revision":
			check(d.Decode(&idx.Revision))
		case "Entries":
			expect('[')
			for d.More() {
				check(transfer.Err(ctx))
				need(len(idx.Entries) < maxDraftEntries, "草稿项目数过多")
				var entry *draftEntry
				check(d.Decode(&entry))
				need(entry != nil, "草稿目录项不能为空")
				idx.Entries = append(idx.Entries, *entry)
			}
			expect(']')
		default:
			need(false, "未知草稿目录字段")
		}
	}
	expect('}')
	_, err := d.Token()
	need(err == io.EOF && len(idx.Entries) > 0, "草稿目录为空或有多余数据")
	return idx
}

func LoadProject(ctx context.Context, path string, p Progress) (v *Volume, err error) {
	defer classifyParse(&err)
	defer caught(&err)
	check(transfer.Err(ctx))
	path, e := filepath.Abs(path)
	check(e)
	st, e := os.Lstat(path)
	check(e)
	need(st.Mode().IsRegular() && st.Size() >= 44, "无效草稿")
	f, e := os.Open(path)
	check(e)
	defer f.Close()
	info, e := f.Stat()
	check(e)
	need(os.SameFile(st, info) && info.Size() == st.Size() && info.ModTime().Equal(st.ModTime()), "草稿已被替换")
	var header [8]byte
	_, e = f.ReadAt(header[:], 0)
	check(e)
	need(string(header[:]) == projectMagic, "草稿版本不支持")
	var tail [36]byte
	_, e = f.ReadAt(tail[:], info.Size()-36)
	check(e)
	size := int64(le.Uint32(tail[:4]))
	end := info.Size() - 36 - size
	need(size > 0 && size <= maxIndex && end >= 8, "无效草稿目录长度")
	b := make([]byte, size)
	_, e = f.ReadAt(b, end)
	check(e)
	sum := sha256.Sum256(b)
	need(bytes.Equal(sum[:], tail[4:]), "草稿目录校验失败")
	idx := decodeDraftIndex(ctx, bytes.NewReader(b))
	need(idx.Format == "ISO" && idx.Revision == 0 || idx.Format == "UDF" && knownRevision(idx.Revision), "无效草稿格式")
	v = New(idx.Format, idx.Label)
	v.newRevision = idx.Revision
	check(v.ValidateLabel())
	var nodes []*Node
	var depths []int
	off := int64(8)
	m := p.Start("正在校验草稿", end-off)
	seen := map[struct {
		parent int
		name   string
	}]bool{}
	for i, k := range idx.Entries {
		check(transfer.Err(ctx))
		var n *Node
		depth := 0
		if i == 0 {
			need(k.Parent == -1 && k.Dir, "无效根目录")
			n = v.Root
			n.Time = k.Time
		} else {
			need(k.Parent >= 0 && k.Parent < i && nodes[k.Parent].Dir && draftName(k.Name, k.Dir), "草稿目录结构或名称无效")
			key := struct {
				parent int
				name   string
			}{k.Parent, k.Name}
			need(!seen[key], "草稿名称重复")
			seen[key] = true
			depth = depths[k.Parent] + 1
			need(depth < 100, "草稿目录过深")
			n = &Node{Dir: k.Dir, Name: k.Name, Size: k.Size, Time: k.Time, NewDir: k.Dir}
			parent := nodes[k.Parent]
			parent.Kids = append(parent.Kids, n)
		}
		nodes = append(nodes, n)
		depths = append(depths, depth)
		if k.Dir {
			need(k.Size == 0 && k.SHA256 == "", "目录包含无效数据")
			continue
		}
		need(k.Size >= 0 && int64(k.Size) <= end-off && len(k.SHA256) == 64, "草稿文件范围无效")
		n.draft = &draftPart{off: off}
		n.Source = path
		n.sourceInfo = info
		_, e = hex.Decode(n.draft.sum[:], []byte(k.SHA256))
		check(e)
		check(n.copyPart(ctx, f, m.Track(io.Discard)))
		off += int64(k.Size)
	}
	need(off == end, "草稿尾部异常")
	return v, nil
}
