package transfer

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
)

func TestCopyAndThrottle(t *testing.T) {
	in := bytes.NewReader(make([]byte, bufferSize+13))
	if err := CopyN(context.Background(), io.Discard, in, bufferSize+12); err != nil || in.Len() != 1 {
		t.Fatal(err, in.Len())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := CopyN(ctx, io.Discard, in, 1); !errors.Is(err, context.Canceled) || in.Len() != 1 {
		t.Fatal(err)
	}
	var s Sampler
	const limit = 50 << 30
	n := 0
	for i := int64(0); i <= limit; i += 32 << 10 {
		if s.Due(i, limit) {
			n++
		} else if i == 0 || i == limit {
			t.Fatal(i)
		}
	}
	if n < 2 || n > 4000 {
		t.Fatal(n)
	}
	t.Log(n, "reports for 50 GiB")
}
