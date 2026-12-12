package analyzer

import (
	"context"
	"encoding/hex"
	"io"
	"strings"

	"ts-inspector/internal/locale"
)

// InspectFile reads an exact byte offset so CLI output can reproduce a GUI finding.
func InspectFile(path string, offset int64) (Evidence, error) {
	source, err := openMedia(context.Background(), path)
	if err != nil {
		return Evidence{}, err
	}
	return source.inspect(offset, 0, "")
}

func (a *Analysis) InspectTimestamp(pid uint16, index int) (Evidence, error) {
	for _, track := range a.Report.Timestamps.Tracks {
		if track.PID == pid && index >= 0 && index < len(track.Points) {
			return a.source.inspect(track.Points[index].Offset, 0, "")
		}
	}
	return Evidence{}, locale.Errorf("timestamp point %d for PID 0x%04X is out of range", "时间戳点 %d 超出 PID 0x%04X 的范围", index, pid)
}

func (a *Analysis) InspectPacket(packetIndex int64) (Evidence, error) {
	offset, ok := a.source.offsetOfPacket(packetIndex)
	if !ok {
		return Evidence{}, locale.Errorf("packet #%d is outside the analyzed packets", "包 #%d 超出已扫描的包范围", packetIndex)
	}
	return a.source.inspect(offset, 0, "")
}

func (s *mediaSource) inspect(offset, region int64, code string) (Evidence, error) {
	part := s.at(offset)
	if part == nil {
		return Evidence{}, locale.Errorf("offset %d is outside the input", "偏移 %d 超出输入范围", offset)
	}
	file, err := part.open()
	if err != nil {
		return Evidence{}, err
	}
	defer file.Close()
	reader := io.NewSectionReader(file, part.SourceOffset, part.Length)
	view, err := inspectAt(reader, part.Length, offset-part.StartOffset, region, code)
	if err != nil {
		return Evidence{}, err
	}
	view.Selected.Offset += part.StartOffset
	view.Selected.Source = s.location(view.Selected.Offset)
	if code != "sync_loss" && code != "trailing_bytes" {
		view.Selected.PacketIndex = s.packetAtOffset(view.Selected.Offset)
	}
	for _, neighbor := range []*PacketView{view.Previous, view.Next} {
		if neighbor != nil {
			neighbor.Offset += part.StartOffset
			neighbor.Source = s.location(neighbor.Offset)
			neighbor.PacketIndex = s.packetAtOffset(neighbor.Offset)
		}
	}
	return view, nil
}

func inspectAt(file io.ReaderAt, size, offset, region int64, code string) (Evidence, error) {
	if offset < 0 || offset >= size {
		return Evidence{}, locale.Errorf("offset %d is outside the file", "偏移 %d 超出文件范围", offset)
	}
	amount := int64(PacketSize)
	if packetless := code == "sync_loss" || code == "trailing_bytes"; packetless && region > 0 {
		amount = min(amount, region)
	}
	selected, err := readPacketView(file, offset, min(amount, size-offset), code == "sync_loss")
	if err != nil {
		return Evidence{}, err
	}

	evidence := Evidence{Selected: selected}
	if offset >= PacketSize {
		view, err := readPacketView(file, offset-PacketSize, PacketSize, false)
		if err == nil && view.PID != nil {
			evidence.Previous = &view
		}
	}
	next := offset + PacketSize
	if code == "sync_loss" {
		next = offset + region
	}
	if next+PacketSize <= size {
		view, err := readPacketView(file, next, PacketSize, false)
		if err == nil && view.PID != nil {
			evidence.Next = &view
		}
	}
	return evidence, nil
}

func readPacketView(reader io.ReaderAt, offset, size int64, rawOnly bool) (PacketView, error) {
	raw := make([]byte, size)
	if _, err := reader.ReadAt(raw, offset); err != nil {
		return PacketView{}, err
	}

	view := PacketView{Offset: offset, BytesHex: strings.ToUpper(hex.EncodeToString(raw)), HeaderHex: headerHex(raw)}
	if rawOnly || len(raw) != PacketSize || raw[0] != 0x47 {
		return view, nil
	}
	p, err := parsePacket(raw)
	view.PID, view.CC, view.TEI = valuePtr(p.pid), valuePtr(p.cc), p.tei
	view.PayloadStart, view.Payload, view.Adaptation = p.pusi, p.hasPayload, p.hasAdaptation
	view.Discontinuity, view.Scrambling = p.discontinuity, p.scrambling
	if err != nil {
		view.HeaderProblem = err.Error()
		view.chineseHeaderProblem = locale.Chinese.ErrorText(err)
	} else if p.hasPCR {
		view.PCRTicks = valuePtr(p.pcr)
	}
	return view, nil
}
