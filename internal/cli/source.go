package cli

import (
	"context"
	"discforge/disc"
	"discforge/internal/storage"
	"discforge/mmc"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type source struct {
	v      *disc.Volume
	raw    io.ReaderAt
	bytes  int64
	device string
	close  func() error
	check  func() error
}
type ctxFile struct {
	*os.File
	ctx context.Context
}

func (c ctxFile) ScanErr() error { return c.ctx.Err() }
func (c ctxFile) ReadAt(b []byte, off int64) (int, error) {
	if e := c.ScanErr(); e != nil {
		return 0, e
	}
	return c.File.ReadAt(b, off)
}

// Rock Ridge can replace the name view of a single ISO session only.
// Reopening a merged directory as ISO would discard its UDF entries.
func preferRockRidge(v *disc.Volume, r io.ReaderAt, end int) (*disc.Volume, error) {
	if v.Format != "ISO" || v.Mixed || v.Partial {
		return v, nil
	}
	q, e := disc.OpenRockRidge(r, v.Start)
	if e == nil && q.End > end {
		return nil, fmt.Errorf("%w：ISO 卷描述符声明的长度超出记录范围", disc.ErrCorruptMetadata)
	}
	return q, e
}

func openSource(ctx context.Context, p string, rr, raw bool, progress disc.Progress) (*source, error) {
	src := &source{close: func() error { return nil }, check: func() error { return nil }}
	var e error
	switch {
	case strings.HasPrefix(p, "device:"):
		src.device = strings.TrimPrefix(p, "device:")
		d, x := mmc.Open(src.device, false)
		if x != nil {
			return nil, x
		}
		d.Context = ctx
		s, x := d.Probe()
		if x != nil {
			d.Close()
			return nil, x
		}
		src.close = d.Close
		src.check = func() error { return d.Confirm(s) }
		src.raw, src.bytes = d, s.RecordedBytes()
		if !raw {
			src.v, e = d.ReadProject(s)
			if e == nil && rr {
				src.v, e = preferRockRidge(src.v, d, s.End)
			}
		}
	case strings.EqualFold(filepath.Ext(p), ".dfproj") && !raw:
		src.v, e = disc.LoadProject(ctx, p, progress)
	default:
		st, x := os.Lstat(p)
		if x != nil {
			return nil, x
		}
		if !st.Mode().IsRegular() || st.Size() == 0 || st.Size()%disc.B != 0 || st.Size()/disc.B >= 1<<31 {
			return nil, fmt.Errorf("镜像不是完整的 2048 字节扇区文件")
		}
		f, x := os.Open(p)
		if x != nil {
			return nil, x
		}
		handle, x := f.Stat()
		if x != nil || !os.SameFile(st, handle) {
			f.Close()
			return nil, fmt.Errorf("镜像已变化")
		}
		st = handle
		src.close = f.Close
		src.raw = ctxFile{f, ctx}
		src.bytes = st.Size()
		src.check = func() error {
			now, e := f.Stat()
			if e != nil {
				return e
			}
			pathInfo, err := os.Lstat(p)
			if err != nil || !pathInfo.Mode().IsRegular() || !os.SameFile(pathInfo, st) || !os.SameFile(now, st) || !now.ModTime().Equal(st.ModTime()) || now.Size() != st.Size() {
				return fmt.Errorf("镜像已更改")
			}
			return ctx.Err()
		}
		if !raw {
			end := int(st.Size() / disc.B)
			src.v, e = disc.Open(src.raw, 0, end)
			if e == nil && rr {
				src.v, e = preferRockRidge(src.v, src.raw, end)
			}
		}
	}
	if e != nil {
		src.close()
		return nil, e
	}
	if src.v != nil {
		src.v.Context = ctx
		src.v.Progress = progress
	}
	return src, nil
}
func extract(v *disc.Volume, dst string) error {
	if dst == "" {
		return fmt.Errorf("缺少导出目录")
	}
	dst = filepath.Clean(dst)
	if e := storage.NewPath(dst); e != nil {
		return e
	}
	var total int64
	v.Root.Walk(func(n *disc.Node) {
		if !n.Dir {
			total += int64(n.Size)
		}
	})
	if e := storage.Check(filepath.Dir(dst), total); e != nil {
		return e
	}
	if e := os.Mkdir(dst, 0700); e != nil {
		return e
	}
	m := v.Progress.Start("正在导出文件", total)
	for _, n := range v.Root.Kids {
		if e := n.ExportContext(v.Context, v.R, dst, m); e != nil {
			return fmt.Errorf("导出中止，已完成的文件保留在 %s：%w", dst, e)
		}
	}
	return nil
}
func list(w io.Writer, d *disc.Node, prefix string) error {
	for _, n := range d.Kids {
		p := prefix + n.Name
		if n.Dir {
			p += "/"
		}
		if _, e := fmt.Fprintf(w, "%d\t%s\t%q\n", n.Size, n.Time.Local().Format("2006-01-02 15:04:05 -0700"), p); e != nil {
			return e
		}
		if n.Dir {
			if e := list(w, n, p); e != nil {
				return e
			}
		}
	}
	return nil
}
