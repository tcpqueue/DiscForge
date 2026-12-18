package disc

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func interopOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func interopSample(t *testing.T, name string, b []byte) {
	t.Helper()
	if dir := os.Getenv("DF_INTEROP"); dir != "" {
		interopOK(t, os.WriteFile(filepath.Join(dir, name+".iso"), b, 0600))
	}
}

// 40-byte parent + 44 children of 44 bytes each + one variable length
// entry leaves a gap of 4, 8 or 12 bytes in the first directory block.
func TestInteropFIDBoundary(t *testing.T) {
	for _, layout := range []string{"session", "vat", "random", "mirror"} {
		for _, gap := range []int{4, 8, 12} {
			name := fmt.Sprintf("%s-%d", layout, gap)
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				file := filepath.Join(dir, "data")
				interopOK(t, os.WriteFile(file, []byte("keep"), 0600))
				v := New("UDF", "Boundary")
				rev := map[string]int{"session": 0x102, "vat": 0x201, "random": 0x250, "mirror": 0x260}[layout]
				interopOK(t, v.SetUDFRevision(rev))
				add := func(s string) { n, e := v.Root.Add(file); interopOK(t, e); n.Name = s }
				for i := 0; i < 44; i++ {
					add(fmt.Sprintf("f%03d", i))
				}
				long := strings.Repeat("x", 33-gap)
				add(long)
				add("z-after")
				var raw []byte
				switch layout {
				case "random":
					f, e := os.CreateTemp(dir, "stage")
					interopOK(t, e)
					p, e := v.PrepareRandomUDF(f, 0, 1024)
					interopOK(t, e)
					interopOK(t, f.Truncate(1024*B))
					for _, at := range []int{256, 1024 - 257, 1023} {
						_, e = f.WriteAt(p.Anchor(at), int64(at*B))
						interopOK(t, e)
					}
					interopOK(t, f.Close())
					raw, e = os.ReadFile(f.Name())
					interopOK(t, e)
				case "mirror":
					path := filepath.Join(dir, "master.iso")
					interopOK(t, v.MasterUDF(path))
					var e error
					raw, e = os.ReadFile(path)
					interopOK(t, e)
				default:
					var b bytes.Buffer
					interopOK(t, v.Build(&b, 0, 4096))
					raw = b.Bytes()
				}
				p := bytes.Index(raw, cs("f000"))
				if p < 78 {
					t.Fatal("missing directory")
				}
				root := raw[p-78:]
				for off, i := 0, 0; i < 47; i++ {
					fid := root[off:]
					if off%B > B-16 {
						t.Fatalf("FID %d tag straddles block at %d", i, off)
					}
					iu := h(fid, 36)
					size := (38 + iu + int(fid[19]) + 3) &^ 3
					if !good(fid[:size]) || h(fid, 10)+16 != size || h(fid, 0) != 257 {
						t.Fatalf("FID CRC or length %d at %d mod=%d head=%x", i, p, p%B, fid[:40])
					}
					if iu != 0 && (iu < 32 || iu%4 != 0 || !bytes.HasPrefix(fid[39:], []byte("*DiscForge"))) {
						t.Fatalf("non-standard implementation use length %d", iu)
					}
					off += size
				}
				q, e := OpenUDF(bytes.NewReader(raw), len(raw)/B)
				interopOK(t, e)
				if len(q.Root.Kids) != 46 || q.Root.Find("z-after") == nil || q.Root.Find(long) == nil {
					t.Fatal("lost directory entries")
				}
				interopSample(t, name, raw)
			})
		}
	}
}

func vatFixture(t *testing.T) []byte {
	path := filepath.Join(t.TempDir(), "keep")
	interopOK(t, os.WriteFile(path, []byte("correct"), 0600))
	v := New("UDF", "Snapshot")
	_, e := v.Root.Add(path)
	interopOK(t, e)
	var raw bytes.Buffer
	interopOK(t, v.Build(&raw, 0, 4096))
	return raw.Bytes()
}

// A short AD inherits the partition of its ICB. The virtual address
// deliberately differs from the physical address of the file.
func TestInteropVirtualShortAD(t *testing.T) {
	raw := vatFixture(t)
	n := len(raw) / B
	q, e := OpenUDF(bytes.NewReader(raw), n)
	interopOK(t, e)
	node := q.Root.Find("keep")
	id := len(q.v.mapping)
	addr := node.Ext[0].LBA - q.v.base
	fe := raw[q.v.loc(node.id, 1)*B:]
	s(fe, 34, 0)
	w(fe, 212, 8)
	w(fe, 220, id)
	clearBytes(fe[224:B])
	tag(fe[:224], 266, node.id)
	for _, at := range []int{n - 2, n - 1} {
		vat := raw[at*B:]
		size := u(vat, 56)
		w(vat, 216+size, addr)
		for _, i := range []int{56, 64, 212} {
			w(vat, i, size+4)
		}
		tag(vat[:216+size+4], 266, at-q.v.base)
	}
	got, e := OpenUDF(bytes.NewReader(raw), n)
	interopOK(t, e)
	var out bytes.Buffer
	interopOK(t, got.Root.Find("keep").Stream(got.R, &out))
	if out.String() != "correct" {
		t.Fatalf("read wrong data %x instead of mapped extent", out.Bytes())
	}
	interopSample(t, "short-ad", raw)
}

