package disc

import "discforge/internal/transfer"

// WithDiscCopy builds a private append plan. Keep the target's existing
// extents and UDF identities. Only new files read from the second handle,
// and every one of them must be staged before either handle is released.
func (v *Volume) WithDiscCopy(src *Volume) (merged *Volume, err error) {
	defer caught(&err)
	need(v != nil && v.R != nil && v.End > 0 && v.Writable() && !v.Recovered(), "目标目录不可追加")
	need(src != nil && src != v && src.R != nil && src.End > 0 && src.Root != nil && len(src.Root.Kids) > 0 && !src.Mixed && !src.Partial && !src.Recovered(), "请先读取完整的源光盘")
	out := v.Clone()
	var merge func(*Node, *Node)
	merge = func(dst, from *Node) {
		existing := make(map[string]*Node, len(dst.Kids))
		for _, n := range dst.Kids {
			k := historyKey(n.Name)
			need(existing[k] == nil, "目标目录有重名项目："+n.Name)
			existing[k] = n
		}
		added := make(map[string]bool, len(from.Kids))
		for _, n := range from.Kids {
			check(transfer.Err(src.Context))
			need(!n.Mounted && !n.Other && !n.NewDir && n.Original == nil && n.Source == "" && n.draft == nil && n.copyReader == nil, "源盘含有未保存的项目或其他目录")
			need(valid(n.Name), "文件名无法直接复制："+n.Name)
			k := historyKey(n.Name)
			need(!added[k], "源目录有重名项目："+n.Name)
			added[k] = true
			old := existing[k]
			if old != nil {
				need(n.Dir && old.Dir && n.Name == old.Name, "与目标盘重名，已停止复制："+n.Name)
				merge(old, n)
				continue
			}
			child := *n
			child.parent = nil
			if child.Dir {
				// Validate nested names even when the entire subtree is new.
				child.Kids = nil
				merge(&child, n)
			} else {
				child.repack = true
				child.copyReader = src.R
			}
			dst.Kids = append(dst.Kids, &child)
		}
	}
	merge(out.Root, src.Root)
	return out, nil
}
