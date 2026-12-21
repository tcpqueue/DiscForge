package disc

import (
	"fmt"
	"io"
)

// A combined tree is useful for recovery but may include files deliberately
// removed in a later recording. Keep it separate from the append project.
func ReadProject(r io.ReaderAt, starts []int, end int, recorded func(int, int) (int, error)) (*Volume, error) {
	return signatureCache{}.readProject(r, starts, end, recorded)
}
func (cache signatureCache) readProject(r io.ReaderAt, starts []int, end int, recorded func(int, int) (int, error)) (*Volume, error) {
	combined, err := cache.readSessions(r, starts, end, recorded)
	if err != nil || !combined.Mixed || combined.Partial || combined.Recovered() {
		return combined, err
	}
	if starts[0] != 0 || end <= starts[len(starts)-1] {
		return combined, nil
	}
	lastISO, lastUDF := -1, -1
	for i, pos := range starts {
		if i > 0 && pos <= starts[i-1] {
			return combined, nil
		}
		iso, udf, e := cache.scan(r, []int{pos})
		if e != nil {
			return nil, e
		}
		if iso {
			lastISO = i
		}
		if udf {
			lastUDF = i
		}
	}
	if lastISO < 0 || lastUDF < 0 {
		return combined, nil
	}
	last := len(starts) - 1
	var current *Volume
	if lastISO == lastUDF {
		if !combined.bridge || lastISO != last || recorded == nil || (combined.Start == 0 && combined.v.protected) {
			return combined, nil
		}
		n, e := recorded(last, starts[last])
		if e != nil || n != end {
			return combined, nil
		}
		current, err = openBridge(r, starts[last], end)
		if err != nil {
			return combined, nil
		}
	} else if lastISO > lastUDF {
		if lastISO != last {
			return combined, nil
		}
		current, err = OpenISOAt(r, starts[last], end)
		if err != nil || current.End <= starts[last] || current.End > end {
			return combined, nil
		}
	} else {
		current, err = openUDFAt(r, starts[lastUDF], end, true)
		if err != nil {
			return combined, nil
		}
		current.enableMastered(starts)
		// Markerless tracks are accepted only if an actual final VAT is
		// validated against the most recent UDF partition.
		if lastUDF != last && current.v.plain {
			return combined, nil
		}
		if !current.v.plain && (current.v.base < starts[lastUDF]+257 || current.v.base >= end || current.v.base+current.v.limit < end || current.v.next < 16 || !current.v.writableVAT()) {
			return combined, nil
		}
	}
	if !current.Writable() {
		return combined, nil
	}
	current.historyTrack = last + 1
	current.historyEnd = end
	current.historyFormat = current.Format
	return current, nil
}
func (v *Volume) HistoryTrack() int { return v.historyTrack }
func (v *Volume) FormatName() string {
	if v.Format == "ISO" {
		if v.End == 0 {
			return ISORecordingFormat
		}
		name := "ISO9660"
		if v.joliet {
			name += " + Joliet"
		}
		if v.rockRidge {
			name += " + Rock Ridge"
		}
		return name
	}
	name := RevisionName(v.UDFRevision())
	if v.Sparable() {
		name += " Sparable"
	}
	if v.Recovered() {
		return name + " 恢复只读"
	}
	if v.RandomWritable() {
		return name + " 可追加"
	}
	if v.v != nil && v.v.plain && !v.MasteredSession() {
		return name + " 只读"
	}
	if v.HasVAT() {
		return name + " VAT"
	}
	return name
}

// Recheck the actual last session immediately before preparing a mixed
// disc. Neither an arbitrary historical view nor a mounted merge qualifies.
func (v *Volume) CheckMedium(starts []int, end int, recorded func(int, int) (int, error)) error {
	if v.HasVAT() && end != v.End {
		return fmt.Errorf("VAT 记录末尾已变化，请重新读取")
	}
	if v.MasteredSession() && (end != v.End || len(starts) == 0 || v.Start != starts[len(starts)-1]) {
		return fmt.Errorf("当前目录不是最新的完整会话")
	}
	if !v.Writable() || len(starts) == 0 {
		return fmt.Errorf("只读目录或无法确定末次文件系统")
	}
	cache := signatureCache{}
	iso, udf, e := cache.scan(v.R, starts)
	if e != nil {
		return e
	}
	if iso && udf || v.historyTrack != 0 {
		if v.historyTrack != len(starts) || v.historyEnd != end || v.Format != v.historyFormat {
			return fmt.Errorf("混合盘会话已变化，请重新读取")
		}
		q, e := cache.readProject(v.R, starts, end, recorded)
		if e != nil {
			return e
		}
		if q.bridge != v.bridge || q.bridgeKey != v.bridgeKey || q.End != v.End || q.historyTrack != v.historyTrack || q.Format != v.Format || q.Start != v.Start || q.UDFRevision() != v.UDFRevision() || q.HasVAT() != v.HasVAT() || q.MasteredSession() != v.MasteredSession() || !q.Writable() {
			return fmt.Errorf("末次文件系统不明确，已停止写入")
		}
		if v.BridgeAppend() {
			return nil
		}
	} else if (v.Format == "ISO" && !iso) || (v.Format == "UDF" && !udf) {
		return fmt.Errorf("文件系统与原盘不一致")
	}
	return v.checkAppend(cache)
}
