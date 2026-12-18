package disc

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestFileProgress(t *testing.T) {
	dir := t.TempDir()
	payload := bytes.Repeat([]byte("映刻"), 40000)
	path := filepath.Join(dir, "sample")
	if e := os.WriteFile(path, payload, 0600); e != nil {
		t.Fatal(e)
	}
	for _, kind := range []string{"ISO", "UDF"} {
		v := New(kind, "DiscForge")
		node, e := v.Root.Add(path)
		if e != nil {
			t.Fatal(e)
		}
		seen := map[string]int64{}
		v.Progress = func(stage string, n, total int64) {
			if total == 0 {
				return
			}
			if n < seen[stage] || n > total {
				t.Fatal(stage, n, total)
			}
			seen[stage] = n
		}
		file := filepath.Join(dir, kind+".iso")
		if e = v.Save(file); e != nil {
			t.Fatal(e)
		}
		if e = node.ExportTo(nil, t.TempDir(), v.Progress.Start("导出", int64(len(payload)))); e != nil {
			t.Fatal(e)
		}
		for _, label := range []string{"正在生成镜像数据", "正在校验文件内容和目录", "导出"} {
			if seen[label] != int64(len(payload)) {
				t.Fatal(kind, label, seen)
			}
		}
		st, e := os.Stat(file)
		if e != nil || seen["正在保存镜像"] != st.Size() {
			t.Fatal(kind, seen, e)
		}
	}
}
