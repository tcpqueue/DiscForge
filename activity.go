package main

import (
	"context"
	"discforge/disc"
	"discforge/internal/app"
	"discforge/internal/transfer"
	"discforge/mmc"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gen2brain/iup-go/iup"
)

// Only these fields indicate progress. A new rate sample by itself must
// never postpone the stalled-drive warning.
type progressValue struct {
	stage             string
	done, total, oneX int64
}

type progressState struct {
	progressValue
	rate app.Rate
}

// Sample before coalescing UI updates, so a slow redraw cannot change the rate.
func (p *progressState) update(now time.Time, stage string, done, total, oneX int64) {
	next := progressValue{stage: stage, done: done, total: total, oneX: oneX}
	if p.progressValue == next {
		return
	}
	p.rate.Update(now, done, done == 0 || p.stage != stage || p.total != total || p.oneX != oneX)
	p.progressValue = next
}

var (
	activity, sidePanel, moreButton, taskRow, cancelTask H
	running                                              *app.Task
	closing, hiddenWait                                  bool
	stopRequested                                        time.Time
	taskID                                               uint64
	taskStart                                            time.Time
	current                                              progressState
	pendingProgress                                      struct {
		sync.Mutex
		state progressState
	}
)

// Only the worker publishes counters. Redraw on the UI thread at most
// once per timer tick, even when the worker writes thousands of blocks.
func reportProgress(stage string, done, total int64) {
	reportWriteProgress(stage, done, total, 0)
}

func reportWriteProgress(stage string, done, total, oneX int64) {
	pendingProgress.Lock()
	pendingProgress.state.update(time.Now(), stage, done, total, oneX)
	pendingProgress.Unlock()
}

func exportBytes(nodes []*disc.Node) int64 {
	var total int64
	for _, node := range nodes {
		node.Walk(func(n *disc.Node) {
			if !n.Dir {
				total += int64(n.Size)
			}
		})
	}
	return total
}
func exportMeter(nodes []*disc.Node) *disc.Meter {
	return disc.Progress(reportProgress).Start("正在读取并导出文件", exportBytes(nodes))
}

func taskControls(active bool) {
	for _, h := range []H{sidePanel, toolsRow, moreButton, bottomPanel, drive, label, format, primary, copyTo} {
		enable(h, active)
	}
	visible(taskRow, !active)
	visible(activity, !active)
	if !active {
		visible(bar, false)
		visible(usage, false)
		visible(capacityRow, false)
		primary.SetAttribute("TITLE", "任务进行中").SetAttribute("BGCOLOR", theme.disabled).SetAttribute("FGCOLOR", muted)
		visible(hint, false)
		files.SetAttribute("CURSOR", "ARROW")
	}
	iup.Refresh(win)
	redraw()
}

func bindWrite(d *mmc.Drive) {
	d.Context = running.Context()
	d.OnPhase = running.Enter
	d.Progress = reportProgress
	d.WriteProgress = reportWriteProgress
}
func requestStop(closeAfter bool) {
	if running == nil {
		return
	}
	phase := running.Phase()
	if dragging {
		if running.Cancel(phase) {
			stopRequested = time.Now()
		}
		closing = closing || closeAfter
		return
	}
	if phase == transfer.Finalizing {
		if closeAfter && confirm("光驱正在收尾，不能中断。完成后关闭窗口吗？") {
			closing = true
		}
		return
	}
	if running.Context().Err() != nil {
		if closeAfter {
			closing = true
			if !hiddenWait && time.Since(stopRequested) >= 15*time.Second && running.CanWaitHidden() && modalDepth == 0 {
				if confirm("系统仍未返回。关闭窗口并在后台等待清理吗？程序会在操作返回后退出。") && resetOK() {
					hiddenWait = true
					iup.SetGlobal("LOCKLOOP", "YES")
					iup.Hide(win)
				} else {
					closing = false
				}
			}
		}
		return
	}
	if phase == transfer.Writing {
		if alarm(title, "停止写入可能损坏盘片或留下未关闭会话。将在完整记录块之间停止并同步缓存。", "继续写入", "停止写入", "") != 2 {
			return
		}
	} else if phase == transfer.Maintenance {
		warn := "这只停止等待，光驱可能仍在擦除或格式化。请勿断电、退盘或重复操作。"
		if waitingBackground {
			warn = "这只停止等待，光驱可能仍在后台格式化。请勿断电、退盘或重复操作。"
		}
		if alarm(title, warn, "继续等待", "停止等待", "") != 2 {
			return
		}
	} else if closeAfter && !confirm("取消当前任务，等待清理完成后关闭窗口吗？") {
		return
	}
	if !running.Cancel(phase) {
		notify("任务阶段已变化，请重新确认。")
		return
	}
	stopRequested = time.Now()
	closing = closeAfter
	notify("正在停止，请等待当前操作返回…")
}
func finishClose() {
	if closing && !busy {
		closing = false
		if hiddenWait {
			iup.SetGlobal("LOCKLOOP", "NO")
			hiddenWait = false
			iup.ExitLoop()
		} else if resetOK() {
			iup.ExitLoop()
		}
	}
}
func beginTask(status string) {
	busy = true
	running = app.Start(context.Background(), transfer.Reading)
	vol.Context = running.Context()
	if d, ok := reader.(*mmc.Drive); ok {
		d.Context = vol.Context
	}
	cancelTask.SetAttribute("TITLE", "取消")
	enable(cancelTask, true)
	taskID++
	taskStart = time.Now()
	current = progressState{}
	current.update(taskStart, status, 0, 0, 0)
	pendingProgress.Lock()
	pendingProgress.state = current
	pendingProgress.Unlock()
	vol.Progress = reportProgress
	notify(status)
	footer.SetAttribute("TITLE", "")
	taskControls(false)
}

