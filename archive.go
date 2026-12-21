package main

import (
	"discforge/disc"
	"discforge/internal/app"
	"discforge/internal/storage"
	"discforge/internal/transfer"
	"discforge/mmc"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

func archiveTools() {
	menu(command{"生成 SHA256SUMS…", func() { manifest(false) }}, command{"校验 SHA256SUMS…", func() { manifest(true) }}, command{"镜像与光盘逐扇区比对…", compareImage}, command{}, command{"模拟刻录（Test Write）…", func() { burnMode(true) }}, command{"双光驱复制…", copyDrive}, command{"整理并回收 UDF 空间…", compactDisc}, command{}, command{"导出去敏诊断…", saveDiagnostic})
}
func manifest(verify bool) {
	if len(vol.Root.Kids) == 0 {
		message("请先打开项目、镜像或读取光盘。")
		return
	}
	var p string
	if verify {
		p = pathDialog("OPEN", "打开 SHA256SUMS，校验当前项目全部文件")
	} else {
		dir := pathDialog("DIR", "选择 SHA256SUMS 清单保存目录")
		if dir == "" {
			return
		}
		p = filepath.Join(dir, "SHA256SUMS")
	}
	if p == "" {
		return
	}
	var count int
	task("检查当前项目…", func() error {
		if e := ensureSource(); e != nil {
			return e
		}
		if e := running.Enter(transfer.Verifying); e != nil {
			return e
		}
		var e error
		if verify {
			count, e = vol.CheckManifest(p)
		} else {
			count, e = vol.WithSourceCheck(ensureSource).SaveManifest(p)
			return e
		}
		if e != nil {
			return e
		}
		return ensureSource()
	}, func() {
		if verify {
			message(fmt.Sprintf("清单中的 %d 个文件与当前项目逐一匹配。", count))
		} else {
			message(fmt.Sprintf("已记录 %d 个文件的 SHA-256。\n%s", count, p))
		}
	})
}
func compareImage() {
	p := pick()
	if p == "" {
		message("请先选择光驱。")
		return
	}
	path := pathDialog("OPEN", "选择要与 "+p+" 比对的镜像文件")
	if path == "" {
		return
	}
	task("正在检查镜像与光盘…", func() error {
		if e := running.Enter(transfer.Verifying); e != nil {
			return e
		}
		st, e := os.Lstat(path)
		if e != nil {
			return e
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("请选择普通镜像文件")
		}
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		handle, e := f.Stat()
		if e != nil || !handle.Mode().IsRegular() || !os.SameFile(st, handle) {
			return fmt.Errorf("镜像已更改")
		}
		st = handle
		d, e := backend.Open(p, false)
		if e != nil {
			return e
		}
		defer d.Close()
		d.Context = vol.Context
		s, e := d.Probe()
		if e != nil {
			return e
		}
		if e = disc.CompareSectors(vol.Context, d, s.RecordedBytes(), f, st.Size(), reportProgress); e != nil {
			return e
		}
		end, e := os.Lstat(path)
		if e != nil || !end.Mode().IsRegular() || !os.SameFile(st, end) || st.Size() != end.Size() || !st.ModTime().Equal(end.ModTime()) {
			return fmt.Errorf("比对期间镜像已改变")
		}
		return d.Confirm(s)
	}, func() { message("镜像与光盘的记录范围及全部扇区均一致。") })
}
func saveDiagnostic() {
	p := pick()
	if p == "" {
		message("请先选择光驱。")
		return
	}
	path := pathDialog("SAVE", "导出去敏诊断（仅保存到本机）")
	if path == "" {
		return
	}
	if filepath.Ext(path) == "" {
		path += ".txt"
	}
	task("正在读取光驱能力…", func() error {
		d, e := backend.Open(p, false)
		if e != nil {
			return e
		}
		defer d.Close()
		d.Context = vol.Context
		return storage.Output(vol.Context, path, func(w io.Writer) error { _, e := io.WriteString(w, d.SanitizedReport()); return e })
	}, func() {
		message("报告已保存到 " + path + "。\n包含光驱型号、刻录能力及介质类型，不含路径、序列号、卷标或文件清单。")
	})
}
func compactDisc() {
	if polling || dirtyProject() || dev == "" || dev != pick() || !medium.CanCompact() || !vol.RandomWritable() {
		message("请先读取映刻创建的可追加随机 UDF 光盘，并处理未保存的修改。")
		return
	}
	p, s := dev, medium
	name := pathDialog("SAVE", "将整盘备份到本地新镜像（保留历史数据）")
	if name == "" {
		return
	}
	if filepath.Ext(name) == "" {
		name += ".iso"
	}
	if !confirm(fmt.Sprintf("整理 %s   %s\n\n先将整盘（%s）备份至 %s，逐扇区比对并校验重建的数据。随后清空整盘并写回当前可见文件。原盘的历史与已隐藏文件将永久删除，备份仍含这些数据。中断可能损坏原盘，请保持供电。", p, s.String(), size(int(s.RecordedBytes())), name)) {
		return
	}
	var gain int64
	var released bool
	finish := func() {
		if released {
			replace(blank(), nil, "", "等待重新读取", mmc.Status{})
			watching = true
			nextPoll = time.Time{}
		}
	}
	taskWithFailure("正在检查待整理的光盘…", func() error {
		if e := ensureSource(); e != nil {
			return e
		}
		if e := storage.NewOutput(name); e != nil {
			return e
		}
		lease, e := storage.LeaseDir(storage.PreferredStage(preferences.Stage))
		if e != nil {
			return e
		}
		defer lease.Close()
		stage, e := os.CreateTemp(lease.Dir, "compact-*")
		if e != nil {
			return e
		}
		defer stage.Close()
		released = true
		if e = reader.Close(); e != nil {
			return e
		}
		d, e := backend.Exclusive(vol.Context, p)
		if e != nil {
			return e
		}
		defer d.Close()
		bindWrite(d)
		gain, e = d.Compact(s, name, stage, post)
		return e
	}, func() {
		finish()
		message("已回收 " + size(int(gain)) + "，重新写入和回读校验已完成。\n整盘备份保留在 " + name)
	}, finish)
}
func copyDrive() {
	if dev == "" || dev != pick() || vol.End == 0 || dirtyProject() || offlineSource != "" {
		message("请先读取源光盘并处理未保存的修改。")
		return
	}
	var items []command
	for _, path := range known {
		if path == dev {
			continue
		}
		target := path
		items = append(items, command{"复制到 " + target + "  " + models[target], func() {
			inspectCopy(target)
		}})
	}
	if len(items) == 0 {
		message("未检测到第二台光驱。请连接后刷新，或使用“新光盘（先转存）”。")
		return
	}
	menu(items...)
}

// Inspect without unmounting. Only the second, explicitly confirmed task
// can request exclusive access to the destination.
func inspectCopy(path string) {
	source, src := dev, vol
	var dst app.CopyTarget
	task("正在检查目标光盘…", func() error {
		if e := ensureSource(); e != nil {
			return e
		}
		if src.Mixed || src.Partial || src.Recovered() || len(src.Root.Kids) == 0 {
			return fmt.Errorf("请选择完整且非空的来源光盘")
		}
		var e error
		dst, e = backend.InspectCopyTarget(running.Context(), path)
		return e
	}, func() {
		if closing || hiddenWait || source != dev || src != vol {
			return
		}
		s := dst.Medium
		opt := app.WriteOptions{
			Target: path, Source: source, CopyTarget: &dst, Append: s.State != 0,
			Progress: reportProgress, WriteProgress: reportWriteProgress,
			Temp: storage.PreferredStage(preferences.Stage), CheckSource: ensureSource,
			Speed:          []int{0, -1, -2, 2, 4, 8, 16}[prefs.rate],
			AllowAutoSpeed: preferences.AllowAutoSpeed,
			SpeedFallback:  func() { post("光驱不支持指定速度，已改用光驱默认速度") },
		}
		if !opt.Append && s.BluRay() && src.UDFRevision() != 0x250 {
			choice := alarm("蓝光目标盘", fmt.Sprintf("建议使用 UDF 2.50。\n高级选项将沿用来源格式（%s），其他设备可能无法读取。", src.FormatName()), "UDF 2.50", "高级选项", "取消")
			if choice != 1 && choice != 2 {
				return
			}
			opt.AllowNonstandardBD = choice == 2
		}
		rev := dst.CopyRevision(src, opt.AllowNonstandardBD)
		format := "ISO9660 + Joliet + Rock Ridge"
		if rev != 0 {
			format = disc.RevisionName(rev)
		}
		msg := fmt.Sprintf("来源  %s  %s\n目标  %s  %s\n", source, src.FormatName(), path, s.String())
		if opt.Append {
			msg += fmt.Sprintf("向 %q 追加，沿用 %s。\n同名文件夹会合并，遇到重名文件会停止，不覆盖。", dst.Label, dst.Format)
		} else {
			msg += "写入空白盘，使用 " + format + "。"
		}
		if s.CheckBlank {
			msg += "\n写入前会检查全盘，检测到已有数据将停止。"
		}
		if s.ForeignUDF() {
			msg += "\n将先核验空白区，校验通过后切换为映刻管理的 UDF 目录。请先备份。"
		}
		if s.BackgroundFormatting() {
			msg += "\n后台格式化仍在进行，请勿退盘或断电。"
		}
		if s.NonStandardBD(rev) {
			msg += "\n高级选项仅限本次复制。蓝光推荐 UDF 2.50，当前版本可能无法在其他设备读取。"
			opt.AllowNonstandardBD = true
		}
		msg += "\n\n只复制可见文件，不复制启动区、音轨或历史会话。目标盘不封盘，写入后逐扇区回读校验。"
		if !confirm(msg) || closing || hiddenWait {
			return
		}
		task("正在准备双光驱复制…", func() error { return backend.Record(running, src, opt) }, func() { message("双光驱复制完成，目标盘已回读校验。") })
	})
}
