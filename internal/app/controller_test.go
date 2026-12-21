package app

import (
	"context"
	"discforge/mmc"
	"errors"
	"testing"
)

type recorder struct {
	calls  string
	cancel context.CancelFunc
}

func (r *recorder) List() []string                     { return []string{"fake"} }
func (r *recorder) Quiet(p string) (*mmc.Drive, error) { r.calls += "Q"; return nil, mmc.ErrNoMedia }
func (r *recorder) Open(p string, w bool) (*mmc.Drive, error) {
	r.calls += "W"
	return nil, errors.New("isolated")
}
func (r *recorder) Mount(p string, b bool) (string, error) { panic("mount") }
func (r *recorder) Release(string) error                   { panic("unexpected eject") }
func (r *recorder) PrepareWrite(_ context.Context, p string) error {
	r.calls += "R"
	if r.cancel != nil {
		r.cancel()
	}
	return nil
}
func (r *recorder) Session(_ context.Context, p string) (string, error) { panic("mount") }
func TestControllerQuietAndRelease(t *testing.T) {
	r := &recorder{}
	c := Controller{r, r}
	c.Scan("fake", true)
	c.Scan("missing", false)
	if _, _, _, e := c.Scan("fake", false); e != mmc.ErrNoMedia || r.calls != "Q" {
		t.Fatal(e, r.calls)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	r.cancel = stop
	if _, e := c.Exclusive(ctx, "fake"); e != context.Canceled || r.calls != "QR" {
		t.Fatal(e, r.calls)
	}
	r.cancel = nil
	c.Exclusive(context.Background(), "fake")
	c.Mounts = nil
	c.Exclusive(context.Background(), "fake")
	if r.calls != "QRRWW" {
		t.Fatal(r.calls)
	}
}