func endTask() {
	running.Finish()
	running = nil
	vol.Context = nil
	if d, ok := reader.(*mmc.Drive); ok {
		d.Context = nil
	}
	busy = false
	taskControls(true)
}

func dispatchJobs() {
	// Avoid monopolising the message loop, including during native dialogs.
drain:
	for i := 0; i < 8 && modalDepth == 0; i++ {
		select {
		case fn := <-jobs:
			fn()
		default:
			break drain
		}
	}
	if modalDepth != 0 {
		return
	}
	if busy {
		updateActivity()
		return
	}
	poll()
	if !last.IsZero() && time.Since(last) > 7*time.Second {
		footer.SetAttribute("TITLE", "")
		last = time.Time{}
	}
}

func updateActivity() {
	pendingProgress.Lock()
	p := pendingProgress.state
	pendingProgress.Unlock()
	changed := current.progressValue != p.progressValue
	changedStage := current.stage != p.stage
	current = p
	if changed {
		if changedStage {
			notify(p.stage)
			if empty() {
				redraw()
			}
		}
		last = time.Now()
		footer.SetAttribute("TITLE", "")
	}
	if running != nil && running.CanWaitHidden() && time.Since(stopRequested) >= 15*time.Second {
		footer.SetAttribute("TITLE", "仍在等待系统响应。再次关闭窗口可在后台清理。")
	} else if time.Since(last) > 90*time.Second {
		footer.SetAttribute("FGCOLOR", theme.danger).SetAttribute("TITLE", "超过 90 秒未更新进度，请检查设备，写入时请勿断电。")
	}
	if running != nil {
		phase := running.Phase()
		title := "取消"
		if phase == transfer.Maintenance {
			title = "停止等待"
		}
		if phase == transfer.Finalizing {
			title = "收尾中"
		}
		if running.Context().Err() != nil {
			title = "正在停止"
		}
		if cancelTask.GetAttribute("TITLE") != title {
			cancelTask.SetAttribute("TITLE", title)
		}
		enable(cancelTask, phase != transfer.Finalizing && running.Context().Err() == nil)
	}
	iup.Update(activity)
}

func (p progressState) detail(now time.Time, elapsed string, fits func(string) bool) string {
	n := p.done
	if n > p.total {
		n = p.total
	}
	pct := fmt.Sprintf("%d%%", n*100/p.total)
	if p.total == 65536 && (strings.Contains(p.stage, "格式化") || strings.Contains(p.stage, "擦除")) {
		if s := pct + "    " + elapsed; fits(s) {
			return s
		}
		return pct
	}
	if rate, eta := p.rate.Estimate(now, n, p.total); rate > 0 {
		speed := app.WriteSpeed(rate, p.oneX)
		if speed == "" {
			speed = size(int(rate)) + "/s"
		}
		short := pct + "    " + speed
		if eta > 0 {
			s := int(eta / time.Second)
			full := short + fmt.Sprintf("    剩余约 %02d:%02d:%02d", s/3600, s/60%60, s%60)
			if fits(full) {
				return full
			}
		}
		if fits(short) {
			return short
		}
		if p.oneX > 0 && fits(speed) {
			return speed
		}
	} else if s := fmt.Sprintf("%s / %s    %s      %s", size(int(n)), size(int(p.total)), pct, elapsed); fits(s) {
		return s
	}
	return pct
}

func (p progressState) fittingDetail(h H, w int, elapsed string) string {
	return p.detail(time.Now(), elapsed, func(s string) bool {
		dw, _ := iup.DrawGetTextSize(h, s)
		return dw+px(175) <= w
	})
}

func paintProgress(h H, _, _ float64) int {
	iup.DrawBegin(h)
	defer iup.DrawEnd(h)
	w, height := iup.DrawGetSize(h)
	box(h, 0, 0, w, height, paper)
	if !busy || w < 1 {
		return iup.DEFAULT
	}
	elapsed := time.Since(taskStart)
	seconds := int(elapsed / time.Second)
	detail := fmt.Sprintf("已用 %02d:%02d", seconds/60, seconds%60)
	trackH := px(5)
	y := height - trackH
	box(h, 0, y, w, trackH, edge)
	if current.total > 0 {
		n := current.done
		if n > current.total {
			n = current.total
		}
		detail = current.fittingDetail(h, w, detail)
		box(h, 0, y, int(int64(w)*n/current.total), trackH, accent)
	} else {
		// The drive supplies no percentage for discovery, flushing or closing.
		// Bounce a segment rather than implying forward progress.
		t := int(elapsed.Milliseconds() % 2400)
		if t > 1200 {
			t = 2400 - t
		}
		box(h, t*(w-w/5)/1200, y, w/5, trackH, accent)
	}
	h.SetAttribute("DRAWTEXTALIGNMENT", "ARIGHT")
	dw, _ := iup.DrawGetTextSize(h, detail)
	dw += px(6)
	caption(h, detail, w-dw, 0, dw, px(24), muted)
	h.SetAttribute("DRAWTEXTALIGNMENT", "ALEFT")
	caption(h, current.stage, 0, 0, w-dw-px(10), px(24), blueText)
	return iup.DEFAULT
}
