package disc

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func checkSavedSession(t *testing.T, v *Volume, visible, hidden string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "out.iso")
	interopOK(t, v.Save(file))
	f, err := os.Open(file)
	interopOK(t, err)
	defer f.Close()
	st, err := f.Stat()
	interopOK(t, err)
	end := int(st.Size() / B)
	a, e := Open(f, 0, end)
	interopOK(t, e)
	b, e := ReadSessions(f, []int{0}, end, nil)
	interopOK(t, e)
	for _, q := range []*Volume{a, b} {
		if q.Format != v.Format || q.UDFRevision() != v.UDFRevision() || q.Recovered() || q.Partial || q.Mixed || q.Root.Find(visible) == nil || q.Root.Find(hidden) != nil {
			t.Fatalf("stale saved session %s, expected %s with %q", q.FormatName(), v.FormatName(), visible)
		}
	}
}
func TestResaveMastered(t *testing.T) {
	for _, rev := range []int{0x102, 0x150} {
		t.Run(RevisionName(rev), func(t *testing.T) {
			v := New("UDF", "test")
			interopOK(t, v.SetUDFRevision(rev))
			interopOK(t, v.Root.Folder("old"))
			var buf bytes.Buffer
			interopOK(t, v.Build(&buf, 0, 65536))
			q, e := ReadProject(bytes.NewReader(buf.Bytes()), []int{0}, buf.Len()/B, nil)
			interopOK(t, e)
			if !q.MasteredSession() || !q.Root.Remove("old") {
				t.Fatal("fixture")
			}
			interopOK(t, q.Root.Folder("new"))
			checkSavedSession(t, q, "new", "old")
		})
	}
}
func TestResidualUDFAnchor(t *testing.T) {
	v := New("UDF", "old")
	interopOK(t, v.SetUDFRevision(0x102))
	var buf bytes.Buffer
	interopOK(t, v.Build(&buf, 0, 65536))
	x := New("ISO", "current")
	interopOK(t, x.Root.Folder("new"))
	start := buf.Len() / B
	interopOK(t, x.Build(&buf, start, 65536))
	raw := buf.Bytes()
	copy(raw[16*B:19*B], raw[(start+16)*B:])
	q, e := Open(bytes.NewReader(raw), 0, len(raw)/B)
	interopOK(t, e)
	if q.Format != "ISO" || q.Root.Find("new") == nil {
		t.Fatal("old UDF shadows ISO")
	}
}
