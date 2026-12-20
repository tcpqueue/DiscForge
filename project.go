package main

import (
	"discforge/disc"
	"discforge/mmc"
	"fmt"
	"path/filepath"
	"strings"
)

func saveProject() {
	syncInput()
	if err := vol.ValidateLabel(); err != nil {
		message(err.Error())
		return
	}
	if !confirm(fmt.Sprintf("草稿将保存当前可见目录和全部文件内容（约 %s），可在其他电脑上继续编辑。重开时作为新项目，不会关联原盘，也不包含历史版本。", size(int(exportBytes(vol.Root.Kids))))) {
		return
	}
	p := pathDialog("SAVE", "另存项目草稿（.dfproj）")
	if p == "" {
		return
	}
	if !strings.EqualFold(filepath.Ext(p), ".dfproj") {
		p += ".dfproj"
	}
	task("正在保存可携带的项目草稿…", func() error {
		if e := ensureSource(); e != nil {
			return e
		}
		return vol.WithSourceCheck(ensureSource).SaveProject(p)
	}, func() {
		if vol.End == 0 && dev == "" {
			changed = false
			baselineLabel, baselineRevision = vol.Label, vol.UDFRevision()
		}
		notify("项目草稿已保存并校验\n" + p)
	})
}
func chooseProject() {
	if !resetOK() {
		return
	}
	if p := pathDialog("OPEN", "打开项目草稿（.dfproj）"); p != "" {
		openProject(p)
	}
}
func openProject(p string) {
	var q *disc.Volume
	task("正在读取项目草稿…", func() error { var err error; q, err = disc.LoadProject(vol.Context, p, reportProgress); return err }, func() {
		mode = dataMode
		replace(q, nil, "", "草稿   "+filepath.Base(p), mmc.Status{})
		watching = true
	})
}
