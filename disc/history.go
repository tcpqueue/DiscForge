package disc

import (
	"fmt"
	"io"
)

// OpenHistory opens the last selected track. The caller supplies the track
// starts up through that selection and its recorded end. A markerless VAT
// continuation can refer back to the nearest UDF partition, never to an
// arbitrary earlier physical directory.
func OpenHistory(r io.ReaderAt, starts []int, end int) (*Volume, error) {
	if e := checkTrackRange(starts, end); e != nil {
		return nil, e
	}
	last := len(starts) - 1
	start := starts[last]
	cache := signatureCache{}
	for i := last; i >= 0; i-- {
		iso, udf, e := cache.scan(r, starts[i:i+1])
		if e != nil {
			return nil, e
		}
		if i == last && iso {
			if udf {
				// The selected bridge has two views of one track. Apply the
				// same UDF preference and partial fallback as normal browsing.
				return cache.readSessions(r, starts[last:], end, nil)
			}
			return OpenISOAt(r, start, end)
		}
		if udf {
			v, e := OpenUDFAt(r, starts[i], end)
			if e != nil {
				return nil, e
			}
			if i == last || v.HasVAT() && v.v.base < start {
				return v, nil
			}
			break
		}
		if iso {
			break
		}
	}
	return nil, fmt.Errorf("%w：不能确认所选轨道的目录，已停止回退", ErrCorruptMetadata)
}
