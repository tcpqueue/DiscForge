package disc

import "time"

// Interpret the calendar fields once. The file list applies the system
// time zone only for display. time.Date alone would roll invalid dates
// into an unrelated day or even a different year.
func calendarTime(year, month, day, hour, minute, second, nanos int, zone *time.Location) time.Time {
	if year < 1 || year > 9999 || month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59 || second > 59 {
		return time.Time{}
	}
	tm := time.Date(year, time.Month(month), day, hour, minute, second, nanos, zone)
	if tm.Day() != day || tm.Hour() != hour || tm.Minute() != minute {
		return time.Time{}
	}
	return tm.UTC()
}

// ECMA-167 4/14.9.13 and 4/14.17.14. The FE and EFE modification
// timestamps have different offsets, independently of the UDF revision.
func udfModified(entry []byte) time.Time {
	if len(entry) < 2 {
		return time.Time{}
	}
	var at int
	switch h(entry, 0) {
	case 261:
		at = 84
	case 266:
		at = 92
	default:
		return time.Time{}
	}
	if len(entry) < at+12 {
		return time.Time{}
	}
	b := entry[at : at+12]
	typ := h(b, 0)
	zone := time.UTC
	switch typ >> 12 {
	case 0: // UTC
	case 1:
		// Sign-extend the 12-bit offset, in minutes east of UTC.
		offset := int(int16(typ<<4) >> 4)
		switch {
		case offset == -2047:
			// No offset specified. Keep the recorded wall clock on this system.
			zone = time.Local
		case offset < -1440 || offset > 1440:
			return time.Time{}
		case offset != 0:
			zone = time.FixedZone("", offset*60)
		}
	default:
		return time.Time{}
	}
	if b[9] > 99 || b[10] > 99 || b[11] > 99 {
		return time.Time{}
	}
	micros := int(b[9])*10000 + int(b[10])*100 + int(b[11])
	return calendarTime(h(b, 2), int(b[4]), int(b[5]), int(b[6]), int(b[7]), int(b[8]), micros*1000, zone)
}

// ECMA-119 10.1.6. The last byte is a signed number of quarter hours.
// Rock Ridge TF may also use the 17-byte, hundredth-second encoding.
func isoTime(b []byte) time.Time {
	if len(b) != 7 && len(b) != 17 {
		return time.Time{}
	}
	offset := int(int8(b[len(b)-1]))
	if offset < -48 || offset > 52 {
		return time.Time{}
	}
	zone := time.UTC
	if offset != 0 {
		zone = time.FixedZone("", offset*15*60)
	}
	if len(b) == 7 {
		return calendarTime(1900+int(b[0]), int(b[1]), int(b[2]), int(b[3]), int(b[4]), int(b[5]), 0, zone)
	}
	var parts [8]int
	for i := 0; i < 16; i++ {
		if b[i] < '0' || b[i] > '9' {
			return time.Time{}
		}
		parts[i/2] = parts[i/2]*10 + int(b[i]-'0')
	}
	return calendarTime(parts[0]*100+parts[1], parts[2], parts[3], parts[4], parts[5], parts[6], parts[7]*10000000, zone)
}

func rrModified(tf []byte) time.Time {
	if len(tf) < 5 || tf[4]&2 == 0 {
		return time.Time{}
	}
	length := 7
	if tf[4]&128 != 0 {
		length = 17
	}
	start := 5
	if tf[4]&1 != 0 {
		start += length // Skip creation time when present.
	}
	if start+length > len(tf) {
		return time.Time{}
	}
	return isoTime(tf[start : start+length])
}
