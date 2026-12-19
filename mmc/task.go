package mmc

import (
	"discforge/internal/transfer"
	"fmt"
)

func (d *Drive) enter(phase transfer.Phase) error {
	if err := transfer.Err(d.Context); err != nil {
		return err
	}
	if d.OnPhase != nil {
		return d.OnPhase(phase)
	}
	return nil
}

// Stop only between complete packets. Never close an incomplete session,
// publish a partial directory, or report an interrupted track as successful.
func (d *Drive) checkpoint(written bool) error {
	if e := transfer.Err(d.Context); e != nil {
		if !written {
			return e
		}
		if err := d.flush(); err != nil {
			return fmt.Errorf("写入中止且同步失败，介质可能已损坏：%w", err)
		}
		return fmt.Errorf("写入中止，已同步缓存。介质可能已部分写入，请重新检查：%w", e)
	}
	return nil
}
