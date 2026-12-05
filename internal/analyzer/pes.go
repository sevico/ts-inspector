package analyzer

import "encoding/binary"

// A PES header's timestamp fields end within its first 19 bytes. Buffer only
// those bytes, since PES payloads can span any number of transport packets.
type pesHeader struct {
	bytes [19]byte
	size  int
	start location
}

type pesTimestamp struct {
	pts  int64
	dts  *int64
	kind string
}

func (h *pesHeader) append(payload []byte, allowPrivate bool) (pesTimestamp, bool, bool) {
	h.size += copy(h.bytes[h.size:], payload)
	if h.size < 4 {
		return pesTimestamp{}, false, false
	}
	data := h.bytes[:]
	kind := pesStartKind(data, allowPrivate)
	if kind == "" {
		return pesTimestamp{}, false, true
	}
	if h.size < 9 {
		return pesTimestamp{}, false, false
	}
	flags := data[7] >> 6
	length := int(data[8])
	if _, valid := pesDataLength(data); !valid || (flags != 2 && flags != 3) {
		return pesTimestamp{}, false, true
	}
	needed := 5
	if flags == 3 {
		needed = 10
	}
	if length < needed {
		return pesTimestamp{}, false, true
	}
	if h.size < 9+needed {
		return pesTimestamp{}, false, false
	}
	pts, valid := timestampValue(data[9:14], flags)
	if !valid {
		return pesTimestamp{}, false, true
	}
	out := pesTimestamp{kind: kind, pts: pts}
	if flags == 3 {
		dts, valid := timestampValue(data[14:19], 1)
		if !valid {
			return pesTimestamp{}, false, true
		}
		out.dts = valuePtr(dts)
	}
	return out, true, true
}

func pesStartKind(data []byte, allowPrivate bool) string {
	if data[0] != 0 || data[1] != 0 || data[2] != 1 {
		return ""
	}
	id := data[3]
	switch {
	case id >= 0xc0 && id <= 0xdf:
		return "audio"
	case id >= 0xe0 && id <= 0xef:
		return "video"
	case allowPrivate && (id == 0xbd || id == 0xfd):
		return "private"
	default:
		return ""
	}
}

// pesDataLength reads the fixed part of the MPEG-2 PES header. A length of -1
// means the PES is unbounded and ends at the next payload unit start.
func pesDataLength(data []byte) (int, bool) {
	if data[6]&0xf0 != 0x80 { // Require MPEG-2 PES syntax and a clear payload.
		return 0, false
	}
	packetLength := int(binary.BigEndian.Uint16(data[4:6]))
	if packetLength == 0 {
		return -1, true
	}
	length := packetLength - 3 - int(data[8])
	return length, length >= 0
}

func timestampValue(data []byte, prefix byte) (int64, bool) {
	if data[0]&0xf1 != prefix<<4|1 || data[2]&1 == 0 || data[4]&1 == 0 {
		return 0, false
	}
	ticks := int64(data[0]&14)<<29 | int64(data[1])<<22 |
		int64(data[2]&0xfe)<<14 | int64(data[3])<<7 | int64(data[4]>>1)
	return ticks, true
}

// extendTicks chooses the wrap of raw nearest to the adjacent timestamp.
func extendTicks(raw, adjacent int64) int64 {
	delta := raw - (adjacent & (timestampModulus - 1))
	if delta < -timestampModulus/2 {
		delta += timestampModulus
	} else if delta > timestampModulus/2 {
		delta -= timestampModulus
	}
	return adjacent + delta
}
