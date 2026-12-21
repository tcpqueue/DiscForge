package main

import (
	"discforge/disc"
	"discforge/mmc"
	"fmt"
	"strconv"
)

// Explicit opt-in is scoped to the current disc. It never enables LOW
// or changes the recorded revision on an existing project.
var advancedBD bool

func checkFormat(s mmc.Status, rev int, final bool) error {
	if err := s.CheckUDF(rev, final); err != nil {
		return err
	}
	if s.NonStandardBD(rev) && !advancedBD {
		return fmt.Errorf("蓝光盘推荐 UDF 2.50。使用其他版本，请在刻录设置中开启高级选项。")
	}
	return nil
}
func effectiveOptions(s mmc.Status) (seal, verify bool) {
	if s.Random() {
		return false, true
	}
	return prefs.seal, prefs.verify
}

func recordingFormat() string {
	if vol.Format == "ISO" {
		return disc.ISORecordingFormat
	}
	if medium.Random() && vol.Format == "UDF" {
		return disc.RevisionName(vol.UDFRevision()) + "（随机写入）"
	}
	return vol.FormatName()
}

func formatIssue() error {
	if mode != dataMode || dev == "" || pick() != dev || !vol.Writable() || medium.Writable() != nil || projectRevision() <= 0 {
		return nil
	}
	seal, _ := effectiveOptions(medium)
	return checkFormat(medium, projectRevision(), seal)
}

func projectRevision() int {
	if vol.End > 0 {
		return vol.UDFRevision()
	}
	return selectedRevision()
}

// For an existing volume the only choice is the format on the disc.
// Never apply an index from the new-project list to a loaded image.
var formatRevisions = [...]int{0, 0x102, 0x150, 0x200, 0x201, 0x250, 0x260}

func showFormats(v *disc.Volume) {
	format.SetAttribute("REMOVEITEM", "ALL")
	choice := 1
	if v.End != 0 {
		tip := "当前光盘格式为 " + v.FormatName() + "。需要更改格式时请先转存为新项目。"
		if v.Format == "ISO" {
			tip = "当前格式为 " + v.FormatName() + "。追加时将写入 " + disc.ISORecordingFormat + "。"
		}
		format.SetAttribute("1", v.FormatName()).SetAttribute("TIP", tip)
	} else {
		for i, rev := range formatRevisions {
			name := disc.ISORecordingFormat
			if rev != 0 {
				name = disc.RevisionName(rev)
			}
			format.SetAttribute(strconv.Itoa(i+1), name)
			if rev == v.UDFRevision() {
				choice = i + 1
			}
		}
		format.SetAttribute("TIP", "ISO9660 同时写入 Joliet 和 Rock Ridge。顺序盘支持独立会话或 VAT 追加。可擦写盘先校验再切换目录。蓝光推荐 UDF 2.50。其他 UDF 版本需要在刻录设置中开启高级选项。")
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