func TestInteropRecovery(t *testing.T) {
	for _, kind := range []string{"anchor", "metadata-anchor", "metadata-conflict", "metadata-single", "vds", "metadata-file", "metadata-body", "both-vds", "both-mirrors", "short-crc", "wrong-tag", "fid-crc", "damaged-vat"} {
		t.Run(kind, func(t *testing.T) {
			raw := vatFixture(t)
			if strings.Contains(kind, "meta") || kind == "both-mirrors" {
				v, e := OpenUDF(bytes.NewReader(raw), len(raw)/B)
				interopOK(t, e)
				v.v.revision = 0x250
				file := filepath.Join(t.TempDir(), "master.iso")
				interopOK(t, v.MasterUDF(file))
				raw, e = os.ReadFile(file)
				interopOK(t, e)
			}
			n := len(raw) / B
			sector := func(i int) []byte { return raw[i*B:][:B] }
			reject := false
			switch kind {
			case "anchor", "metadata-anchor", "metadata-conflict", "metadata-single":
				sector(256)[20] ^= 1
				if kind == "metadata-single" {
					sector(n - 1)[20] ^= 1
					reject = true
				}
				if kind == "metadata-conflict" {
					a := sector(n - 1)
					a[20] ^= 1
					tag(a[:512], 2, n-1)
					reject = true
				}
			case "vds":
				sector(97)[216] ^= 1
			case "both-vds":
				sector(97)[216] ^= 1
				sector(241)[216] ^= 1
				reject = true
			case "metadata-file":
				sector(272)[27] ^= 1
			case "metadata-body", "both-mirrors":
				sector(272 + u(sector(272), 220))[400] ^= 1
				if kind == "both-mirrors" {
					mirror := u(sector(97), 490)
					sector(272 + u(sector(272+mirror), 220))[400] ^= 1
					reject = true
				}
			case "short-crc", "fid-crc":
				q, e := OpenUDF(bytes.NewReader(raw), n)
				interopOK(t, e)
				b := sector(q.v.loc(q.v.root, 1))
				if kind == "short-crc" {
					tag(b[:16], 266, q.v.root)
				} else {
					tag(b[216:216+16], 257, q.v.root)
					tag(b[:216+u(b, 212)], 266, q.v.root)
				}
				reject = true
			case "wrong-tag":
				b := sector(272)
				tag(b[:512], 256, 71)
				reject = true
			case "damaged-vat":
				sector(n - 1)[27] ^= 1
				reject = true
			}
			q, e := OpenUDF(bytes.NewReader(raw), n)
			if reject {
				if e == nil {
					t.Fatal("corrupt directory accepted")
				}
				return
			}
			interopOK(t, e)
			verify := func() (err error) {
				defer caught(&err)
				verifyTree(q.Root, q, q.R, q.Progress)
				return nil
			}
			if verify() == nil {
				t.Fatal("recovered directory accepted as a clean write")
			}
			if !q.Recovered() || q.Writable() || q.CheckAppend() == nil || q.Root.Find("keep") == nil {
				t.Fatal("expected read-only recovery")
			}
			var out bytes.Buffer
			interopOK(t, q.Root.Find("keep").Stream(q.R, &out))
			if out.String() != "correct" {
				t.Fatal("recovery payload")
			}
		})
	}
}

// The old writer could add fewer than 32 bytes before a name. Keep
// accepting these on read so existing media can be exported.
func TestInteropOldPadding(t *testing.T) {
	for _, gap := range []int{4, 8, 12} {
		raw := vatFixture(t)
		n := len(raw) / B
		q, e := OpenUDF(bytes.NewReader(raw), n)
		interopOK(t, e)
		fe := raw[q.v.loc(q.v.root, 1)*B:][:B]
		size := u(fe, 212)
		fid := fe[216+40 : 216+size+gap]
		copy(fid[38+gap:], fid[38:len(fid)-gap])
		clearBytes(fid[38 : 38+gap])
		s(fid, 36, gap)
		tag(fid, 257, q.v.root)
		for _, i := range []int{56, 64, 212} {
			w(fe, i, size+gap)
		}
		tag(fe[:216+size+gap], 266, q.v.root)
		got, e := OpenUDF(bytes.NewReader(raw), n)
		interopOK(t, e)
		if got.Root.Find("keep") == nil {
			t.Fatal("lost legacy file", gap)
		}
	}
}

func TestInteropFragmentedMapping(t *testing.T) {
	v := vat{base: 10, limit: 100, recordedEnd: 110, mapping: []int{3, 4, 19, 7, 8}, extentBudget: 3}
	b := make([]byte, 224)
	w(b, 56, 4*B+17)
	w(b, 212, 8)
	w(b, 216, 4*B+17)
	tag(b, 266, 0)
	n := new(Node)
	v.payload(nil, b, n, 1)
	expected := []Extent{{13, 2 * B}, {29, B}, {17, B + 17}}
	if len(n.Ext) != len(expected) {
		t.Fatal(n.Ext)
	}
	for i, x := range expected {
		if n.Ext[i] != x {
			t.Fatal(n.Ext)
		}
	}
}
