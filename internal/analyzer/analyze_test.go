package analyzer

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContinuityAndPacketLocation(t *testing.T) {
	packets := [][]byte{
		payloadPacket(0x100, 14),
		payloadPacket(0x100, 15),
		payloadPacket(0x101, 7),
		payloadPacket(0x100, 0),
		adaptationPacket(0x100, 0, false, nil),
		payloadPacket(0x100, 2),
		payloadPacket(0x100, 2),
		payloadPacket(0x100, 2),
		adaptationPacket(0x100, 12, true, nil),
		payloadPacket(0x100, 13),
		payloadPacket(0x101, 8),
		payloadPacket(0x101, 10),
	}
	packets[10][1] |= 0x80
	result := analyzeFixture(t, bytes.Join(packets, nil))
	if got := result.Report.EventCounts["cc_discontinuity"]; got != 2 {
		t.Fatalf("expected gap and excess duplicate, saw %d errors: %+v", got, result.Report.Events)
	}
	if got := result.Report.EventCounts["tei"]; got != 1 {
		t.Fatalf("TEI count = %d", got)
	}
	for _, stats := range result.Report.PIDs {
		if stats.PID == 0x100 && stats.Duplicates != 1 {
			t.Errorf("duplicate count = %d", stats.Duplicates)
		}
	}
	event := result.Report.Events[0]
	if event.Code != "cc_discontinuity" || event.Expected != "1" || event.Actual != "2" ||
		*event.Offset != 5*PacketSize || *event.PacketIndex != 5 {
		t.Fatalf("invalid first event: %+v", event)
	}
	evidence, err := result.InspectEvent(0)
	if err != nil {
		t.Fatal(err)
	}
	if *evidence.Selected.CC != 2 || *evidence.Selected.PID != 0x100 ||
		evidence.Selected.Offset != 5*PacketSize || evidence.Previous == nil || evidence.Next == nil {
		t.Fatalf("invalid evidence: %+v", evidence)
	}
}

func TestPSISectionReassemblyAndCRC(t *testing.T) {
	patData := section([]byte{0x00, 0xb0, 0x0d, 0, 1, 0xc1, 0, 0, 0, 1, 0xf0, 0})
	pmtData := section([]byte{0x02, 0xb0, 0x17, 0, 1, 0xc1, 0, 0, 0xe1, 0, 0xf0, 0,
		0x1b, 0xe1, 0, 0xf0, 0, 0x0f, 0xe1, 1, 0xf0, 0})
	badPMT := bytes.Clone(pmtData)
	badPMT[len(badPMT)-1] ^= 1

	packets := [][]byte{
		psiPacket(0, 0, true, append([]byte{0}, patData...)),
		psiPacket(0x1000, 0, true, append([]byte{0}, pmtData[:10]...)),
		psiPacket(0x1000, 1, false, pmtData[10:]),
		psiPacket(0x1000, 2, true, append([]byte{0}, badPMT...)),
		payloadPacket(0x100, 0),
		payloadPacket(0x101, 0),
	}
	result := analyzeFixture(t, bytes.Join(packets, nil))
	if len(result.Report.Programs) != 1 || *result.Report.Programs[0].PCRPID != 0x100 ||
		len(result.Report.Streams) != 2 || result.Report.Streams[0].Codec != "h264" || result.Report.Streams[1].Codec != "aac" {
		t.Fatalf("wrong program or streams: %+v %+v", result.Report.Programs, result.Report.Streams)
	}
	if len(result.Report.Events) != 1 || result.Report.EventCounts["psi_crc"] != 1 ||
		*result.Report.Events[0].Offset != 3*PacketSize || result.Report.Events[0].Actual == result.Report.Events[0].Expected {
		t.Fatalf("wrong CRC evidence: %+v", result.Report.Events)
	}
}

func TestSyncRecoveryTailAndOffsets(t *testing.T) {
	var source []byte
	for index := 0; index < 8; index++ {
		if index == 4 {
			source = append(source, 0xa1, 0xa2, 0xa3)
		}
		if index == 6 {
			source = append(source, payloadPacket(0x100, 7)...)
		} else {
			source = append(source, payloadPacket(0x100, uint8(index))...)
		}
	}
	source = append(source, 0x47, 0x11, 0x55)
	result := analyzeFixture(t, source)
	file := result.Report.File
	if file.PacketCount != 8 || file.SkippedBytes != 3 || file.TailBytes != 3 {
		t.Fatalf("invalid accounting: %+v", file)
	}
	if file.PacketCount*PacketSize+file.SkippedBytes+file.TailBytes != file.SizeBytes {
		t.Fatal("not all file bytes were accounted for")
	}
	first := result.Report.Events[0]
	if first.Code != "sync_loss" || *first.Offset != 4*PacketSize {
		t.Fatalf("wrong sync event: %+v", first)
	}
	evidence, err := result.InspectEvent(0)
	if err != nil || evidence.Selected.BytesHex != "A1A2A3" || evidence.Next == nil ||
		evidence.Next.Offset != 4*PacketSize+3 {
		t.Fatalf("wrong sync evidence: %+v %v", evidence, err)
	}
	cc := result.Report.Events[1]
	if cc.Code != "cc_discontinuity" || *cc.Offset != 6*PacketSize+3 || *cc.PacketIndex != 6 {
		t.Fatalf("packet index and absolute byte offset disagree: %+v", cc)
	}
	if evidence.Selected.PacketIndex != nil || evidence.Next.PacketIndex == nil || *evidence.Next.PacketIndex != 4 {
		t.Fatalf("unexpected sync packet numbering: selected=%v next=%v", evidence.Selected.PacketIndex, evidence.Next.PacketIndex)
	}
	pkt4, err := result.InspectPacket(4)
	if err != nil || pkt4.Selected.Offset != 4*PacketSize+3 || pkt4.Selected.PacketIndex == nil || *pkt4.Selected.PacketIndex != 4 {
		t.Fatalf("InspectPacket after sync loss failed: %+v, %v", pkt4, err)
	}
	if _, err := result.InspectPacket(8); err == nil {
		t.Fatal("InspectPacket accepted an out-of-range packet index")
	}
}

