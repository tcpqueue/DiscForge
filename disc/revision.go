package disc

import "fmt"

// trackEnd rounds a track length independently of the CD start address.
func (v *Volume) trackEnd(start, minEnd int) int {
	alignment := 16
	if v.trackBlock == 32 {
		alignment = 32
	}
	return start + (minEnd-start+alignment-1)/alignment*alignment
}

func knownRevision(rev int) bool {
	switch rev {
	case 0x102, 0x150, 0x200, 0x201, 0x250, 0x260:
		return true
	}
	return false
}
func RevisionName(rev int) string {
	if !knownRevision(rev) {
		return fmt.Sprintf("UDF (0x%04X)", rev)
	}
	return fmt.Sprintf("UDF %x.%02x", rev>>8, rev&255)
}

// Revision values use UDF's binary coded decimal notation. A new UDF
// project defaults to 2.01. Open volumes keep their recorded revision.
func (v *Volume) UDFRevision() int {
	if v.Format != "UDF" {
		return 0
	}
	if v.v != nil {
		return v.v.revision
	}
	if v.newRevision != 0 {
		return v.newRevision
	}
	return 0x201
}
func (v *Volume) SetUDFRevision(rev int) error {
	if v.End != 0 || v.v != nil || v.Mixed || v.Partial || !knownRevision(rev) {
		return fmt.Errorf("只能为新项目选择受支持的 UDF 版本")
	}
	v.Format, v.newRevision = "UDF", rev
	return nil
}
func (v *Volume) HasVAT() bool {
	return v.Format == "UDF" && (v.v != nil && !v.v.plain || v.v == nil && v.UDFRevision() >= 0x200)
}
func putRevisions(b []byte, rev int) {
	// A 2.60 writer must keep the minimum reader revision at most 2.50.
	s(b, 0, minsize(rev, 0x250))
	s(b, 2, rev)
	s(b, 4, rev)
}
func (v *vat) writableVAT() bool {
	if v.plain || v.protected || !knownRevision(v.revision) || v.next < 16 || int64(v.next) >= 0xffff0000 {
		return false
	}
	if v.revision == 0x150 {
		return true
	}
	return v.revision >= 0x200 && len(v.header) >= 152 && h(v.header, 146) <= v.revision && h(v.header, 148) <= v.revision
}
