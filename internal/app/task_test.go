package app

import (
	"context"
	"discforge/internal/transfer"
	"sync"
	"testing"
)

func TestCancelledReadCanWaitHidden(t *testing.T) {
	for _, p := range []transfer.Phase{transfer.Reading, transfer.Exporting, transfer.Staging, transfer.Verifying, transfer.Writing, transfer.Finalizing, transfer.Maintenance} {
		job := Start(context.Background(), transfer.Reading)
		if job.Enter(p) != nil || job.Enter(transfer.Verifying) != nil || job.CanWaitHidden() || !job.Cancel(transfer.Verifying) {
			t.Fatal(p)
		}
		want := p == transfer.Reading || p == transfer.Staging || p == transfer.Exporting || p == transfer.Verifying
		if job.CanWaitHidden() != want || job.Enter(transfer.Writing) == nil {
			t.Fatal(p)
		}
		job.Finish()
		if job.CanWaitHidden() {
			t.Fatal("closed job")
		}
	}
}

func TestCancellationCannotCrossWriteOrCommitBarrier(t *testing.T) {
	for i := 0; i < 200; i++ {
		job := Start(context.Background(), transfer.Staging)
		var stopped, entered bool
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); stopped = job.Cancel(transfer.Staging) }()
		go func() { defer wg.Done(); entered = job.Enter(transfer.Writing) == nil }()
		wg.Wait()
		if stopped == entered {
			t.Fatal(stopped, entered)
		}
		if entered {
			if job.Enter(transfer.Finalizing) != nil || job.Cancel(transfer.Finalizing) || job.Cancel(transfer.Writing) {
				t.Fatal("commit interrupted")
			}
			if job.Enter(transfer.Verifying) != nil || !job.Cancel(transfer.Verifying) {
				t.Fatal("verify")
			}
		}
		if job.Context().Err() == nil || job.Enter(transfer.Writing) == nil {
			t.Fatal("resumed after cancel")
		}
		job.Finish()
		if job.Phase() != transfer.Idle {
			t.Fatal("did not finish")
		}
	}
}
