package app

import (
	"context"
	"discforge/internal/transfer"
	"sync"
	"testing"
)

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
