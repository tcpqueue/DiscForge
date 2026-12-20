package disc

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJolietLiteralSuffixLimits(t *testing.T) {
	for _, stem := range []string{strings.Repeat("a", 99), strings.Repeat("a", 100), strings.Repeat("a", 101), strings.Repeat("a", 99) + "😀", strings.Repeat("x", 98) + ".a", strings.Repeat("z", 100) + ";1more"} {
		v := New("ISO", "literal")
		dir := t.TempDir()
		name := stem + ";1"
		path := filepath.Join(dir, name)
		interopOK(t, os.WriteFile(path, []byte("file"), 0600))
		n, e := v.Root.Add(path)
		interopOK(t, e)
		if !strings.HasSuffix(n.Name, ";1") || len(wide(n.Name)) > 202 {
			t.Fatalf("cannot encode %q (%d bytes)", n.Name, len(wide(n.Name)))
		}
		if len(wide(name)) <= 202 && name != n.Name {
			t.Fatal("unnecessary truncation")
		}
		dup, e := v.Root.Add(path)
		interopOK(t, e)
		if dup.Name == n.Name || !strings.Contains(dup.Name, "(2)") {
			t.Fatal(dup.Name)
		}
		draft := filepath.Join(dir, "test.dfproj")
		interopOK(t, v.SaveProject(draft))
		q, e := LoadProject(nil, draft, nil)
		interopOK(t, e)
		out := filepath.Join(dir, "test.iso")
		interopOK(t, q.Save(out))
		data, e := os.ReadFile(out)
		interopOK(t, e)
		reopened, e := OpenISOAt(bytes.NewReader(data), 0, len(data)/B)
		interopOK(t, e)
		if reopened.Root.Find(n.Name) == nil || reopened.Root.Find(dup.Name) == nil {
			t.Fatal("name lost on round trip")
		}
	}
}

func TestJolietLiteralDirectoryAndDraft(t *testing.T) {
	name := strings.Repeat("a", 101) + ";1"
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	interopOK(t, os.Mkdir(path, 0700))
	v := New("ISO", "folder")
	d, e := v.Root.Add(path)
	interopOK(t, e)
	if d.Name != name {
		t.Fatal("directory shortened")
	}
	interopOK(t, v.SaveProject(filepath.Join(dir, "a.dfproj")))
	interopOK(t, v.Save(filepath.Join(dir, "a.iso")))
	f := filepath.Join(dir, "f")
	interopOK(t, os.WriteFile(f, []byte("data"), 0600))
	n, e := v.Root.Add(f)
	interopOK(t, e)
	n.Name = strings.Repeat("b", 101) + ";1"
	if e = v.SaveProject(filepath.Join(dir, "bad.dfproj")); e == nil {
		t.Fatal("saved unwritable name")
	}
}

func TestBridgeHistoryPrefersUDF(t *testing.T) {
	v := New("UDF", "UDF")
	interopOK(t, v.SetUDFRevision(0x102))
	interopOK(t, v.Root.Folder("UDF-only"))
	var b, iso bytes.Buffer
	interopOK(t, v.Build(&b, 0, 8192))
	interopOK(t, New("ISO", "ISO").Build(&iso, 0, 8192))
	raw := b.Bytes()
	copy(raw[28*B:31*B], raw[16*B:19*B])
	copy(raw[16*B:28*B], iso.Bytes()[16*B:28*B])
	r := bytes.NewReader(raw)
	end := len(raw) / B
	_, e := OpenISOAt(r, 0, end)
	interopOK(t, e)
	normal, e := ReadSessions(r, []int{0}, end, nil)
	interopOK(t, e)
	history, e := OpenHistory(r, []int{0}, end)
	interopOK(t, e)
	if normal.Format != "UDF" || history.Format != normal.Format || history.Root.Find("UDF-only") == nil {
		t.Fatal(normal.Format, history.Format)
	}
	// Invalid UDF recognition, but a readable ISO view remains.
	clear(raw[28*B : 29*B])
	history, e = OpenHistory(r, []int{0}, end)
	interopOK(t, e)
	if history.Format != "ISO" || !history.Partial || !history.Mixed {
		t.Fatal("incomplete bridge not protected")
	}
}
