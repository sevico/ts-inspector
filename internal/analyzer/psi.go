package analyzer

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"

	"ts-inspector/internal/locale"
)

type location struct {
	offset int64
	index  int64
	header string
}

type sectionAssembler struct {
	bytes []byte
	start location
}

func (a *sectionAssembler) reset() {
	a.bytes = a.bytes[:0]
}

func (a *sectionAssembler) feed(payload []byte, unitStart bool, where location, table func([]byte, location)) error {
	if unitStart {
		pointer := int(payload[0])
		if pointer >= len(payload) {
			a.reset()
			return locale.NewError("PSI pointer_field exceeds packet payload", "PSI 的 pointer_field 超出包载荷范围")
		}
		prefix := payload[1 : 1+pointer]
		if len(a.bytes) > 0 {
			if _, err := a.consume(prefix, where, false, table); err != nil {
				return err
			}
			if len(a.bytes) != 0 {
				a.reset()
				return locale.NewError("new PSI section starts before the preceding section is complete", "上一节 PSI 尚未完成，新的 PSI 节已开始")
			}
		}
		_, err := a.consume(payload[1+pointer:], where, true, table)
		return err
	}
	if len(a.bytes) == 0 {
		return nil
	}
	_, err := a.consume(payload, where, false, table)
	return err
}

func (a *sectionAssembler) consume(data []byte, where location, allowStart bool, table func([]byte, location)) ([]byte, error) {
	for len(data) > 0 {
		if len(a.bytes) == 0 {
			if !allowStart || data[0] == 0xff {
				return data, nil
			}
			a.start = where
		}
		if len(a.bytes) < 3 {
			need := min(3-len(a.bytes), len(data))
			a.bytes = append(a.bytes, data[:need]...)
			data = data[need:]
			if len(a.bytes) < 3 {
				return nil, nil
			}
		}
		length := int(binary.BigEndian.Uint16(a.bytes[1:3]) & 0x0fff)
		if length < 4 || length > 1021 {
			a.reset()
			return nil, locale.Errorf("PSI section_length %d is outside 4–1021", "PSI 的 section_length %d 超出 4–1021 的范围", length)
		}
		need := min(3+length-len(a.bytes), len(data))
		a.bytes = append(a.bytes, data[:need]...)
		data = data[need:]
		if len(a.bytes) < 3+length {
			return nil, nil
		}
		table(a.bytes, a.start)
		a.reset()
	}
	return nil, nil
}

