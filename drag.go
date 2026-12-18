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
	n := selected()
	if n == nil {
		return nil
	}
	dir, e := os.MkdirTemp("", "discforge-drag-*")
	if e != nil {
		notify(e.Error())
		return nil
	}
	staged = append(staged, dir)
	if e = n.Export(vol.R, dir); e != nil {
		notify(e.Error())
		return nil
	}
	path := filepath.Join(dir, n.Name)
	if runtime.GOOS == "windows" {
		b := make([]byte, 20)
		binary.LittleEndian.PutUint32(b, 20)
		b[16] = 1
		for _, w := range utf16.Encode([]rune(path + "\x00\x00")) {
			b = append(b, byte(w), byte(w>>8))
		}
		return b
	}
	u := url.URL{Scheme: "file", Path: path}
	return []byte(u.String() + "\r\n")
}
