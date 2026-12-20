package storage

import (
	"context"
	"discforge/internal/transfer"
	"io"
	"os"
	"path/filepath"
)

// Output publishes a complete new file with no replacement, even if a second
// process creates the chosen name while the producer runs.
func Output(ctx context.Context, p string, write func(io.Writer) error) error {
	return VerifiedOutput(ctx, p, write, nil)
}

// VerifiedOutput keeps the requested name unavailable until the flushed
// temporary file has passed readback. The verifier reads via ReadAt.
func VerifiedOutput(ctx context.Context, p string, write func(io.Writer) error, verify func(*os.File) error) error {
	if e := NewOutput(p); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(p), ".discforge-output-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if e = write(f); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if verify != nil {
		if e = transfer.Err(ctx); e != nil {
			return e
		}
		if e = verify(f); e != nil {
			return e
		}
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = transfer.Err(ctx); e != nil {
		return e
	}
	return Publish(f.Name(), p)
}