func psiCRC(data []byte) uint32 {
	crc := uint32(0xffffffff)
	for _, value := range data {
		crc ^= uint32(value) << 24
		for bit := 0; bit < 8; bit++ {
			if crc&0x80000000 != 0 {
				crc = (crc << 1) ^ 0x04c11db7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

type patIdentity struct {
	id      uint16
	version uint8
	last    uint8
}

type patState struct {
	identity patIdentity
	sections map[uint8]map[uint16]uint16
	programs map[uint16]uint16 // program number to PMT PID
}

type pmt struct {
	version uint8
	pid     uint16
	pcrPID  uint16
	streams []Stream
}

func (s *scanner) acceptSection(pid uint16, data []byte, where location) {
	expectedTable := byte(0)
	if pid != 0 {
		expectedTable = 2
	}
	if data[0] != expectedTable {
		return
	}
	if data[1]&0x80 == 0 {
		s.addAt("psi_invalid", "warning", valuePtr(pid), where, "section_syntax_indicator is not set", "section_syntax_indicator 未置位")
		return
	}
	if psiCRC(data) != 0 {
		event := at("psi_crc", "error", valuePtr(pid), where, "PAT/PMT section CRC-32/MPEG-2 mismatch", "PAT 或 PMT 的 CRC-32/MPEG-2 校验不匹配。")
		event.Expected = fmt.Sprintf("0x%08X", psiCRC(data[:len(data)-4]))
		event.Actual = fmt.Sprintf("0x%08X", binary.BigEndian.Uint32(data[len(data)-4:]))
		s.add(event)
		return
	}
	var err error
	if pid == 0 {
		err = s.parsePAT(data, where)
	} else {
		err = s.parsePMT(pid, data, where)
	}
	if err != nil {
		s.addAt("psi_invalid", "warning", valuePtr(pid), where, err.Error(), locale.Chinese.ErrorText(err))
	}
}

func (s *scanner) parsePAT(data []byte, where location) error {
	if len(data) < 12 || (len(data)-12)%4 != 0 || data[6] > data[7] {
		return locale.NewError("PAT section has an invalid length or section number", "PAT 节长度或编号无效")
	}
	if data[5]&1 == 0 {
		return nil
	}
	id := patIdentity{binary.BigEndian.Uint16(data[3:5]), (data[5] >> 1) & 31, data[7]}
	if s.pat.sections == nil || s.pat.identity != id {
		s.pat.identity = id
		s.pat.sections = make(map[uint8]map[uint16]uint16)
	}
	// A section can reappear with the same version after files are concatenated.
	// Compare its mapping instead of assuming the old contents still apply.
	section := make(map[uint16]uint16)
	for pos := 8; pos < len(data)-4; pos += 4 {
		number := binary.BigEndian.Uint16(data[pos : pos+2])
		pid := binary.BigEndian.Uint16(data[pos+2:pos+4]) & 0x1fff
		if number != 0 && pid != 0 && pid != nullPID {
			section[number] = pid
		}
	}
	s.pat.sections[data[6]] = section
	if len(s.pat.sections) == int(id.last)+1 {
		if s.report.TransportID != nil && *s.report.TransportID != id.id {
			s.programClockChanged = true
			s.timestamps.markAll(where, "transport_changed")
			clear(s.pmts)
		}
		programs := make(map[uint16]uint16)
		pmtPIDs := make(map[uint16]bool)
		for index := 0; index <= int(id.last); index++ {
			for number, pid := range s.pat.sections[uint8(index)] {
				programs[number] = pid
				pmtPIDs[pid] = true
			}
		}
		for number, previous := range s.pmts {
			if programs[number] != previous.pid {
				delete(s.pmts, number)
			}
		}
		for pid := range s.sections {
			if pid != 0 && !pmtPIDs[pid] {
				delete(s.sections, pid)
			}
		}
		s.pat.programs = programs
		s.pmtPIDs = pmtPIDs
		s.timestamps.updatePrograms(s.pmts)
		s.codecs.updatePrograms(s.pmts, s.pmtPIDs)
		s.report.TransportID = valuePtr(id.id)
	}
	return nil
}

func (s *scanner) parsePMT(pid uint16, data []byte, where location) error {
	if len(data) < 16 || data[6] != 0 || data[7] != 0 {
		return locale.NewError("PMT section has an invalid length or section number", "PMT 节长度或编号无效")
	}
	number := binary.BigEndian.Uint16(data[3:5])
	if data[5]&1 == 0 || s.pat.programs[number] != pid {
		return nil
	}
	end := len(data) - 4
	pos := 12 + int(binary.BigEndian.Uint16(data[10:12])&0x0fff)
	if pos > end {
		return locale.NewError("PMT program_info_length exceeds section", "PMT 的 program_info_length 超出节范围")
	}
	table := pmt{
		version: (data[5] >> 1) & 31, pid: pid,
		pcrPID: binary.BigEndian.Uint16(data[8:10]) & 0x1fff,
	}
	for pos < end {
		if end-pos < 5 {
			return locale.NewError("PMT elementary stream header is incomplete", "PMT 中的基本流头不完整")
		}
		streamType := data[pos]
		esPID := binary.BigEndian.Uint16(data[pos+1:pos+3]) & 0x1fff
		next := pos + 5 + int(binary.BigEndian.Uint16(data[pos+3:pos+5])&0x0fff)
		if next > end {
			return locale.NewError("PMT ES_info_length exceeds section", "PMT 的 ES_info_length 超出节范围")
		}
		kind, codec := streamTypeInfo(streamType)
		stream := Stream{PID: esPID, Kind: kind, Codec: codec, StreamType: valuePtr(streamType)}
		if err := parseDescriptors(data[pos+5:next], &stream); err != nil {
			return err
		}
		table.streams = append(table.streams, stream)
		pos = next
	}
	if previous, seen := s.pmts[number]; seen && previous.pcrPID != table.pcrPID {
		s.programClockChanged = true
		s.timestamps.markGroup(int(number), where, "pcr_pid_changed")
		s.addAt("pcr_pid_changed", "notice", valuePtr(pid), where, "The program's PMT changed its PCR PID.", "当前节目的 PMT 更新了 PCR PID。")
	}
	s.pmts[number] = table
	s.timestamps.updatePrograms(s.pmts)
	s.codecs.updatePrograms(s.pmts, s.pmtPIDs)
	if table.pcrPID != nullPID {
		s.declaredClocks[table.pcrPID] = true
	}
	return nil
}

func streamTypeInfo(streamType byte) (string, string) {
	switch streamType {
	case 0x01:
		return "video", "mpeg1video"
	case 0x02:
		return "video", "mpeg2video"
	case 0x03, 0x04:
		return "audio", "mpeg_audio"
	case 0x0f:
		return "audio", "aac"
	case 0x10:
		return "video", "mpeg4"
	case 0x11:
		return "audio", "aac_latm"
	case 0x1b:
		return "video", "h264"
	case 0x24:
		return "video", "hevc"
	case 0x33:
		return "video", "vvc"
	case 0x15:
		return "data", "timed_id3"
	default:
		return "data", ""
	}
}

func parseDescriptors(data []byte, stream *Stream) error {
	for len(data) > 0 {
		if len(data) < 2 || 2+int(data[1]) > len(data) {
			return locale.NewError("PMT elementary stream descriptor exceeds its loop", "PMT 基本流描述符超出描述符循环范围")
		}
		end := 2 + int(data[1])
		descriptor := data[2:end]
		switch data[0] {
		case 0x0a:
			if len(descriptor) >= 4 && stream.Language == "" {
				language := string(descriptor[:3])
				if strings.IndexFunc(language, func(r rune) bool { return r < 'a' || r > 'z' }) < 0 {
					stream.Language = language
				}
			}
		case 0x05: // registration descriptor
			if len(descriptor) >= 4 && stream.Kind == "data" {
				switch string(descriptor[:4]) {
				case "AC-3":
					stream.Kind, stream.Codec = "audio", "ac3"
				case "EAC3":
					stream.Kind, stream.Codec = "audio", "eac3"
				case "Opus":
					stream.Kind, stream.Codec = "audio", "opus"
				}
			}
		}
		data = data[end:]
	}
	return nil
}

func (s *scanner) summarizePrograms() {
	if s.pat.programs == nil {
		s.add(Event{Code: "pat_missing", Level: "notice", PID: valuePtr(uint16(0)),
			Detail:        "No complete current PAT was found. A standalone HLS segment may rely on an initialization section.",
			chineseDetail: "未读到完整有效的 PAT。单个 HLS 切片可能依赖清单中的初始化段。"})
	}
	numbers := make([]uint16, 0, len(s.pat.programs))
	for number := range s.pat.programs {
		numbers = append(numbers, number)
	}
	sort.Slice(numbers, func(i, j int) bool { return numbers[i] < numbers[j] })
	streams := make(map[uint16]Stream)
	for _, number := range numbers {
		pid := s.pat.programs[number]
		program := Program{Number: number, PMTPID: pid, StreamPIDs: []uint16{}}
		table, found := s.pmts[number]
		if found {
			if table.pcrPID != nullPID {
				program.PCRPID = valuePtr(table.pcrPID)
			}
			program.PMTVersion = valuePtr(table.version)
			for _, stream := range table.streams {
				program.StreamPIDs = append(program.StreamPIDs, stream.PID)
				if _, known := streams[stream.PID]; !known {
					streams[stream.PID] = stream
				}
			}
		} else {
			s.add(Event{Code: "pmt_missing", Level: "notice", PID: valuePtr(pid),
				Detail:        fmt.Sprintf("No current PMT was found for program %d.", number),
				chineseDetail: fmt.Sprintf("未读到节目 %d 的有效 PMT。", number)})
		}
		s.report.Programs = append(s.report.Programs, program)
	}
	for _, stream := range streams {
		s.report.Streams = append(s.report.Streams, stream)
	}
	sort.Slice(s.report.Streams, func(i, j int) bool { return s.report.Streams[i].PID < s.report.Streams[j].PID })
}
