package mmc

import (
	"bytes"
	"discforge/disc"
	"fmt"
	"os"
	"testing"
)

func TestTwoSessions(t *testing.T) {
	for _, kind := range []string{"ISO", "UDF"} {
		t.Run(kind, func(t *testing.T) {
			v := disc.New(kind, "测试")
			dir := t.TempDir()
			name := dir + "/测试.txt"
			os.WriteFile(name, []byte("原数据"), 0600)
			v.Root.Add(name)
			var buf bytes.Buffer
			if e := v.Build(&buf, 0, 65536); e != nil {
				t.Fatal(e)
			}
			end := buf.Len() / B
			next := end + 2048
			disk := append(buf.Bytes(), make([]byte, 2048*B)...)
			closed := false
			d := &Drive{write: true, mock: func(c, b []byte, out bool) error {
				switch c[0] {
				case 0x46:
					b[7] = 27
				case 0x51:
					b[2] = 1
					b[6] = 2
				case 0x43:
					be.PutUint16(b, 18)
					b[6] = 1
					b[14] = 170
					be.PutUint32(b[16:], uint32(end))
				case 0x52:
					if c[5] == 1 {
						be.PutUint32(b[24:], uint32(end))
						return nil
					}
					if c[5] != 255 {
						t.Fatal(c)
					}
					b[2] = 2
					b[6] = 64
					b[7] = 1
					be.PutUint32(b[12:], uint32(next))
					be.PutUint32(b[16:], uint32(65536-next))
				case 0x28:
					off := int(be.Uint32(c[2:])) * B
					copy(b, disk[off:off+len(b)])
				case 0x2a:
					if int(be.Uint32(c[2:]))*B != len(disk) || closed {
						return fmt.Errorf("wrong offset")
					}
					disk = append(disk, b...)
				case 0x35:
				case 0x5b:
					if c[2] == 2 {
						closed = true
					} else if c[2] != 1 || c[5] != 2 {
						t.Fatal(c)
					}
				default:
					t.Fatal(c)
				}
				return nil
			}}
			m, e := d.Probe()
			if e != nil {
				t.Fatal(e)
			}
			q, e := disc.Open(d, m.Start, m.End)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = q.Root.Add(name); e != nil {
				t.Fatal(e)
			}
			f, e := os.CreateTemp(dir, "track")
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			if e = q.Prepare(f, m.Next, m.Next+m.Free); e != nil {
				t.Fatal(e)
			}
			if e = d.Burn(m, f, false, 0, func(string) {}); e != nil {
				t.Fatal(e)
			}
			if !closed || !bytes.Equal(disk[:end*B], buf.Bytes()) {
				t.Fatal("原轨道已变更")
			}
			after, e := disc.Open(d, next, len(disk)/B)
			if e != nil || len(after.Root.Kids) != 2 {
				t.Fatal(e)
			}
			for _, k := range after.Root.Kids {
				var b bytes.Buffer
				if k.Stream(d, &b) != nil || b.String() != "原数据" {
					t.Fatal(k.Name)
				}
			}
		})
	}
}
