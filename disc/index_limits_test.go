package disc

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDraftIndexLimits(t *testing.T) {
	parse := func(ctx context.Context, r *strings.Reader) (idx draftIndex, err error) {
		defer caught(&err)
		idx = decodeDraftIndex(ctx, r)
		return
	}
	const root = `{"Parent":-1,"Dir":true}`
	const one = `{"Entries":[` + root + `],"Label":"{档案}","Revision":0,"Format":"ISO"}`
	idx, e := parse(nil, strings.NewReader(one))
	if e != nil || len(idx.Entries) != 1 || !idx.Entries[0].Dir || idx.Label != "{档案}" {
		t.Fatal(idx, e)
	}
	for _, bad := range []string{
		`{"Entries":null}`, `{"Entries":[]}`, `{"Entries":[null]}`,
		`{"Entries":[{}],"Entries":[{}]}`, one + one, one + "!",
		`{"Entries":[` + strings.Repeat("{},", maxDraftEntries) + `{}]}`,
	} {
		if _, e := parse(nil, strings.NewReader(bad)); e == nil {
			t.Fatal("invalid index accepted")
		}
	}
	r := strings.NewReader(`{"Entries":[null,` + strings.Repeat("null,", 4096) + `null]}`)
	if _, e = parse(nil, r); e == nil || r.Len() < 16384 {
		t.Fatal("did not reject at first null", r.Len(), e)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, e = parse(ctx, strings.NewReader(one)); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

func TestSharedUDFTreeReadLimit(t *testing.T) {
	ext := make([]Extent, 128)
	for i := range ext {
		ext[i] = Extent{100 + i, B}
	}
	q, ad := chainFile(efe(5, 5, 1, 17, len(ext)*B, 1, time.Now(), nil, nil, 0), ext, 0, 0, 0, 0x201)
	src := &countedDisc{Reader: bytes.NewReader(ad), bad: -1}
	r := &udfTreeReader{ReaderAt: src, remaining: 2}
	// Charge a short metadata read for one complete sector.
	if _, e := r.ReadAt(make([]byte, 1), 0); e != nil {
		t.Fatal(e)
	}
	readFile := func() (err error) {
		defer caught(&err)
		v := vat{limit: 1000, recordedEnd: 1000, extentBudget: 1000}
		v.payload(r, q, &Node{}, 0)
		return
	}
	if e := readFile(); e != nil {
		t.Fatal(e)
	}
	if e := readFile(); e == nil || src.requests != 2 || r.remaining != 0 {
		t.Fatal("unexpected extra read", e, src.requests, r.remaining)
	}
}
