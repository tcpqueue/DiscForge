package cli

import (
	"bytes"
	"discforge/disc"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineCommands(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "a b.txt")
	if e := os.WriteFile(source, []byte("abc"), 0600); e != nil {
		t.Fatal(e)
	}
	run := func(success bool, args ...string) string {
		var out, err bytes.Buffer
		rc, handled := Run(args, &out, &err)
		if !handled || (rc == 0) != success {
			t.Fatalf("%q %d: %s", args, rc, err.String())
		}
		return out.String()
	}
	for _, format := range []string{"iso", "udf1.02", "udf1.50", "udf2.00", "udf2.01", "udf2.50", "udf2.60"} {
		path := filepath.Join(dir, format+".iso")
		run(true, "iso", "--format", format, "--out", path, source)
		if !strings.Contains(run(true, "ls", path), "a b.txt") {
			t.Fatal("listing")
		}
		run(true, "verify", path)
		run(true, "verify", "--against", path, path)
		dst := path + ".files"
		run(true, "extract", path, dst)
		b, e := os.ReadFile(filepath.Join(dst, "a b.txt"))
		if e != nil || string(b) != "abc" {
			t.Fatal(e)
		}
		sums := path + ".sums"
		run(true, "sum", path, sums)
		run(true, "verify", "--manifest", sums, path)
		run(false, "sum", path, sums)
		run(false, "extract", path, dst)
		run(false, "iso", "--out", path, source)
	}
	draft := filepath.Join(dir, "test.dfproj")
	q := disc.New("ISO", "TEST")
	if _, e := q.Root.Add(source); e != nil {
		t.Fatal(e)
	}
	if e := q.SaveProject(draft); e != nil {
		t.Fatal(e)
	}
	run(true, "verify", draft)
	run(false, "verify", "--manifest", "", draft)
	run(false, "verify", "--against", "", draft)
	run(false, "burn", "--image", "", "--yes", "--target", "DO-NOT-OPEN", source)
	bad := filepath.Join(dir, "invalid.iso")
	if e := os.WriteFile(bad, make([]byte, disc.B), 0600); e != nil {
		t.Fatal(e)
	}
	run(false, "ls", bad)
	run(false, "burn", "--target", "DO-NOT-OPEN", source)
	run(false, "burn", "--test-write", "--final", "--target", "DO-NOT-OPEN", "--yes", source)
	run(false, "copy", "--target", "SAME", "--yes", "device:SAME")
	run(false, "iso", "--format", "udf2.30", "--out", filepath.Join(dir, "bad"), source)
}
