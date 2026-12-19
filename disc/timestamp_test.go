package disc

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 16:05 UTC on the leap day is already 00:05 on March 1 in UTC+08.
var sampleModified = time.Date(2024, 2, 29, 16, 5, 6, 123456000, time.UTC)

func TestReopenedModification(t *testing.T) {
	for _, kind := range []string{"UDF102", "VAT", "Master", "ISO"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "时间.txt")
			if err := os.WriteFile(p, []byte("sample"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(p, sampleModified, sampleModified); err != nil {
				t.Fatal(err)
			}
			v := New("UDF", "time")
			if kind == "ISO" {
				v.Format = "ISO"
			}
			if kind == "UDF102" {
				v.v = &vat{revision: 0x102, plain: true, base: 288, identity: map[*Node]int{v.Root: 0}, master: &mastered102{next: 16}}
			}
			n, err := v.Root.Add(p)
			if err != nil {
				t.Fatal(err)
			}
			want := n.Time.Truncate(time.Microsecond)
			if kind == "ISO" {
				want = n.Time.Truncate(time.Second)
			}
			var data []byte
			if kind == "Master" {
				dst := filepath.Join(dir, "readonly.iso")
				if err = v.MasterUDF(dst); err != nil {
					t.Fatal(err)
				}
				data, err = os.ReadFile(dst)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				var img bytes.Buffer
				if err = v.Build(&img, 0, 65536); err != nil {
					t.Fatal(err)
				}
				data = img.Bytes()
			}
			q, err := Open(bytes.NewReader(data), 0, len(data)/B)
			if err != nil {
				t.Fatal(err)
			}
			k := q.Root.Find("时间.txt")
			if k == nil {
				t.Fatal("missing file")
			}
			t.Logf("source=%s reopened=%s", n.Time.Local().Format(time.RFC3339Nano), k.Time.Local().Format(time.RFC3339Nano))
			if !k.Time.Equal(want) {
				t.Errorf("modification time changed: got %v, want %v", k.Time, want)
			}
			dst := t.TempDir()
			if err := k.Export(q.R, dst); err != nil {
				t.Fatal(err)
			}
			copied, err := os.Stat(filepath.Join(dst, k.Name))
			if err != nil || !copied.ModTime().Equal(want) {
				t.Fatal("transfer timestamp", err)
			}
			if dest := os.Getenv("DF_TIME_SAMPLES"); dest != "" {
				if err := os.WriteFile(filepath.Join(dest, "date-"+kind+".iso"), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestUDFRecordedTime(t *testing.T) {
	for _, tt := range []struct {
		tag, at, zone int
		want          string
	}{
		{261, 84, 0x11e0, "2024-02-29T16:05:06.123456Z"}, // UTC+8
		{266, 92, 0x1eb6, "2024-03-01T05:35:06.123456Z"}, // UTC-5:30
		{261, 84, 0x0000, "2024-03-01T00:05:06.123456Z"},
	} {
		b := make([]byte, B)
		s(b, 0, tt.tag)
		z := b[tt.at:]
		s(z, 0, tt.zone)
		s(z, 2, 2024)
		copy(z[4:], []byte{3, 1, 0, 5, 6, 12, 34, 56})
		if got := udfModified(b).Format(time.RFC3339Nano); got != tt.want {
			t.Errorf("tag %d: %s", tt.tag, got)
		}
		s(z, 0, 0x1801)
		if got := udfModified(b).Local().Format("2006-01-02 15:04:05"); got != "2024-03-01 00:05:06" {
			t.Fatal("unspecified offset", got)
		}
		z[4] = 2
		z[5] = 30
		if !udfModified(b).IsZero() {
			t.Fatal("invalid date normalized")
		}
		s(z, 0, 0x1fff)
		z[5] = 1
		z[11] = 128
		if !udfModified(b).IsZero() {
			t.Fatal("bad fractional field")
		}
	}
}

func TestISORecordedTime(t *testing.T) {
	for _, tt := range []struct {
		zone byte
		want string
	}{
		{32, "2024-02-29T16:05:06Z"}, {234, "2024-03-01T05:35:06Z"}, {0, "2024-03-01T00:05:06Z"},
	} {
		b := []byte{124, 3, 1, 0, 5, 6, tt.zone}
		if got := isoTime(b).Format(time.RFC3339); got != tt.want {
			t.Fatal(got)
		}
	}
	for _, b := range [][]byte{make([]byte, 7), {124, 2, 30, 12, 30, 0, 0}, {124, 1, 1, 12, 30, 0, 60}} {
		if !isoTime(b).IsZero() {
			t.Fatal("invalid ISO date normalized")
		}
	}
	// Both primary ISO and Joliet paths must apply the offset read from disk.
	for _, joliet := range []bool{false, true} {
		v := New("ISO", "TEST")
		if err := v.Root.Folder("DIR"); err != nil {
			t.Fatal(err)
		}
		var img bytes.Buffer
		if err := v.Build(&img, 0, 1024); err != nil {
			t.Fatal(err)
		}
		data := img.Bytes()
		desc := data[16*B:]
		if joliet {
			desc = data[17*B:]
		} else {
			data[17*B] = 255
		}
		dir := data[u(desc, 158)*B:]
		for i := 0; i < 2; i++ {
			dir = dir[int(dir[0]):]
		}
		copy(dir[18:25], []byte{124, 3, 1, 0, 5, 6, 32})
		q, err := OpenISO(bytes.NewReader(data), 0)
		if err != nil || q.Root.Find("DIR") == nil || !q.Root.Find("DIR").Time.Equal(sampleModified.Truncate(time.Second)) {
			t.Fatal("directory offset", joliet, err)
		}
	}
}

func TestRockRidgeModified(t *testing.T) {
	tf := []byte{'T', 'F', 39, 1, 0x83}
	tf = append(tf, append([]byte("2020010112300000"), 0)...)
	tf = append(tf, append([]byte("2024030100050612"), 32)...)
	fields := append([]byte{'N', 'M', 6, 1, 0, 'x'}, tf...)
	var got time.Time
	budget := 4096
	if name := rrInfo(nil, fields, 0, &budget, &got, 0, new(bool)); name != "x" || !got.Equal(sampleModified.Truncate(10*time.Millisecond)) {
		t.Fatal(name, got)
	}
	if !rrModified(tf[:30]).IsZero() {
		t.Fatal("short TF accepted")
	}
	if got := rrModified([]byte{'T', 'F', 12, 1, 2, 124, 3, 1, 0, 5, 6, 32}); !got.Equal(sampleModified.Truncate(time.Second)) {
		t.Fatal(got)
	}
}

func TestVerifyModified(t *testing.T) {
	old := New("ISO", "time")
	old.Root.Kids = []*Node{{Name: "file", Time: sampleModified}}
	q := old.Clone()
	q.Root.Kids[0].Time = q.Root.Kids[0].Time.Truncate(time.Second)
	verifyTree(old.Root, q, nil, nil)
	q.Root.Kids[0].Time = q.Root.Kids[0].Time.Add(time.Hour)
	var err error
	func() { defer caught(&err); verifyTree(old.Root, q, nil, nil) }()
	if err == nil {
		t.Fatal("a shifted timestamp passed read-back verification")
	}
}
