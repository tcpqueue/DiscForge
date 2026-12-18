package main

import (
	"discforge/disc"
	"encoding/binary"
	"fmt"
	"github.com/gen2brain/iup-go/iup"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unicode/utf16"
)

var staged []string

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
	defer func() { modalDepth--; endTask(); refresh() }()
	var dir string
	result := make(chan error, 1)
	go func() {
		var err error
		defer func() {
			if x := recover(); x != nil {
				err = fmt.Errorf("%v", x)
			}
			result <- err
		}()
		dir, err = stageDrag(nodes)
	}()
	next := time.Now()
wait:
	for {
		select {
		case e := <-result:
			if dir != "" {
				staged = append(staged, dir)
			}
			if e != nil {
				notify(e.Error())
				return nil
			}
			break wait
		default:
			if time.Now().After(next) {
				updateActivity()
				next = time.Now().Add(60 * time.Millisecond)
			}
			iup.LoopStep()
			time.Sleep(2 * time.Millisecond)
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
	if err := ensureSource(); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "discforge-drag-*")
	if err != nil {
		return "", err
	}
	meter := exportMeter(nodes)
	for _, n := range nodes {
		if err = n.ExportTo(vol.R, dir, meter); err != nil {
			return dir, err
		}
	}
	return dir, nil
}
