package app

import "context"

// Windows locks and dismounts the volume as part of opening the drive.
func UnmountOptical(ctx context.Context, _ string) error { return ctx.Err() }
