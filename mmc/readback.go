package mmc

const sampleInterval = (1 << 20) / B

type payloadRange struct{ start, end int }
type payloadRanges []payloadRange

func (r *Recording) notePayload(start, count int) {
	if count > sampleInterval {
		r.payload = append(r.payload, payloadRange{start, start + count})
	}
}

// Only a staged track with writer-supplied file positions may be sampled.
// Imported UDF, raw images and sequential sessions always use normal verification.
func (d *Drive) samples(r *Recording) payloadRanges {
	if !d.QuickVerify || r == nil || !r.target.Random() || r.target.ForeignUDF() {
		return nil
	}
	return r.payload
}
func (p payloadRanges) name() string {
	if len(p) > 0 {
		return "正在快速校验目录和抽检文件"
	}
	return "正在回读校验光盘"
}

// Verification walks packets in order. Always read the first and last
// packet touching each file, every MiB boundary, and anything not strictly
// inside a large file, including all metadata and inter-file padding.
func (p *payloadRanges) required(lba, count int) bool {
	for len(*p) > 0 && (*p)[0].end <= lba {
		*p = (*p)[1:]
	}
	if len(*p) == 0 {
		return true
	}
	file := (*p)[0]
	if lba <= file.start || lba+count >= file.end {
		return true
	}
	return (lba+count-1-file.start)%sampleInterval < count
}
