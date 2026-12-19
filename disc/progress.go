package disc

import (
	"discforge/internal/transfer"
	"io"
)

// Progress reports bytes committed to a stage, never an estimate of the
// whole job. A zero total means the stage has no measurable byte count.
type Progress func(stage string, done, total int64)

func (p Progress) Stage(name string) {
	if p != nil {
		p(name, 0, 0)
	}
}

type Meter struct {
	sampler     transfer.Sampler
	report      Progress
	stage       string
	done, total int64
}

func (p Progress) Start(stage string, total int64) *Meter {
	if p == nil {
		return nil
	}
	p(stage, 0, total)
	return &Meter{report: p, stage: stage, total: total}
}

type tracked struct {
	io.Writer
	meter *Meter
}

func (m *Meter) Track(w io.Writer) io.Writer {
	if m == nil {
		return w
	}
	return tracked{w, m}
}

func (t tracked) Write(b []byte) (int, error) {
	n, err := t.Writer.Write(b)
	m := t.meter
	m.done += int64(n)
	if m.sampler.Due(m.done, m.total) {
		m.report(m.stage, m.done, m.total)
	}
	return n, err
}
