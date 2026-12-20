package disc

import (
	"fmt"
	"io"
)

// A bridge presents the same files twice. Split histories instead need
// independent roots. Never synthesize a writable session from partial views.
func ReadSessions(r io.ReaderAt, starts []int, end int, recorded func(int, int) (int, error)) (*Volume, error) {
	return signatureCache{}.readSessions(r, starts, end, recorded)
}
func (cache signatureCache) readSessions(r io.ReaderAt, starts []int, end int, recorded func(int, int) (int, error)) (*Volume, error) {
	if len(starts) == 0 {
		return nil, fmt.Errorf("没有数据轨道")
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
	udfEnd := end
	if lastI > lastU {
		if recorded == nil {
			return nil, fmt.Errorf("无法确认 UDF 的记录末端")
		}
		before := lastU
		for j := lastU + 1; j < lastI; j++ {
			iso, _, e := cache.scan(r, []int{starts[j]})
			if e != nil {
				return nil, e
			}
			if iso {
				break
			}
			before = j
		}
		var e error
		udfEnd, e = recorded(before, starts[before])
		if e != nil {
			udfEnd = 0
		}
	}
	var ud, is *Volume
	var ue, ie error
	if udfEnd > starts[lastU] && udfEnd <= end {
		ud, ue = OpenUDFAt(r, starts[lastU], udfEnd)
	}
	if ue != nil {
		ud = nil
	}
	if lastI < 0 {
		if ud == nil && ue == nil {
			return nil, fmt.Errorf("无法确认 UDF 目录")
		}
		if ue != nil {
			return nil, ue
		}
		if lastU != len(starts)-1 && ud.v.plain {
			ud.Partial = true
		}
		ud.enableMastered(starts)
		return ud, nil
	}
	if lastI == lastU && ud != nil {
		ud.Mixed, ud.bridge = true, true
		return ud, nil
	}
	is, ie = OpenISO(r, starts[lastI])
	if ie == nil && (is.End <= starts[lastI] || is.End > end) {
		ie = fmt.Errorf("%w：ISO 会话长度异常", ErrCorruptMetadata)
	}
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
		return is, is.MergeOther(ud)
	}
	return ud, ud.MergeOther(is)
}
