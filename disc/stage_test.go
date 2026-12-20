package disc

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStageRollbackAndDiscard(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "目录")
	if e := os.Mkdir(dir, 0755); e != nil {
		t.Fatal(e)
	}
	for _, a := range []string{"替换", "新增"} {
		if e := os.WriteFile(filepath.Join(dir, a), []byte("new"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	v := New("ISO", "光盘")
	old := &Node{Name: "替换", Size: 1, Ext: []Extent{{88, 1}}}
	d := &Node{Dir: true, Name: "目录", Kids: []*Node{old, {Name: "原有"}}}
	v.Root.Kids = []*Node{d}
	if v.Root.Stage([]string{dir, dir}) == nil || len(d.Kids) != 2 || d.Find("替换") != old {
		t.Fatal("failed transaction leaked")
	}
	if e := v.Root.Stage([]string{dir}); e != nil {
		t.Fatal(e)
	}
	if len(d.Kids) != 3 || d.Find("替换").Original != old || len(v.Root.Changes()) != 1 {
		t.Fatal("bad merge")
	}
	a := v.Clone()
	v.Root.Discard(d)
	if len(d.Kids) != 2 || d.Find("替换") != old || v.Root.Pending() || !a.Root.Pending() {
		t.Fatal("did not restore original")
	}
}
func TestAmbiguousHistory(t *testing.T) {
	q := New("ISO", "X")
	makeNode := func(name string) *Node { return &Node{Name: name, Size: 123, Ext: []Extent{{99, 123}}} }
	q.Root.Kids = []*Node{makeNode("A~1.doc")}
	r := New("ISO", "Y")
	r.Root.Kids = []*Node{makeNode("A.doc"), makeNode("B.doc")}
	if q.Recover([]*Volume{r}) != 0 {
		t.Fatal("ambiguous name accepted")
	}
}
func TestMaxNameAndOddSession(t *testing.T) {
	v := New("ISO", "1234567890123456")
	a := strings.Repeat("测", 85)
	if e := v.Root.Folder(a); e != nil {
		t.Fatal(e)
	}
	var b bytes.Buffer
	if e := v.Build(&b, 151, 10000); e != nil {
		t.Fatal(e)
	}
	if b.Len()%(16*B) != 0 {
		t.Fatal("alignment")
	}
	q, e := OpenISO(bytes.NewReader(append(make([]byte, 151*B), b.Bytes()...)), 151)
	if e != nil || q.Root.Find(a) == nil {
		t.Fatal("round trip", e)
	}
}
func TestMixedSessionsRead(t *testing.T) {
	v := New("UDF", "A")
	v.Root.Folder("UDF目录")
	var b bytes.Buffer
	if e := v.Build(&b, 0, 65536); e != nil {
		t.Fatal(e)
	}
	end := b.Len() / B
	x := New("ISO", "B")
	x.Root.Folder("ISO目录")
	if e := x.Build(&b, end, 65536); e != nil {
		t.Fatal(e)
	}
	assertActiveSession(t, b.Bytes(), []int{0, end}, "ISO", "ISO目录", "UDF目录", func(i, l int) (int, error) { return end, nil })
	q, e := ReadSessions(bytes.NewReader(b.Bytes()), []int{0, end}, b.Len()/B, func(i, l int) (int, error) { return end, nil })
	if e != nil || !q.Mixed || q.Partial || len(q.Root.Kids) != 2 || q.CheckAppend() == nil {
		t.Fatal(q, e)
	}
}
func TestRockRidgeContinuation(t *testing.T) {
	q := New("ISO", "Test")
	name := strings.Repeat("长", 85)
	if e := q.Root.Folder(name); e != nil {
		t.Fatal(e)
	}
	var b bytes.Buffer
	if e := q.Build(&b, 0, 4096); e != nil {
		t.Fatal(e)
	}
	b.Bytes()[17*B] = 255
	r, e := OpenISO(bytes.NewReader(b.Bytes()), 0)
	if e != nil || r.Root.Find(name) == nil {
		t.Fatal("missing Rock Ridge name", e)
	}
}

// A DVD+R with an ISO session followed by a UDF partition. VDS and
// partition starts are absolute LBAs. File entries are partition-relative.
func TestISOBeforeUDF(t *testing.T) {
	const start = 2256
	first := New("ISO", "first")
	first.Root.Folder("旧目录")
	var b bytes.Buffer
	if e := first.Build(&b, 0, 65536); e != nil {
		t.Fatal(e)
	}
	b.Write(make([]byte, start*B-b.Len()))
	v := New("UDF", "last")
	p := filepath.Join(t.TempDir(), "后写入.txt")
	if e := os.WriteFile(p, []byte("latest"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := v.Root.Add(p); e != nil {
		t.Fatal(e)
	}
	var tail bytes.Buffer
	if e := v.Build(&tail, 0, 65536); e != nil {
		t.Fatal(e)
	}
	for _, at := range []int{96, 97, 98, 99, 100, 101, 128, 240, 241, 242, 243, 244, 245, 256} {
		q := tail.Bytes()[at*B:]
		q = q[:16+h(q, 10)]
		shift := func(i int) { w(q, i, u(q, i)+start) }
		switch h(q, 0) {
		case 2:
			shift(20)
			shift(28)
		case 5:
			shift(188)
		case 6:
			shift(436)
		case 7:
			for i := 28; i < len(q); i += 8 {
				shift(i)
			}
		}
		tag(q, h(q, 0), start+at)
	}
	b.Write(tail.Bytes())
	assertActiveSession(t, b.Bytes(), []int{0, start}, "UDF", "后写入.txt", "旧目录", nil)
	data := bytes.NewReader(b.Bytes())
	q, e := ReadSessions(data, []int{0, start}, b.Len()/B, nil)
	if e != nil || q.Writable() || !q.Mixed || q.Partial || q.Root.Find("旧目录") == nil || q.Root.Find("后写入.txt") == nil {
		t.Fatal(q, e)
	}
	var payload bytes.Buffer
	if e = q.Root.Find("后写入.txt").Stream(data, &payload); e != nil || payload.String() != "latest" {
		t.Fatal(e, payload.String())
	}
}

func assertActiveSession(t *testing.T, raw []byte, starts []int, kind, kept, history string, recorded func(int, int) (int, error)) {
	t.Helper()
	end := len(raw) / B
	q, e := ReadProject(bytes.NewReader(raw), starts, end, recorded)
	if e != nil || q.HistoryTrack() != 2 || q.Mixed || !q.Writable() || q.Format != kind || q.Root.Find(kept) == nil || q.Root.Find(history) != nil {
		t.Fatal("unexpected active session", e, q)
	}
	if e = q.CheckMedium(starts, end, recorded); e != nil {
		t.Fatal(e)
	}
	if q.CheckMedium(starts, end+1, recorded) == nil {
		t.Fatal("end change accepted")
	}
	if e = q.Root.Folder("本次追加"); e != nil {
		t.Fatal(e)
	}
	checkSavedSession(t, q, "本次追加", history)
	f, e := os.CreateTemp(t.TempDir(), "session")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	next := end + 2048
	if e = q.Prepare(f, next, 65536); e != nil {
		t.Fatal(e)
	}
	part, e := os.ReadFile(f.Name())
	if e != nil {
		t.Fatal(e)
	}
	combined := make([]byte, next*B)
	copy(combined, raw)
	combined = append(combined, part...)
	latest, e := ReadProject(bytes.NewReader(combined), append(starts, next), len(combined)/B, recorded)
	if e != nil || latest.HistoryTrack() != 3 || latest.Format != kind || latest.Root.Find(kept) == nil || latest.Root.Find(history) != nil || latest.Root.Find("本次追加") == nil {
		t.Fatal("failed to reopen", latest, e)
	}
	view, x := OpenHistory(bytes.NewReader(combined), append(starts, next), len(combined)/B)
	if x != nil || view.Format != kind || view.Root.Find("本次追加") == nil || view.Root.Find(history) != nil {
		t.Fatal("selected mixed history track reopened wrong directory", kind, x)
	}
	if kind == "UDF" {
		var buf bytes.Buffer
		if e = latest.Root.Find(kept).Stream(latest.R, &buf); e != nil || buf.String() != "latest" {
			t.Fatal("payload changed", e)
		}
	}
}
func TestAmbiguousLast(t *testing.T) {
	var b bytes.Buffer
	for i := 0; i < 2; i++ {
		v := New("ISO", "test")
		if e := v.Build(&b, i*320, 65536); e != nil {
			t.Fatal(e)
		}
	}
	raw := b.Bytes()
	copy(raw[(320+20)*B+1:], "NSR03")
	v, e := ReadProject(bytes.NewReader(raw), []int{0, 320}, 640, nil)
	if e != nil || v.Writable() || v.HistoryTrack() != 0 || v.CheckMedium([]int{0, 320}, 640, nil) == nil {
		t.Fatal("ambiguous bridge accepted", e)
	}
}

func TestAttachRecordedDiscAfterDrop(t *testing.T) {
	for _, fs := range []string{"ISO", "UDF"} {
		t.Run(fs, func(t *testing.T) {
			old := New(fs, "disc")
			local := New("ISO", "project")
			add := func(v *Volume, data string) {
				dir := filepath.Join(t.TempDir(), "目录")
				if err := os.Mkdir(dir, 0755); err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"相同.txt", data} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if err := v.Root.Stage([]string{dir}); err != nil {
					t.Fatal(err)
				}
			}
			add(old, "recorded")
			add(local, "pending")
			if err := local.Root.Folder("empty"); err != nil {
				t.Fatal(err)
			}
			var image bytes.Buffer
			if err := old.Build(&image, 0, 65536); err != nil {
				t.Fatal(err)
			}
			end := image.Len() / B
			base, err := Open(bytes.NewReader(image.Bytes()), 0, end)
			if err != nil {
				t.Fatal(err)
			}
			out, count, err := base.WithPending(local)
			if err != nil || count != 1 || out.Format != fs || out.Label != "disc" || out.Root.Find("empty") == nil {
				t.Fatal(err, count)
			}
			if base.Root.Pending() || len(base.Root.Find("目录").Kids) != 2 || local.Root.Find("目录").Find("相同.txt") == nil {
				t.Fatal("input changed")
			}
			checkContent := func(v *Volume) {
				t.Helper()
				dir := v.Root.Find("目录")
				for name, want := range map[string]string{"recorded": "recorded", "pending": "pending", "相同.txt": "recorded", "相同 (2).txt": "pending"} {
					var data bytes.Buffer
					if dir == nil || dir.Find(name) == nil || dir.Find(name).Stream(v.R, &data) != nil || data.String() != want {
						t.Fatalf("bad merge %s", name)
					}
				}
			}
			checkContent(out)
			// Write a new session to memory and verify both versions survive.
			var session bytes.Buffer
			if err := out.Build(&session, end, 65536); err != nil {
				t.Fatal(err)
			}
			image.Write(session.Bytes())
			last, err := ReadProject(bytes.NewReader(image.Bytes()), []int{0, end}, image.Len()/B, func(i, x int) (int, error) { return end, nil })
			if err != nil {
				t.Fatal(err)
			}
			checkContent(last)
		})
	}
}
func TestAttachRejectsOtherReaders(t *testing.T) {
	recorded := New("ISO", "disc")
	recorded.End = 500
	for _, v := range []*Volume{recorded, {Root: &Node{Dir: true}, R: bytes.NewReader(nil)}, {Root: &Node{Dir: true, Kids: []*Node{{Name: "other", Mounted: true, Source: "x"}}}}} {
		if out, _, err := recorded.WithPending(v); err == nil || out != nil {
			t.Fatal("accepted nonlocal source")
		}
	}
}
