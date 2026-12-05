package analyzer

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// SPS from the project's synthetic 960x540 HLS sample.
const avcTestSPS = "6764001facd940f0117ef011000003000100000300320f183196"

// HEVC reference SPS bytes from mediacommon v2.3.0's SPS tests (MIT).
const hevcMain10TestSPS = "420101222000000300900000030000030078a003c08010e4d96666924caf0101000003006400000bb508"
const hevcPOCTestSPS = "420101016000000300b0000003000003005da00280802d1636b924cbf0080000030008000003019508"

func TestNativeAVCMetadataAcrossTransportAndPESPackets(t *testing.T) {
	sps := decodeTestNAL(t, avcTestSPS)
	// Split the PES header, the optional fields, and the Annex B prefix.
	prefix := nativeTestPES(0xe0, []byte{255, 255, 255, 255, 255}, []byte{0, 0})
	body := append([]byte{1}, sps...)
	body = append(body, 0, 0, 1, 9, 0xf0)
	next := nativeTestPES(0xe0, nil, body)
	packets := append(timestampProgramPackets(),
		psiPacket(0x100, 0, true, prefix[:6]),
		psiPacket(0x100, 1, false, prefix[6:11]),
		psiPacket(0x100, 2, false, prefix[11:]),
		psiPacket(0x100, 3, true, next[:15]),
		psiPacket(0x100, 4, false, next[15:]))
	report := analyzeNativePackets(t, packets)
	video := report.Streams[0]
	if report.Probe != (ProbeStatus{State: "ok", Source: "native"}) ||
		video.Profile != "High" || video.Width != 960 || video.Height != 540 || video.PixelFormat != "yuv420p" ||
		video.FrameRate != "25/1" || video.FrameRateSource != "sps_vui" ||
		video.Metadata == nil || video.Metadata.Header != "sps" || video.Metadata.PacketIndex != 5 ||
		video.Metadata.Offset != 5*PacketSize {
		t.Fatalf("incorrect native SPS report: %+v / %+v", video, video.Metadata)
	}
}

