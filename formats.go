package main

import (
	"discforge/disc"
	"strconv"
)

// For an existing volume the only choice is the format on the disc.
// Never apply an index from the new-project list to a loaded image.
var formatRevisions = [...]int{0, 0x102, 0x150, 0x200, 0x201, 0x250, 0x260}

func showFormats(v *disc.Volume) {
	format.SetAttribute("REMOVEITEM", "ALL")
	choice := 1
	if v.End != 0 {
		format.SetAttribute("1", v.FormatName()).SetAttribute("TIP", "已沿用原文件系统。需要更改格式时请先转存为新项目。")
	} else {
		for i, rev := range formatRevisions {
			name := "ISO9660 + Joliet + Rock Ridge"
			if rev != 0 {
				name = disc.RevisionName(rev)
			}
			format.SetAttribute(strconv.Itoa(i+1), name)
			if rev == v.UDFRevision() {
				choice = i + 1
			}
		}
		format.SetAttribute("TIP", "ISO9660 同时写入 Joliet 和 Rock Ridge。UDF 1.x 写入独立会话，2.x 支持 VAT 追加或另存只读镜像。")
	}
	format.SetAttribute("VALUE", choice)
	if win != 0 {
		fitForm()
	}
}
func selectedRevision() int {
	i := format.GetInt("VALUE") - 1
	if i < 0 || i >= len(formatRevisions) {
		return -1
	}
	return formatRevisions[i]
}
