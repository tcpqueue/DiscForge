package disc

import (
	"fmt"
	"io"
)

func checkTrackRange(starts []int, end int) error {
	if len(starts) == 0 {
		return fmt.Errorf("没有数据轨道")
	}
	for i, start := range starts {
		// Session recognition reads 16 sectors beginning at sector 16.
		if start < 0 || end < 32 || end > 1<<31-1 || start > end-32 || i > 0 && start-starts[i-1] < 32 {
			return fmt.Errorf("%w：数据轨道范围异常", ErrCorruptMetadata)
		}
	}
	return nil
}

// A bridge presents the same files twice. Split histories instead need
// independent roots. Never synthesize a writable session from partial views.
func ReadSessions(r io.ReaderAt, starts []int, end int, recorded func(int, int) (int, error)) (*Volume, error) {
	return signatureCache{}.readSessions(r, starts, end, recorded)
}
func (cache signatureCache) readSessions(r io.ReaderAt, starts []int, end int, recorded func(int, int) (int, error)) (*Volume, error) {
	if e := checkTrackRange(starts, end); e != nil {
		return nil, e
	}
	firstU, lastU, lastI := -1, -1, -1
	for i, start := range starts {
		iso, udf, e := cache.scan(r, []int{start})
		if e != nil {
			return nil, e
		}
		if iso {
			lastI = i
		}
		if udf {
			lastU = i
			if firstU < 0 {
				firstU = i
			}
		}
	}
	if firstU < 0 {
		return cache.open(r, starts[len(starts)-1], end)
	}
	udfEnd, udfLast := end, len(starts)-1
	if lastI > lastU {
		if recorded == nil {
			return nil, fmt.Errorf("无法确认 UDF 的记录末端")
		}
		udfLast = lastU
		for j := lastU + 1; j < lastI; j++ {
			iso, _, e := cache.scan(r, []int{starts[j]})
			if e != nil {
				return nil, e
			}
			if iso {
				break
			}
			udfLast = j
		}
		var e error
		udfEnd, e = recorded(udfLast, starts[udfLast])
		if e != nil {
			udfEnd = 0
		}
	}
	var ud, is *Volume
	var ue, ie error
	if udfEnd > starts[udfLast] && udfEnd <= end && (udfLast+1 == len(starts) || udfEnd <= starts[udfLast+1]) {
		ud, ue = OpenUDFAt(r, starts[lastU], udfEnd)
	}
	if ue != nil {
		ud = nil
	}
	if ud != nil && lastU != udfLast && ud.v.plain {
		// A physical partition cannot explain a later markerless track.
		ud.Partial = true
	}
	if lastI < 0 {
		if ud == nil && ue == nil {
			return nil, fmt.Errorf("无法确认 UDF 目录")
		}
		if ue != nil {
			return nil, ue
		}
		ud.enableMastered(starts)
		return ud, nil
	}
	if lastI == lastU && ud != nil {
		ud.Mixed, ud.bridge = true, true
		return ud, nil
	}
	limit := end
	if lastI+1 < len(starts) {
		limit = starts[lastI+1]
	}
	is, ie = OpenISOAt(r, starts[lastI], limit)
	if ie != nil {
		is = nil
	}
	if is == nil && ud == nil {
		return nil, fmt.Errorf("无法载入目录：ISO %v，UDF %v", ie, ue)
	}
	if is == nil || ud == nil {
		q := is
		if q == nil {
			q = ud
		}
		q.Mixed = true
		q.Partial = true
		return q, nil
	}
	if lastI > lastU {
		is.Partial = ud.Partial || lastI+1 < len(starts)
		return is, is.MergeOther(ud)
	}
	return ud, ud.MergeOther(is)
}
