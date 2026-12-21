package disc

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"testing"
)

// This is a synthetic genisoimage -udf -J -R image. The stock image is
// read-only. Simulate a write-once partition only on an in-memory copy.
func bridgeFixture(t *testing.T, writable bool) []byte {
	t.Helper()
	f, e := os.Open("testdata/iso-bridge.iso.gz")
	interopOK(t, e)
	defer f.Close()
	z, e := gzip.NewReader(f)
	interopOK(t, e)
	defer z.Close()
	raw, e := io.ReadAll(io.LimitReader(z, 1<<20))
	interopOK(t, e)
	if len(raw) != 432*B {
		t.Fatal("invalid fixture")
	}
	if !writable {
		return raw
	}
	// genisoimage stamps a different volume-set ID on its reserve PVD.
	copy(raw[48*B:49*B], raw[32*B:33*B])
	tag102(raw[48*B:48*B+512], 1, 48)
	for _, pos := range []int{34, 50} {
		pd := raw[pos*B : pos*B+512]
		w(pd, 184, 2)
		tag102(pd, 5, pos)
		l := raw[(pos+1)*B:][:446]
		l[242] = 0
		tag102(l, 6, pos+1)
	}
	fs := raw[257*B:][:512]
	fs[442] = 0
	tag102(fs, 256, 0)
	return raw
}
func bridgeLength(i, start int) (int, error) {
	if i != 0 || start != 0 {
		return 0, io.ErrUnexpectedEOF
	}
	return 432, nil
}
func TestBridgeAppend(t *testing.T) {
	raw := bridgeFixture(t, true)
	end := len(raw) / B
	r := bytes.NewReader(raw)
	iso, e := openBridge(r, 0, end)
	interopOK(t, e)
	if iso.Label != "BRIDGE" {
		t.Fatal("wrong volume")
	}
	q, e := ReadDirectory(r, []int{0}, end, bridgeLength, true)
	interopOK(t, e)
	if !q.BridgeAppend() || !q.Writable() || q.HistoryTrack() != 1 || q.CheckAppend() == nil {
		t.Fatal("missing sequential permission or image append enabled")
	}
	interopOK(t, q.Root.Folder("新增"))
	interopOK(t, q.CheckMedium([]int{0}, end, bridgeLength))
	if q.CheckMedium([]int{0}, end, nil) == nil || q.CheckMedium([]int{0}, end+1, bridgeLength) == nil {
		t.Fatal("missing proof")
	}
	detached, e := q.Standalone()
	interopOK(t, e)
	if detached.BridgeAppend() || detached.bridge || detached.bridgeKey != [32]byte{} {
		t.Fatal("copied bridge permission")
	}
	start := end + 64
	f, e := os.CreateTemp(t.TempDir(), "stage")
	interopOK(t, e)
	defer f.Close()
	interopOK(t, q.PrepareTrack(f, start, 4096, 16))
	st, e := f.Stat()
	interopOK(t, e)
	after, e := ReadProject(joined{r, f, int64(start) * B}, []int{0, start}, start+int(st.Size()/B), bridgeLength)
	interopOK(t, e)
	if after.HistoryTrack() != 2 || after.BridgeAppend() || !after.Writable() || after.Root.Find("新增") == nil || after.Root.Find("first.txt") == nil {
		t.Fatal("missing append")
	}
	var data bytes.Buffer
	interopOK(t, after.Root.Find("first.txt").Stream(after.R, &data))
	if data.String() != "Known bridge data" {
		t.Fatal("old bytes changed")
	}
	original, e := OpenUDFAt(r, 0, end)
	interopOK(t, e)
	if original.Root.Find("新增") != nil || original.Root.Find("first.txt") == nil {
		t.Fatal("old UDF overwritten")
	}
	// The original metadata fingerprint must be rechecked independently
	// of any project edits, even if both roots still match.
	raw[16*B+9] ^= 1
	if q.CheckMedium([]int{0}, end, bridgeLength) == nil {
		t.Fatal("stale bridge")
	}
}
func TestBridgeRefusals(t *testing.T) {
	for _, fault := range []string{"protected", "no-toc", "wrong-end", "missing-reserve", "recovered", "missing-anchor", "open", "soft-protect", "file-set-protect", "read-only", "name", "extent", "partial", "bad-primary", "no-terminator", "stale"} {
		t.Run(fault, func(t *testing.T) {
			raw := bridgeFixture(t, fault != "protected")
			end := len(raw) / B
			recorded := bridgeLength
			switch fault {
			case "no-toc":
				recorded = nil
			case "wrong-end":
				recorded = func(int, int) (int, error) { return end - 1, nil }
			case "missing-reserve":
				raw[51*B+30] ^= 1
			case "recovered":
				raw[35*B+30] ^= 1
			case "missing-anchor":
				raw[(end-1)*B+17] ^= 1
			case "open":
				li := raw[64*B:][:134]
				w(li, 28, 0)
				tag102(li, 9, 64)
			case "soft-protect":
				for _, i := range []int{35, 51} {
					l := raw[i*B:][:446]
					l[242] = 2
					tag102(l, 6, i)
				}
			case "file-set-protect":
				fs := raw[257*B:][:512]
				fs[442] = 1
				tag102(fs, 256, 0)
			case "read-only":
				for _, i := range []int{34, 50} {
					d := raw[i*B:][:512]
					w(d, 184, 1)
					tag102(d, 5, i)
				}
			case "bad-primary":
				raw[16*B+158] = 0
			case "no-terminator":
				raw[18*B] = 1
			case "stale":
				raw[16*B+87] ^= 1
			case "partial":
				raw[17*B+158] = 0
			case "name", "extent":
				pos := bytes.Index(raw, wide("first.txt"))
				if pos < 33 {
					t.Fatal("Joliet")
				}
				if fault == "name" {
					raw[pos+1]++
				} else {
					both(raw[pos-33:], 2, 280)
				}
			}
			r := bytes.NewReader(raw)
			q, e := ReadProject(r, []int{0}, end, recorded)
			if e == nil && (q.BridgeAppend() || q.Writable() || q.CheckMedium([]int{0}, end, recorded) == nil) {
				t.Fatal("unsafe bridge allowed")
			}
		})
	}
}
