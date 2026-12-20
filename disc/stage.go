package disc

import (
	"context"
	"discforge/internal/transfer"
	"fmt"
	"path/filepath"
)

// Stage applies one user action as a transaction. Existing directories keep
// their VAT identity. Replacement files retain the original for cancellation.
func (d *Node) Stage(paths []string) (err error) {
	return d.StageContext(nil, paths)
}
func (d *Node) StageContext(ctx context.Context, paths []string) (err error) {
	defer caught(&err)
	need(d.Dir, "目标不是目录")
	saved := map[*Node][]*Node{}
	success := false
	defer func() {
		if !success {
			for n, kids := range saved {
				n.Kids = kids
			}
		}
	}()
	var apply func(*Node, *Node)
	apply = func(dst, n *Node) {
		check(transfer.Err(ctx))
		if _, ok := saved[dst]; !ok {
			saved[dst] = append([]*Node(nil), dst.Kids...)
		}
		original := filepath.Base(n.Source)
		old := dst.Find(n.Name)
		if old != nil && original != n.Name {
			n.Name = safeName(dst, original, n.Dir)
			old = nil
		}
		if old != nil {
			need(n.Dir == old.Dir, "文件与目录同名："+n.Name)
			if n.Dir {
				for _, k := range n.Kids {
					apply(old, k)
				}
				return
			}
			need(old.Source == "", "待写入文件重名，请先移除其中一个："+n.Name)
			n.Original = old
			dst.Remove(old.Name)
		}
		dst.Kids = append(dst.Kids, n)
	}
	for _, p := range paths {
		temp := &Node{Dir: true}
		k, e := temp.AddContext(ctx, p)
		check(e)
		apply(d, k)
	}
	success = true
	return
}

func (n *Node) Pending() bool {
	if n.Mounted {
		return false
	}
	if n.Source != "" || n.NewDir {
		return true
	}
	for _, k := range n.Kids {
		if k.Pending() {
			return true
		}
	}
	return false
}
func (d *Node) Discard(n *Node) {
	if n.Mounted {
		return
	}
	if n.Source != "" || n.NewDir {
		if d.Remove(n.Name) && n.Original != nil {
			d.Kids = append(d.Kids, n.Original)
		}
		return
	}
	for _, k := range append([]*Node(nil), n.Kids...) {
		n.Discard(k)
	}
}
func (n *Node) Changes() []string {
	var changes []string
	n.Walk(func(k *Node) {
		if k.Source == "" || k.Mounted {
			return
		}
		if a := filepath.Base(k.Source); k.draft == nil && a != k.Name {
			changes = append(changes, a+"  →  "+k.Name)
		}
		if k.Original != nil {
			changes = append(changes, fmt.Sprintf("替换  %s  (%d → %d 字节)", k.Name, k.Original.Size, k.Size))
		}
	})
	return changes
}

// WithPending attaches a new project's staged tree to a recorded directory.
// Unlike an explicit drop onto a loaded disc, insertion never means replace.
// Keep the disc's VAT identities and the staged file identities without
// rescanning the user's directories or mutating either input.
func (v *Volume) WithPending(project *Volume) (merged *Volume, renamed int, err error) {
	defer caught(&err)
	need(project.End == 0 && project.R == nil && !project.Mixed && !project.Partial, "不能将其他盘片的目录作为待刻录文件")
	project.Root.Walk(func(n *Node) {
		if n != project.Root {
			need(!n.Mounted && !n.Other && n.Original == nil &&
				(n.Source != "" || n.Dir && n.NewDir), "项目包含非本地文件，无法合并")
		}
	})
	out := v.Clone()
	var merge func(*Node, *Node)
	merge = func(dst, src *Node) {
		for _, n := range src.Kids {
			if prev := dst.Find(n.Name); prev != nil {
				if prev.Dir && n.Dir {
					merge(prev, n)
					continue
				}
				n.Name = safeName(dst, n.Name, n.Dir)
				renamed++
			}
			dst.Kids = append(dst.Kids, n)
		}
	}
	merge(out.Root, project.Clone().Root)
	return out, renamed, nil
}
