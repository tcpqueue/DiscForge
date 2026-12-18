package disc

import "io"

// A directory scan owns this reader exclusively. Keep up to 1 MiB of
// recently visited metadata and batch sequential reads into one READ(10).
// Never carry sectors into another scan, export, verification or write.
type directoryReader struct {
	source    io.ReaderAt
	end, next int
	slots     [512]struct {
		tag  int // LBA + 1, zero means unused
		data [B]byte
	}
}

func (r *directoryReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off%B != 0 || len(p) == 0 || len(p) > 16*B || off >= int64(r.end)*B {
		return r.source.ReadAt(p, off)
	}
	lba := int(off / B)
	count := blocks(len(p))
	sequential := lba == r.next && lba != 0
	r.next = lba + count
	for i := 0; i < count; i++ {
		slot := &r.slots[(lba+i)%len(r.slots)]
		if slot.tag != lba+i+1 {
			return r.fetch(p, lba, sequential)
		}
		copy(p[i*B:], slot.data[:])
	}
	return len(p), nil
}

func (r *directoryReader) fetch(p []byte, lba int, sequential bool) (int, error) {
	buf := p
	if sequential && len(p) == B && lba+1 < r.end {
		count := r.end - lba
		if count > 16 {
			count = 16
		}
		buf = make([]byte, count*B)
	}
	n, e := r.source.ReadAt(buf, int64(lba)*B)
	// A gap or bad sector outside the requested range must not make
	// readable metadata inaccessible. Cache only complete, successful reads.
	if len(buf) > len(p) && (e != nil || n != len(buf)) {
		buf = p
		n, e = r.source.ReadAt(buf, int64(lba)*B)
	}
	if e != nil {
		return n, e
	}
	if n != len(buf) {
		return n, io.ErrUnexpectedEOF
	}
	for i := 0; i < n/B; i++ {
		slot := &r.slots[(lba+i)%len(r.slots)]
		copy(slot.data[:], buf[i*B:])
		slot.tag = lba + i + 1
	}
	if len(buf) > len(p) {
		copy(p, buf)
	}
	return len(p), nil
}

func ReadDirectory(r io.ReaderAt, starts []int, end int, recorded func(int, int) (int, error), project bool) (*Volume, error) {
	read := ReadSessions
	if project {
		read = ReadProject
	}
	v, err := read(&directoryReader{source: r, end: end}, starts, end, recorded)
	if v != nil {
		v.R = r
	}
	return v, err
}
