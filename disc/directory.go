package disc

import "io"

// A directory scan owns this reader exclusively. Keep up to 1 MiB of
// recently visited metadata and batch sequential reads into one READ(10).
// Never carry sectors into another scan, export, verification or write.
type directoryReader struct {
	source    io.ReaderAt
	end, next int
	clock     uint64
	slots     [128][4]cachedSector
}
type cachedSector struct {
	used uint64
	tag  int // LBA + 1, zero means unused
	data [B]byte
}

// Four ways keep distant directories and allocation tables that happen
// to be 512 sectors apart from evicting each other on every lookup.
func (r *directoryReader) sector(lba int, insert bool) *cachedSector {
	set := &r.slots[lba%len(r.slots)]
	old := &set[0]
	for i := range set {
		s := &set[i]
		if s.tag == lba+1 {
			r.clock++
			s.used = r.clock
			return s
		}
		if s.used < old.used {
			old = s
		}
	}
	if !insert {
		return nil
	}
	r.clock++
	old.tag = lba + 1
	old.used = r.clock
	return old
}

// CPU-only mapping walks must observe the same cancellation as physical reads.
func scanErr(r io.ReaderAt) error {
	if s, ok := r.(interface{ ScanErr() error }); ok {
		return s.ScanErr()
	}
	return nil
}

func (r *directoryReader) ScanErr() error { return scanErr(r.source) }

func (r *directoryReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off%B != 0 || len(p) == 0 || len(p) > 16*B || off >= int64(r.end)*B {
		return r.source.ReadAt(p, off)
	}
	lba := int(off / B)
	count := blocks(len(p))
	sequential := lba == r.next && lba != 0
	r.next = lba + count
	for i := 0; i < count; i++ {
		slot := r.sector(lba+i, false)
		if slot == nil {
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
		slot := r.sector(lba+i, true)
		copy(slot.data[:], buf[i*B:])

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
