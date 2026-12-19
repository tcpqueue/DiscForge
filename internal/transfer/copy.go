// Package transfer supplies bounded buffers and per-operation progress sampling.
package transfer

import (
	"context"
	"io"
	"sync"
	"time"
)

const bufferSize = 512 << 10

var pool = sync.Pool{New: func() any { return new([bufferSize]byte) }}

// CopyN never drains the input past an extent or exposes bytes left in a pooled buffer.
func CopyN(ctx context.Context, w io.Writer, r io.Reader, n int64) error {
	if n < 0 {
		return io.ErrUnexpectedEOF
	}
	if n == 0 {
		return Err(ctx)
	}
	buf := pool.Get().(*[bufferSize]byte)
	defer pool.Put(buf)
	for n > 0 {
		if e := Err(ctx); e != nil {
			return e
		}
		amount := int64(len(buf))
		if n < amount {
			amount = n
		}
		got, e := io.ReadFull(r, buf[:amount])
		if e != nil {
			return e
		}
		if e = Err(ctx); e != nil {
			return e
		}
		wrote, e := w.Write(buf[:got])
		if e != nil {
			return e
		}
		if wrote != got {
			return io.ErrShortWrite
		}
		n -= int64(got)
	}
	return nil
}
func Err(ctx context.Context) error {
	if ctx != nil {
		return ctx.Err()
	}
	return nil
}

// Sampler belongs to one stream. Keep stage boundaries, even for small files.
type Sampler struct {
	last  time.Time
	bytes int64
}

func (s *Sampler) Due(done, total int64) bool {
	if done != 0 && done != total && done >= s.bytes && done-s.bytes < 16<<20 && time.Since(s.last) < 125*time.Millisecond {
		return false
	}
	s.last = time.Now()
	s.bytes = done
	return true
}
