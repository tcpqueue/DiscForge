package disc

import (
	"bytes"
	"testing"
)

func TestAuditMixedSessionBeyondTrack(t *testing.T) {
	// A prior ISO must not claim sectors already in the next UDF track.
	var b bytes.Buffer
	iso := New("ISO", "first")
	interopOK(t, iso.Root.Folder("first"))
	interopOK(t, iso.Build(&b, 0, 4096))
	start := b.Len() / B
	v := New("UDF", "last")
	interopOK(t, v.SetUDFRevision(0x102))
	// Create an independent whole-volume layout for the later session.
	v.v = &vat{revision: 0x102, plain: true, base: 288, identity: map[*Node]int{v.Root: 0}, master: &mastered102{next: 16}}
	interopOK(t, v.Root.Folder("last"))
	interopOK(t, v.Build(&b, start, 8192))
	raw := b.Bytes()
	for _, at := range []int{16, 17} {
		both(raw[at*B:], 80, start+1)
	}
	q, e := ReadSessions(bytes.NewReader(raw), []int{0, start}, len(raw)/B, nil)
	if e != nil {
		t.Fatal(e)
	}
	if !q.Partial || q.Root.Find("first") != nil || q.Root.Find("last") == nil {
		t.Fatal("trusted ISO crossing next track")
	}
}
func TestAuditHistoryRejectsStaleFallback(t *testing.T) {
	v := New("UDF", "old")
	interopOK(t, v.SetUDFRevision(0x102))
	interopOK(t, v.Root.Folder("old"))
	var b bytes.Buffer
	interopOK(t, v.Build(&b, 0, 8192))
	next := b.Len() / B
	b.Write(make([]byte, 320*B))
	// A failed latest track must not be presented as a different generation.
	q, e := OpenHistory(bytes.NewReader(b.Bytes()), []int{0, next}, b.Len()/B)
	if e == nil || q != nil {
		t.Fatal("stale root from another track")
	}
}
func TestAuditHistoryISOLimit(t *testing.T) {
	v := New("ISO", "older")
	var b bytes.Buffer
	interopOK(t, v.Build(&b, 0, 8192))
	if _, e := OpenHistory(bytes.NewReader(b.Bytes()), []int{0}, b.Len()/B-1); e == nil {
		t.Fatal("ISO crossed the selected track")
	}
}

func TestAuditBridgeUnknownTail(t *testing.T) {
	v := New("UDF", "bridge")
	interopOK(t, v.SetUDFRevision(0x102))
	var b bytes.Buffer
	interopOK(t, v.Build(&b, 0, 8192))
	start := b.Len() / B
	copy(b.Bytes()[19*B+1:], "CD001")
	b.Write(make([]byte, 320*B))
	q, e := ReadSessions(bytes.NewReader(b.Bytes()), []int{0, start}, b.Len()/B, nil)
	if e == nil && (!q.Partial || q.CanMasterUDF()) {
		t.Fatal("missing final session accepted as a complete bridge")
	}
}
