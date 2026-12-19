package main

import (
	"discforge/disc"
	"discforge/internal/storage"
	"encoding/binary"
	"github.com/gen2brain/iup-go/iup"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unicode/utf16"
)

func dragFile() []byte {
	if busy {
		return nil
	}
	nodes := selectedNodes()
	if len(nodes) == 0 {
		return nil
	}
	// Native drag formats need the paths before this callback returns.
	// Keep dispatching paint and input events while the worker stages them.
	beginTask("正在准备拖出的文件…")
	modalDepth++
	defer func() { modalDepth--; endTask(); refresh(); finishClose() }()
	var dir string
	var lease *storage.Lease
	result := make(chan error, 1)
	go func() {
		var err error
		defer func() {
			if x := recover(); x != nil {
				err = workerError(x)
			}
			result <- err
		}()
		lease, err = storage.LeaseDir(preferences.Stage)
		if err == nil {
			dir, err = stageDragAt(nodes, lease.Dir)
		}
	}()
	ticker := time.NewTicker(32 * time.Millisecond)
	defer ticker.Stop()
wait:
	for {
		select {
		case e := <-result:

			if e != nil {
				lease.Close()
				notify(e.Error())
				return nil
			}
			stagedLeases = append(stagedLeases, lease)
			break wait
		case <-ticker.C:
			updateActivity()
			iup.Flush()
		}
	}
	notify("已准备好拖出的文件")
	var paths, uris string
	for _, n := range nodes {
		path := filepath.Join(dir, n.Name)
		paths += path + "\x00"
		u := url.URL{Scheme: "file", Path: path}
		uris += u.String() + "\r\n"
	}
	if runtime.GOOS == "windows" {
		b := make([]byte, 20)
		binary.LittleEndian.PutUint32(b, 20)
		b[16] = 1
		for _, w := range utf16.Encode([]rune(paths + "\x00")) {
			b = append(b, byte(w), byte(w>>8))
		}
		return b
	}
	return []byte(uris)
}

func stageDrag(nodes []*disc.Node) (string, error) {
	base, err := storage.StageDir()
	if err != nil {
		return "", err
	}
	return stageDragAt(nodes, base)
}
func stageDragAt(nodes []*disc.Node, base string) (string, error) {
	if err := ensureSource(); err != nil {
		return "", err
	}
	var err error
	if err = storage.Check(base, exportBytes(nodes)); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(base, "discforge-drag-*")
	if err != nil {
		return "", err
	}
	complete := false
	defer func() {
		if !complete {
			os.RemoveAll(dir)
		}
	}()
	meter := exportMeter(nodes)
	for _, n := range nodes {
		if err = n.ExportContext(vol.Context, vol.R, dir, meter); err != nil {
			return "", err
		}
	}
	complete = true
	return dir, nil
}
