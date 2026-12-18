package disc

// UDF 1.50 uses a 36-byte VAT trailer, ordinary file entries, and
// optionally the logical volume extension in the VAT file's attributes.
func (v *Volume) readVAT150(b, data []byte) []byte {
	n := len(data) - 36
	need(n >= 4 && n%4 == 0 && string(data[n+1:n+23]) == "*UDF Virtual Alloc Tbl" && h(data, n+24) == 0x150, "UDF 1.50 VAT 尾部无效")
	if u(b, 168) != 0 {
		// Never discard unrecognised attributes by silently rewriting them.
		if u(b, 168) != 220 {
			v.v.protected = true
			return data[:n]
		}
		e := b[176:396]
		a := e[24:]
		if !good(e) || h(e, 0) != 262 || u(e, 12) != v.v.prev || u(e, 16) != 24 || u(a, 0) != 2048 || u(a, 8) != 196 || u(a, 12) != 146 || string(a[17:17+len("*UDF VAT LVExtension")]) != "*UDF VAT LVExtension" || h(a, 48) != eaChecksum(a) || le.Uint64(a[50:]) != le.Uint64(b[160:]) || a[193] > 127 {
			v.v.protected = true
		} else if a[193] != 0 {
			v.Label = decode(a[66 : 66+int(a[193])])
		}
	}
	return data[:n]
}
func eaChecksum(a []byte) int {
	sum := 0
	for _, c := range a[:48] {
		sum += int(c)
	}
	return sum
}
func vatExtension(id, uid, files, dirs int, label string) []byte {
	e := make([]byte, 220)
	w(e, 16, 24)
	w(e, 20, len(e))
	tag102(e[:24], 262, id)
	a := e[24:]
	w(a, 0, 2048)
	a[4] = 1
	w(a, 8, 196)
	w(a, 12, 146)
	reg(a[16:], "*UDF VAT LVExtension")
	s(a, 40, 0x150)
	s(a, 48, eaChecksum(a))
	w(a, 50, uid)
	w(a, 58, files)
	w(a, 62, dirs)
	ds(a[66:194], label)
	return e
}

// Convert the in-memory EFE fields to the shorter 1.x FE layout before
// adding the optional VAT extension and the allocation descriptors.
func fe150(q, extra []byte) []byte {
	b := make([]byte, 176)
	copy(b[:64], q)
	copy(b[64:96], q[72:104])
	copy(b[96:112], q[116:132])
	copy(b[128:168], q[168:208])
	w(b, 168, len(extra))
	w(b, 172, len(q)-216)
	b = append(b, extra...)
	b = append(b, q[216:]...)
	need(len(b) <= B, "UDF 1.50 文件项过大")
	tag102(b, 261, u(q, 12))
	return b
}
