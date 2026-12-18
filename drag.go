package main

import (
	"encoding/binary"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"unicode/utf16"
)

var staged []string

func dragFile() []byte {
	if busy {
		return nil
	}
	if e := ensureSource(); e != nil {
		notify(e.Error())
		return nil
	}
	nodes := selectedNodes()
	if len(nodes) == 0 {
		return nil
	}
	dir, e := os.MkdirTemp("", "discforge-drag-*")
	if e != nil {
		notify(e.Error())
		return nil
	}
	staged = append(staged, dir)
	var paths, uris string
	for _, n := range nodes {
		if e = n.Export(vol.R, dir); e != nil {
			notify(e.Error())
			return nil
		}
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
