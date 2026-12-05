package analyzer

import (
	"bytes"

	"ts-inspector/internal/locale"
)

const pcrModulus = (1 << 33) * 300

type packet struct {
	pid           uint16
	cc            uint8
	tei           bool
	pusi          bool
	scrambling    uint8
	hasPayload    bool
	hasAdaptation bool
	discontinuity bool
	hasPCR        bool
	pcr           int64
	payload       []byte
}

func parsePacket(data []byte) (packet, error) {
	if len(data) != PacketSize || data[0] != 0x47 {
		return packet{}, locale.NewError("not a complete 188-byte TS packet", "需要完整的 188 字节 TS 包")
	}

	control := (data[3] >> 4) & 3
	p := packet{
		pid: uint16(data[1]&0x1f)<<8 | uint16(data[2]),
		cc:  data[3] & 15, tei: data[1]&0x80 != 0, pusi: data[1]&0x40 != 0,
		scrambling: data[3] >> 6, hasPayload: control&1 != 0, hasAdaptation: control&2 != 0,
	}
	if control == 0 {
		return p, locale.NewError("adaptation_field_control is reserved (0)", "adaptation_field_control 使用了保留值 (0)")
	}
	payloadStart := 4
	if p.hasAdaptation {
		length := int(data[4])
		payloadStart += length + 1
		if payloadStart > PacketSize || (p.hasPayload && payloadStart == PacketSize) ||
			(!p.hasPayload && payloadStart != PacketSize) {
			return p, locale.Errorf("adaptation field length %d conflicts with payload flag", "自适应字段长度 %d 与载荷标志冲突", length)
		}
		if length > 0 {
			flags := data[5]
			p.discontinuity = flags&0x80 != 0
			if flags&0x10 != 0 {
				if length < 7 {
					return p, locale.NewError("PCR flag is set but the PCR field is incomplete", "PCR 标志已置位，但 PCR 字段不完整")
				}
				base := int64(data[6])<<25 | int64(data[7])<<17 | int64(data[8])<<9 |
					int64(data[9])<<1 | int64(data[10]>>7)
				extension := int64(data[10]&1)<<8 | int64(data[11])
				if extension >= 300 {
					return p, locale.Errorf("invalid PCR extension %d", "无效的 PCR 扩展值 %d", extension)
				}
				p.hasPCR = true
				p.pcr = base*300 + extension
			}
		}
	}
	if p.hasPayload {
		p.payload = data[payloadStart:]
	}
	return p, nil
}

type continuity struct {
	last          [PacketSize]byte
	seen          bool
	payload       bool
	pcr           bool
	duplicateSeen bool
}

type ccResult struct {
	expected  uint8
	mismatch  bool
	duplicate bool
}

func (c *continuity) observe(p packet, raw []byte) ccResult {
	result := ccResult{}
	matchesLast := false
	if c.seen && !p.discontinuity {
		previous := c.last[3] & 15
		result.expected = previous
		if p.hasPayload {
			result.expected = (previous + 1) & 15
			if c.payload && p.cc == previous {
				matchesLast = bytes.Equal(raw, c.last[:])
				if !matchesLast && c.pcr && p.hasPCR {
					matchesLast = bytes.Equal(raw[:6], c.last[:6]) &&
						bytes.Equal(raw[12:], c.last[12:])
				}
				result.duplicate = matchesLast && !c.duplicateSeen
			}
		}
		result.mismatch = !result.duplicate && p.cc != result.expected
	}
	copy(c.last[:], raw)
	c.seen, c.payload, c.pcr, c.duplicateSeen = true, p.hasPayload, p.hasPCR, matchesLast
	return result
}
