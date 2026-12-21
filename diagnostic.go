package main

import (
	"discforge/disc"
	"discforge/mmc"
	"fmt"
	"strings"
)

func diagnosis(d *mmc.Drive) string {
	raw := d.Diagnostics()
	var sb strings.Builder
	s, e := d.Probe()
	if e != nil {
		return "无法确认盘片状态。检查是否有光盘、是否已就绪及访问权限。\n" + raw
	}
	switch {
	case s.Unformatted:
		sb.WriteString("尚未格式化。可在光驱工具中初始化空白可擦写盘。\n")
	case s.Open:
		sb.WriteString("会话未关闭。请先导出可见文件，再检查是否可以修复。\n")
	case s.Writable() == nil:
		sb.WriteString("有可用写入位置。写入前还需核对目录、格式和容量。\n")
	default:
		sb.WriteString("当前不能直接写入。可以导出可读内容或转存到新盘。\n")
	}
	for i, x := range s.Starts {
		end := s.End
		if i+1 < len(s.Starts) {
			end = s.Starts[i+1]
		}
		if l, e := d.RecordedEnd(i+1, x); e == nil && l <= end {
			end = l
		}
		iso, udf, e := disc.ScanSessions(d, []int{x})
		kind := "未识别"
		name := ""
		if iso {
			kind = "ISO9660"
			if q, e := disc.OpenISOAt(d, x, end); e == nil {
				kind = q.FormatName()
				name = q.Label
			}
		}
		if udf {
			if iso {
				kind += " + UDF"
			} else {
				kind = "UDF"
			}
			if q, e := disc.OpenUDFAt(d, x, end); e == nil {
				kind = strings.TrimSuffix(kind, "UDF") + disc.RevisionName(q.UDFRevision())
				name = q.Label
			}
		}
		if e != nil {
			kind = e.Error()
		}
		fmt.Fprintf(&sb, "轨道 %d    %s    %s    扇区 %d – %d    %s\n", i+1, kind, name, x, end-1, size((end-x)*disc.B))
	}
	return sb.String() + "\n" + raw
}