func TestNativeHEVCMetadataFromLaterHLSSegment(t *testing.T) {
	dir := t.TempDir()
	first := timestampProgramPackets()
	pmt := section([]byte{0x02, 0xb0, 0x12, 0, 1, 0xc1, 0, 0, 0xe1, 0, 0xf0, 0,
		0x24, 0xe1, 0, 0xf0, 0})
	table := psiPacket(0x1000, 0, true, append([]byte{0}, pmt...))
	first[1] = table
	first = append(first,
		psiPacket(0x100, 0, true, nativeTestPES(0xe0, nil, []byte{0, 0, 1, 0x42, 1, 0x01})),
		payloadPacket(nullPID, 0))
	nal := append([]byte{0, 0, 1}, decodeTestNAL(t, hevcMain10TestSPS)...)
	// The final NAL can end at EOF without another Annex B start code.
	second := [][]byte{first[0], table, psiPacket(0x100, 0, true, nativeTestPES(0xe0, nil, nal)), payloadPacket(nullPID, 0)}
	for name, data := range map[string][]byte{
		"first.ts": bytes.Join(first, nil), "second.ts": bytes.Join(second, nil),
		"local.m3u8": []byte("#EXTM3U\n#EXTINF:1,\nfirst.ts\n#EXT-X-DISCONTINUITY\n#EXTINF:1,\nsecond.ts\n#EXT-X-ENDLIST\n"),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := Analyze(context.Background(), filepath.Join(dir, "local.m3u8"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	video := result.Report.Streams[0]
	if video.Codec != "hevc" || video.Profile != "Main 10" || video.Width != 1920 || video.Height != 1080 ||
		video.PixelFormat != "yuv420p10" || video.FrameRate != "" || video.Metadata == nil ||
		video.Metadata.Offset != 6*PacketSize || video.Metadata.Source == nil ||
		*video.Metadata.Source != (PacketSource{Segment: 2, Name: "second.ts", Offset: 2 * PacketSize}) {
		t.Fatalf("incorrect HEVC report: %+v / %+v", video, video.Metadata)
	}
}

func TestNativeHEVCFrameRateUsesPictureTicks(t *testing.T) {
	stream, valid := readSPS(decodeTestNAL(t, hevcPOCTestSPS), "hevc")
	if !valid || stream.Width != 1280 || stream.Height != 720 || stream.FrameRate != "25/1" ||
		stream.FrameRateSource != "sps_vui" {
		t.Fatalf("incorrect HEVC VUI result: %+v, valid %t", stream, valid)
	}
}

func TestNativeADTSAcrossPacketsWithoutProgramTables(t *testing.T) {
	// MPEG-4 AAC-LC, 48 kHz, stereo, 11 bytes per frame, with a CRC field.
	frame := []byte{0xff, 0xf0, 0x4c, 0x80, 1, 0x7f, 0xfc, 0, 0, 0x01, 0xc0}
	data := nativeTestPES(0xc0, nil, frame)
	packets := [][]byte{payloadPacket(nullPID, 0), psiPacket(0x101, 0, true, data[:10]),
		psiPacket(0x101, 1, false, data[10:]), payloadPacket(nullPID, 1)}
	if report := analyzeNativePackets(t, packets); len(report.Streams) != 0 || report.Probe.State != "empty" {
		t.Fatalf("one frame should not classify a PID absent from the PMT: %+v", report.Streams)
	}
	packets = append(packets, psiPacket(0x101, 2, true, data))
	report := analyzeNativePackets(t, packets)
	if len(report.Streams) != 1 || report.EventCounts["pat_missing"] != 1 {
		t.Fatalf("expected stream discovered from the PES payload: %+v", report.Streams)
	}
	stream := report.Streams[0]
	if stream.PID != 0x101 || stream.Codec != "aac" || stream.Profile != "LC" ||
		stream.SampleRate != 48000 || stream.Channels != 2 || stream.ChannelLayout != "stereo" ||
		stream.Metadata == nil || stream.Metadata.Offset != PacketSize || stream.Metadata.Header != "adts" {
		t.Fatalf("wrong ADTS fields or source: %+v / %+v", stream, stream.Metadata)
	}
}

func TestNativeMetadataRejectsUnreliablePayload(t *testing.T) {
	sps := decodeTestNAL(t, avcTestSPS)
	nal := append([]byte{0, 0, 1}, sps...)
	pes := nativeTestPES(0xe0, nil, append(bytes.Clone(nal), 0, 0, 1, 9))
	prefix, rest := pes[:16], pes[16:]
	ccBreak := psiPacket(0x100, 3, false, rest)
	tei := psiPacket(0x100, 1, false, rest)
	tei[1] |= 0x80
	scrambled := psiPacket(0x100, 1, false, rest)
	scrambled[3] |= 0x80
	for name, packet := range map[string][]byte{"CC gap": ccBreak, "TEI": tei, "scrambled": scrambled} {
		t.Run(name, func(t *testing.T) {
			report := analyzeNativePackets(t, append(timestampProgramPackets(), psiPacket(0x100, 0, true, prefix), packet))
			if report.Streams[0].Metadata != nil {
				t.Fatalf("SPS crossed an unreliable packet: %+v", report.Streams[0])
			}
		})
	}
	t.Run("PES length and optional fields", func(t *testing.T) {
		optionalOnly := nativeTestPES(0xe0, nal, nil)
		overrun := append(nativeTestPES(0xe0, nil, []byte{0x80}), nal...)
		report := analyzeNativePackets(t, append(timestampProgramPackets(),
			psiPacket(0x100, 0, true, optionalOnly), psiPacket(0x100, 1, true, overrun)))
		if report.Streams[0].Metadata != nil || report.Probe.State != "empty" {
			t.Fatalf("non-payload bytes exposed as an SPS: %+v", report.Streams[0])
		}
	})
}

func analyzeNativePackets(t *testing.T, packets [][]byte) Report {
	t.Helper()
	result, err := Analyze(context.Background(), writeFixture(t, bytes.Join(packets, nil)), Options{})
	if err != nil {
		t.Fatal(err)
	}
	return result.Report
}

func decodeTestNAL(t *testing.T, value string) []byte {
	t.Helper()
	nal, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return nal
}

func nativeTestPES(id byte, optional, data []byte) []byte {
	pes := []byte{0, 0, 1, id, 0, 0, 0x80, 0, byte(len(optional))}
	binary.BigEndian.PutUint16(pes[4:6], uint16(3+len(optional)+len(data)))
	return append(append(pes, optional...), data...)
}
