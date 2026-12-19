package app

import (
	"math"
	"time"
)

// Rate is updated by the UI thread. Each phase has independent throughput.
type Rate struct {
	at     time.Time
	sample int64
	speed  float64
}

func (r *Rate) Update(now time.Time, done int64, reset bool) {
	if reset || r.at.IsZero() || done < r.sample {
		*r = Rate{at: now, sample: done}
		return
	}
	if dt := now.Sub(r.at); dt >= 350*time.Millisecond && done > r.sample {
		instantaneous := float64(done-r.sample) / dt.Seconds()
		if r.speed == 0 {
			r.speed = instantaneous
		} else {
			r.speed += 0.35 * (instantaneous - r.speed)
		}
		r.at, r.sample = now, done
	}
}
func (r Rate) Estimate(now time.Time, done, total int64) (int64, time.Duration) {
	if r.speed <= 0 || done >= total || now.Sub(r.at) > 4*time.Second {
		return 0, 0
	}
	sec := math.Ceil(float64(total-done) / r.speed)
	if sec > 86400*365 {
		return int64(r.speed), 0
	}
	return int64(r.speed), time.Duration(sec) * time.Second
}
