package app

import (
	"context"
	"discforge/internal/transfer"
	"sync"
)

// Each background operation gets its own Task. Cancel and the irreversible
// phase transitions share a mutex so a consent dialog cannot race the writer.
type Task struct {
	mu            sync.Mutex
	ctx           context.Context
	cancel        context.CancelFunc
	phase         transfer.Phase
	deviceChanged bool
}

func Start(parent context.Context, p transfer.Phase) *Task {
	ctx, c := context.WithCancel(parent)
	return &Task{ctx: ctx, cancel: c, phase: p, deviceChanged: touchesMedium(p)}
}

func touchesMedium(p transfer.Phase) bool {
	return p == transfer.Writing || p == transfer.Maintenance || p == transfer.Finalizing
}

// CanWaitHidden is deliberately conservative. Never let a stalled post-write
// verification make the operator think it is safe to eject or power off.
func (t *Task) CanWaitHidden() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ctx.Err() != nil && !t.deviceChanged && t.phase != transfer.Idle
}
func (t *Task) Context() context.Context { return t.ctx }
func (t *Task) Phase() transfer.Phase    { t.mu.Lock(); defer t.mu.Unlock(); return t.phase }
func (t *Task) Enter(p transfer.Phase) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e := t.ctx.Err(); e != nil {
		return e
	}
	t.deviceChanged = t.deviceChanged || touchesMedium(p)
	t.phase = p
	return nil
}
func (t *Task) Cancel(observed transfer.Phase) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if observed != t.phase || t.phase == transfer.Idle || t.phase == transfer.Finalizing {
		return false
	}
	t.cancel()
	return true
}
func (t *Task) Finish() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.phase = transfer.Idle
	t.cancel()
}
