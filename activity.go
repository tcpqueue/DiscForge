package main

import (
	"discforge/disc"
	"fmt"
	"sync"
	"time"

	"github.com/gen2brain/iup-go/iup"
)

type progressState struct {
	stage       string
	done, total int64
}

var (
	activity, sidePanel, moreButton H
	taskID                          uint64
	taskStart                       time.Time
	current                         progressState
	pendingProgress                 struct {
		sync.Mutex
		state progressState
	}
)

// Only the worker publishes counters. Redraw on the UI thread at most
// once per timer tick, even when the worker writes thousands of blocks.
func reportProgress(stage string, done, total int64) {
	pendingProgress.Lock()
	pendingProgress.state = progressState{stage, done, total}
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
	visible(activity, !active)
	if !active {
		visible(bar, false)
		visible(usage, false)
		visible(capacityRow, false)
		primary.SetAttribute("TITLE", "任务进行中").SetAttribute("BGCOLOR", "234 237 241").SetAttribute("FGCOLOR", "103 114 130")
		visible(hint, false)
		files.SetAttribute("CURSOR", "ARROW")
	}
	iup.Refresh(win)
	redraw()
}

func beginTask(status string) {
	busy = true
	taskID++
	taskStart = time.Now()
	current = progressState{stage: status}
	post(status)
	vol.Progress = reportProgress
	notify(status)
	footer.SetAttribute("TITLE", "")
	taskControls(false)
}

func endTask() {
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
	if current != p {
		changedStage := current.stage != p.stage
		current = p
		if changedStage {
			notify(p.stage)
			if empty() {
				redraw()
			}
		}
		last = time.Now()
		footer.SetAttribute("TITLE", "")
	}
	if time.Since(last) > 90*time.Second {
		footer.SetAttribute("FGCOLOR", "190 45 30").SetAttribute("TITLE", "超过 90 秒未更新进度，请检查设备，写入时请勿断电。")
	}
	iup.Update(activity)
}

func paintProgress(h H, _, _ float64) int {
	iup.DrawBegin(h)
	defer iup.DrawEnd(h)
	w, height := iup.DrawGetSize(h)
	box(h, 0, 0, w, height, white)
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
		detail = fmt.Sprintf("%s / %s    %d%%      %s", size(int(n)), size(int(current.total)), n*100/current.total, detail)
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
