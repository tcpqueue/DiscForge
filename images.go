package main

import (
	"discforge/disc"
	"discforge/mmc"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func chooseImage() {
	if !resetOK() {
		return
	}
	p := pathDialog("OPEN", "打开已有 ISO / UDF 镜像")
	if p != "" {
		openImage(p)
	}
}

func loadImage(p string) (q *disc.Volume, f *os.File, e error) {
	info, err := os.Stat(p)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("请选择普通镜像文件")
	}
	f, e = os.Open(p)
	if e != nil {
		return
	}
	st, e := f.Stat()
	if e == nil && (!st.Mode().IsRegular() || !os.SameFile(st, info)) {
		e = fmt.Errorf("镜像文件已变化")
	}
	if e == nil {
		q, e = disc.Open(f, 0, int(st.Size()/disc.B))
	}
	if e != nil {
		f.Close()
	}
	return
}

// Build and reopen the entire replacement before touching the original.
// The backup is created with exclusive access in the same directory.
func appendImage(v *disc.Volume, p string) (backup string, err error) {
	r, ok := v.R.(*os.File)
	if !ok || v.Format != "ISO" || v.Mixed {
		return "", fmt.Errorf("仅支持普通 ISO 镜像原位追加")
	}
	st, e := r.Stat()
	if e != nil {
		return "", e
	}
	if e = v.CheckAppend(); e != nil {
		return "", e
	}
	if st.Size() != int64(v.End)*disc.B {
		return "", fmt.Errorf("镜像包含额外数据，请另存到新文件")
	}
	dir, e := os.MkdirTemp(filepath.Dir(p), ".discforge-*")
	if e != nil {
		return "", e
	}
	defer os.Remove(dir)
	tmp := filepath.Join(dir, "new.iso")
	if e = v.Save(tmp); e != nil {
		return "", e
	}
	defer os.Remove(tmp)
	q, f, e := loadImage(tmp)
	if e != nil {
		return "", e
	}
	f.Close()
	if q.Format != v.Format || q.End <= v.End {
		return "", fmt.Errorf("追加后的目录验证失败")
	}
	check := func() error {
		a, e := os.Lstat(p)
		if e != nil {
			return e
		}
		if !os.SameFile(st, a) || !a.Mode().IsRegular() || a.Size() != st.Size() || !a.ModTime().Equal(st.ModTime()) {
			return fmt.Errorf("原镜像发生变化，操作停止")
		}
		return nil
	}
	if e = check(); e != nil {
		return "", e
	}
	out, e := os.CreateTemp(filepath.Dir(p), filepath.Base(p)+".backup-*.iso")
	if e != nil {
		return "", e
	}
	backup = out.Name()
	_, e = io.CopyN(v.Progress.Start("正在备份原镜像", st.Size()).Track(out), io.NewSectionReader(r, 0, st.Size()), st.Size())
	if e == nil {
		e = out.Sync()
	}
	if ce := out.Close(); e == nil {
		e = ce
	}
	if e != nil {
		os.Remove(backup)
		return "", e
	}
	if e = check(); e != nil {
		return backup, e
	}
	if e = r.Close(); e != nil {
		return backup, e
	}
	if e = os.Rename(tmp, p); e != nil {
		if old, er := os.Open(backup); er == nil {
			v.R = old
		}
		return backup, fmt.Errorf("未能替换镜像。备份 %s。%w", backup, e)
	}
	return backup, nil
}
func updateImage() {
	p := imagePath
	var backup string
	var q *disc.Volume
	var f *os.File
	task("生成新会话、验证目录并备份原镜像…", func() error {
		var e error
		backup, e = appendImage(vol, p)
		if e != nil {
			if old, ok := vol.R.(*os.File); ok {
				reader = old
			}
			return e
		}
		q, f, e = loadImage(p)
		if e != nil {
			return fmt.Errorf("原文件已备份到 %s，重新打开失败：%w", backup, e)
		}
		return nil
	}, func() {
		replace(q, f, "", "镜像   "+p, mmc.Status{})
		imagePath = p
		notify("追加完成，原镜像备份至 " + backup)
	})
}
