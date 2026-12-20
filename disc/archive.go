package disc

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"discforge/internal/storage"
	"discforge/internal/transfer"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

func CompareSectors(ctx context.Context, a io.ReaderAt, an int64, b io.ReaderAt, bn int64, report Progress) error {
	if an <= 0 || an%B != 0 || an != bn {
		return fmt.Errorf("记录范围不一致或未按 2048 字节对齐（%d / %d 字节）", an, bn)
	}
	const chunk = 512 << 10
	buf := make([]byte, chunk*2)
	m := report.Start("正在逐扇区比对", an)
	for off := int64(0); off < an; {
		if e := transfer.Err(ctx); e != nil {
			return e
		}
		n := int64(chunk)
		if an-off < n {
			n = an - off
		}
		x, y := buf[:n], buf[chunk:chunk+n]
		readAt := func(r io.ReaderAt, p []byte) error {
			got, e := r.ReadAt(p, off)
			if e != nil {
				return e
			}
			if got != len(p) {
				return io.ErrUnexpectedEOF
			}
			return nil
		}
		if e := readAt(a, x); e != nil {
			return fmt.Errorf("读取来源一的扇区 %d 失败：%w", off/B, e)
		}
		if e := readAt(b, y); e != nil {
			return fmt.Errorf("读取来源二的扇区 %d 失败：%w", off/B, e)
		}
		if !bytes.Equal(x, y) {
			for i := range x {
				if x[i] != y[i] {
					return fmt.Errorf("扇区 %d 不一致，扇区内偏移 %d", (off+int64(i))/B, i%B)
				}
			}
		}
		off += n
		if m != nil {
			m.done = off
			if m.sampler.Due(off, an) {
				report(m.stage, off, an)
			}
		}
	}
	return transfer.Err(ctx)
}

// The manifest is an index into an already opened tree, never a list of
// system paths to open. Reject duplicates, omissions and unknown entries.
func (v *Volume) archiveFiles() (map[string]*Node, []string, int64, error) {
	catalog := map[string]*Node{}
	var paths []string
	var total int64
	var visit func(*Node, string) error
	visit = func(d *Node, prefix string) error {
		if e := transfer.Err(v.Context); e != nil {
			return e
		}
		for _, n := range d.Kids {
			name := prefix + n.Name
			if !valid(n.Name) || len(name) > 32768 {
				return fmt.Errorf("不支持的归档路径 %q", name)
			}
			if n.Dir {
				if e := visit(n, name+"/"); e != nil {
					return e
				}
				continue
			}
			if catalog[name] != nil || n.Size < 0 || int64(n.Size) > 1<<62-total {
				return fmt.Errorf("清单项目重复或大小异常 %q", name)
			}
			catalog[name] = n
			paths = append(paths, name)
			total += int64(n.Size)
		}
		return nil
	}
	if e := visit(v.Root, ""); e != nil {
		return nil, nil, 0, e
	}
	if len(paths) == 0 {
		return nil, nil, 0, fmt.Errorf("没有可校验的文件")
	}
	sort.Strings(paths)
	return catalog, paths, total, nil
}
func (v *Volume) manifest(path string, verify bool) (int, error) {
	catalog, paths, total, e := v.archiveFiles()
	if e != nil {
		return 0, e
	}
	expected := map[string]string{}
	if verify {
		st, e := os.Lstat(path)
		if e != nil {
			return 0, e
		}
		if !st.Mode().IsRegular() || st.Size() > 64<<20 {
			return 0, fmt.Errorf("请选择 64 MiB 以内的普通清单文件")
		}
		f, e := os.Open(path)
		if e != nil {
			return 0, e
		}
		defer f.Close()
		info, e := f.Stat()
		if e != nil {
			return 0, e
		}
		if !info.Mode().IsRegular() || !os.SameFile(st, info) || info.Size() != st.Size() || !info.ModTime().Equal(st.ModTime()) {
			return 0, fmt.Errorf("校验清单已变化")
		}
		scan := bufio.NewScanner(io.LimitReader(f, (64<<20)+1))
		for scan.Scan() {
			if e = transfer.Err(v.Context); e != nil {
				return 0, e
			}
			line := scan.Text()
			if len(line) <= 66 || line[64] != ' ' || (line[65] != ' ' && line[65] != '*') {
				return 0, fmt.Errorf("SHA256SUMS 清单格式错误")
			}
			key := strings.TrimPrefix(line[66:], "./")
			if _, e = hex.DecodeString(line[:64]); e != nil || catalog[key] == nil || expected[key] != "" {
				return 0, fmt.Errorf("未知或重复的清单项 %q", key)
			}
			expected[key] = strings.ToLower(line[:64])
		}
		if e = scan.Err(); e != nil {
			return 0, e
		}
		if len(expected) != len(paths) {
			return 0, fmt.Errorf("清单文件数 %d 与项目文件数 %d 不一致", len(expected), len(paths))
		}
	} else {
		var size int64
		for _, path := range paths {
			size += int64(len(path) + 67)
		}
		if size > 64<<20 {
			return 0, fmt.Errorf("清单超过 64 MiB，请分组归档")
		}
	}
	run := func(w io.Writer) error {
		stage := "正在生成 SHA256SUMS"
		if verify {
			stage = "正在校验 SHA256SUMS"
		}
		meter := v.Progress.Start(stage, total)
		for _, name := range paths {
			h := sha256.New()
			if e := catalog[name].StreamContext(v.Context, v.R, meter.Track(h)); e != nil {
				return fmt.Errorf("读取 %q 失败：%w", name, e)
			}
			sum := hex.EncodeToString(h.Sum(nil))
			if verify {
				if sum != expected[name] {
					return fmt.Errorf("SHA-256 不匹配：%s", name)
				}
			} else if _, e := fmt.Fprintf(w, "%s  %s\n", sum, name); e != nil {
				return e
			}
		}
		return transfer.Err(v.Context)
	}
	if verify {
		e = run(nil)
	} else {
		e = storage.VerifiedOutput(v.Context, path, run, func(*os.File) error { return v.beforePublish() })
	}
	if e != nil {
		return 0, e
	}
	return len(paths), nil
}
func (v *Volume) SaveManifest(path string) (int, error)  { return v.manifest(path, false) }
func (v *Volume) CheckManifest(path string) (int, error) { return v.manifest(path, true) }
func (v *Volume) VerifyContents() (int, error) {
	files, paths, total, e := v.archiveFiles()
	if e != nil {
		return 0, e
	}
	meter := v.Progress.Start("正在逐文件检查可读性", total)
	for _, name := range paths {
		if e = files[name].StreamContext(v.Context, v.R, meter.Track(io.Discard)); e != nil {
			return 0, fmt.Errorf("读取 %q 失败：%w", name, e)
		}
	}
	return len(files), transfer.Err(v.Context)
}
