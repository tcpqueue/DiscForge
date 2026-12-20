package main

import (
	"context"
	"discforge/disc"
	"discforge/internal/storage"
	"discforge/internal/transfer"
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

// Undo snapshots share this reader. Remember the source as it was when
// the directory was parsed, not as it looks when the user presses Save.
type imageSource struct {
	*os.File
	info os.FileInfo
}

func (r *imageSource) Close() error { return r.File.Close() }

func (r *imageSource) check() error {
	st, err := r.Stat()
	if err != nil {
		return err
	}
	// A renamed file remains readable through its old handle. Check the
	// selected path as well so the UI cannot silently save a stale view.
	path, e := os.Stat(r.Name())
	if e != nil {
		return fmt.Errorf("无法复查原镜像路径：%w", e)
	}
	if !os.SameFile(st, r.info) || !os.SameFile(st, path) || path.Size() != r.info.Size() || !path.ModTime().Equal(r.info.ModTime()) || st.Size() != r.info.Size() || !st.ModTime().Equal(r.info.ModTime()) {
		return fmt.Errorf("原镜像发生变化，请重新打开")
	}
	return nil
}

type scanReader struct {
	ctx context.Context
	io.ReaderAt
}

func (s scanReader) ScanErr() error { return transfer.Err(s.ctx) }
func (s scanReader) ReadAt(p []byte, off int64) (int, error) {
	if e := s.ScanErr(); e != nil {
		return 0, e
	}
	return s.ReaderAt.ReadAt(p, off)
}
func loadImage(p string) (q *disc.Volume, f *imageSource, e error) {
	return loadImageContext(nil, p)
}
func loadImageContext(ctx context.Context, p string) (q *disc.Volume, f *imageSource, e error) {
	info, err := os.Stat(p)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("请选择普通镜像文件")
	}
	file, e := os.Open(p)
	if e != nil {
		return
	}
	st, e := file.Stat()
	if e == nil && (!st.Mode().IsRegular() || !os.SameFile(st, info)) {
		e = fmt.Errorf("镜像文件已变化")
	}
	if e == nil && (st.Size() == 0 || st.Size()%disc.B != 0 || st.Size()/disc.B >= 1<<31) {
		e = fmt.Errorf("镜像不是受支持的完整 2048 字节扇区文件")
	}
	if e == nil {
		f = &imageSource{file, st}
		q, e = disc.Open(scanReader{ctx, f}, 0, int(st.Size()/disc.B))
		if e == nil {
			q.R = f
			e = transfer.Err(ctx)
		}
		if e == nil {
			e = f.check()
		}
	}
	if e != nil {
		file.Close()
		return nil, nil, e
	}
	return
}

// Build and reopen the entire replacement before touching the original.
// The backup is created with exclusive access in the same directory.
func appendImage(v *disc.Volume, p string) (backup string, err error) {
	r, ok := v.R.(*imageSource)
	if !ok || v.Format != "ISO" || v.Mixed {
		return "", fmt.Errorf("仅支持普通 ISO 镜像原位追加")
	}
	st := r.info
	if e := transfer.Err(v.Context); e != nil {
		return "", e
	}
	if e := r.check(); e != nil {
		return "", e
	}
	if e := v.CheckAppend(); e != nil {
		return "", e
	}
	if st.Size() != int64(v.End)*disc.B {
		return "", fmt.Errorf("镜像包含额外数据，请另存到新文件")
	}
	start := (v.End + 15) &^ 15
	delta, e := v.EstimateTrack(start, 2147483647, 16)
	if e != nil {
		return "", e
	}
	peak := int64(start)*disc.B + delta + st.Size()
	if e = storage.Check(filepath.Dir(p), peak); e != nil {
		return "", e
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
		if e := transfer.Err(v.Context); e != nil {
			return e
		}
		if e := r.check(); e != nil {
			return e
		}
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
	if e = storage.Check(filepath.Dir(p), st.Size()); e != nil {
		return "", e
	}
	out, e := os.CreateTemp(filepath.Dir(p), "DiscForge.backup-*.iso")
	if e != nil {
		return "", e
	}
	backup = out.Name()
	e = transfer.CopyN(v.Context, v.Progress.Start("正在备份原镜像", st.Size()).Track(out), io.NewSectionReader(r, 0, st.Size()), st.Size())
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
	if e = storage.SyncDir(filepath.Dir(p)); e != nil {
		return backup, e
	}
	if e = check(); e != nil {
		return backup, e
	}
	// Windows requires closing the original before replacing it. Keep
	// the synced backup open for the current view and every undo view,
	// including if the replacement succeeds but reopening it fails.
	old, e := os.Open(backup)
	if e != nil {
		return backup, e
	}
	info, e := old.Stat()
	if e != nil {
		old.Close()
		return backup, e
	}
	if e = check(); e != nil {
		old.Close()
		return backup, e
	}
	e = r.Close()
	r.File, r.info = old, info
	if e != nil {
		return backup, e
	}
	if e = storage.Replace(tmp, p); e != nil {
		return backup, fmt.Errorf("替换或同步镜像未完成，请检查原文件：%w", e)
	}
	return backup, nil
}
func updateImage() {
	p := imagePath
	var backup string
	var q *disc.Volume
	var f *imageSource
	taskWithFailure("生成新会话、验证目录并备份原镜像…", func() error {
		var e error
		backup, e = appendImage(vol, p)
		if e != nil {
			if backup != "" {
				return fmt.Errorf("%w\n原文件已备份到 %s", e, backup)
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
	}, func() {
		if r, ok := vol.R.(*imageSource); ok && backup != "" && r.Name() == backup {
			imagePath = backup
			sourceName = "镜像备份   " + backup
			refresh()
		}
	})
}
