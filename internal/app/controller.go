package app

import (
	"context"
	"discforge/mmc"
)

type Devices interface {
	List() []string
	Open(string, bool) (*mmc.Drive, error)
	Quiet(string) (*mmc.Drive, error)
}
type Native struct{}

func (Native) List() []string                            { return mmc.Drives() }
func (Native) Open(p string, w bool) (*mmc.Drive, error) { return mmc.Open(p, w) }
func (Native) Quiet(p string) (*mmc.Drive, error)        { return mmc.OpenQuiet(p) }

type Mounts interface {
	Mount(string, bool) (string, error)
	Release(string) error
	PrepareWrite(context.Context, string) error
	Session(context.Context, string) (string, error)
}
type Controller struct {
	Devices
	Mounts
}

// Scan does not open a drive for a paths-only poll or request privileges.
// The caller owns any returned handle even on failure, and can distinguish
// missing authorization from an opened drive reporting no medium.
func (c Controller) Scan(p string, pathsOnly bool) (paths []string, d *mmc.Drive, s mmc.Status, err error) {
	paths = c.List()
	if pathsOnly || p == "" {
		return
	}
	for _, path := range paths {
		if path != p {
			continue
		}
		d, err = c.Quiet(p)
		if err == nil {
			err = d.Ready()
		}
		if err == nil {
			s, err = d.Probe()
		}
		break
	}
	return
}

// PrepareWrite is only for a confirmed operation on the target drive.
func (c Controller) PrepareWrite(ctx context.Context, p string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.Mounts != nil {
		if err := c.Mounts.PrepareWrite(ctx, p); err != nil {
			return err
		}
	} else if _, native := c.Devices.(Native); native {
		// The CLI has no GUI-managed mounts.
		if err := UnmountOptical(ctx, p); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// Exclusive releases mounts before opening a writable handle. Callers
// re-probe media and check the saved target under the new handle.
func (c Controller) Exclusive(ctx context.Context, p string) (*mmc.Drive, error) {
	if e := c.PrepareWrite(ctx, p); e != nil {
		return nil, e
	}
	return c.Open(p, true)
}