func TestPCRWrapAndReset(t *testing.T) {
	fixture := func(ticks []int64) []byte {
		var raw []byte
		for _, tick := range ticks {
			raw = append(raw, adaptationPacket(0x100, 0, false, &tick)...)
		}
		return raw
	}

	wrapped := analyzeFixture(t, fixture([]int64{pcrModulus - pcrFrequency/10, 0, pcrFrequency / 10, pcrFrequency / 5}))
	if wrapped.Report.Timeline.Axis != "time" || wrapped.Report.EventCounts["pcr_jump"] != 0 ||
		wrapped.Report.File.DurationSeconds == nil {
		t.Fatalf("valid wrap was treated as a reset: %+v", wrapped.Report)
	}
	reset := analyzeFixture(t, fixture([]int64{pcrFrequency, 2 * pcrFrequency, 0, pcrFrequency / 10}))
	if reset.Report.Timeline.Axis != "byte" || reset.Report.Timeline.FallbackReason != "pcr_discontinuity" ||
		reset.Report.EventCounts["pcr_jump"] != 1 || reset.Report.File.DurationSeconds != nil {
		t.Fatalf("reset did not fall back to file offsets: %+v", reset.Report)
	}
}

func TestUnsupportedLayoutAndCancellation(t *testing.T) {
	var wrapped []byte
	for n := range 4 {
		wrapped = append(wrapped, 0, 0, 0, 0)
		wrapped = append(wrapped, payloadPacket(0x100, uint8(n))...)
	}
	path := writeFixture(t, wrapped)
	_, err := Analyze(context.Background(), path, Options{SkipProbe: true})
	if err == nil || !strings.Contains(err.Error(), "192-byte") {
		t.Fatalf("wrong packet layout result: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Analyze(ctx, path, Options{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("wrong cancellation result: %v", err)
	}
}

func TestEvidenceRejectsChangedSource(t *testing.T) {
	data := bytes.Join([][]byte{payloadPacket(0x100, 0), payloadPacket(0x100, 2), payloadPacket(0x100, 3)}, nil)
	result := analyzeFixture(t, data)
	file, err := os.OpenFile(result.source.path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := file.Write([]byte{0})
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("cannot modify fixture: %v %v", writeErr, closeErr)
	}
	if _, err := result.InspectEvent(0); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("incorrect response for modified source: %v", err)
	}
}

func writeFixture(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.ts")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func analyzeFixture(t *testing.T, data []byte) *Analysis {
	t.Helper()
	result, err := Analyze(context.Background(), writeFixture(t, data), Options{SkipProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func payloadPacket(pid uint16, cc uint8) []byte {
	raw := bytes.Repeat([]byte{0xff}, PacketSize)
	raw[0], raw[1], raw[2], raw[3] = 0x47, byte(pid>>8), byte(pid), 0x10|cc
	return raw
}

func adaptationPacket(pid uint16, cc uint8, discontinuity bool, ticks *int64) []byte {
	raw := payloadPacket(pid, cc)
	raw[3], raw[4], raw[5] = 0x20|cc, 183, 0
	if discontinuity {
		raw[5] |= 0x80
	}
	if ticks != nil {
		raw[5] |= 0x10
		base, extension := *ticks/300, *ticks%300
		binary.BigEndian.PutUint32(raw[6:10], uint32(base>>1))
		raw[10] = byte(base&1)<<7 | 0x7e | byte(extension>>8)
		raw[11] = byte(extension)
	}
	return raw
}

func psiPacket(pid uint16, cc uint8, start bool, payload []byte) []byte {
	raw := payloadPacket(pid, cc)
	if start {
		raw[1] |= 0x40
	}
	raw[3], raw[4], raw[5] = 0x30|cc, byte(183-len(payload)), 0
	copy(raw[len(raw)-len(payload):], payload)
	return raw
}

func section(body []byte) []byte {
	return binary.BigEndian.AppendUint32(body, psiCRC(body))
}
