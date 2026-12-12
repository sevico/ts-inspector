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

func TestVideoKeyframeCountingAndHLSSegmentAlignment(t *testing.T) {
	sps := append([]byte{0, 0, 1}, decodeTestNAL(t, avcTestSPS)...)
	// Multi-slice IDR (first_mb_in_slice=0 -> 0x88, then second slice -> 0x40), non-IDR (0x9a), and SEI recovery_point + non-IDR.
	idrMultiSlice := []byte{0, 0, 1, 0x65, 0x88, 0x11, 0, 0, 1, 0x65, 0x40, 0x22}
	nonIDR := []byte{0, 0, 1, 0x41, 0x9a, 0x33}
	seiRecovery := []byte{0, 0, 1, 0x06, 0x06, 0x01, 0x80, 0, 0, 1, 0x41, 0x9a, 0x44}

	dir := t.TempDir()
	// Segment 1: clean SPS + multi-slice IDR + non-IDR (2 frames, 1 keyframe).
	seg1 := append(timestampProgramPackets(),
		psiPacket(0x100, 0, true, nativeTestPES(0xe0, nil, append(bytes.Clone(sps), idrMultiSlice...))),
		psiPacket(0x100, 1, true, nativeTestPES(0xe0, nil, nonIDR)),
	)
	// Segment 2: leading non-IDR before SEI recovery keyframe -> hls_leading_non_keyframe.
	seg2 := [][]byte{
		psiPacket(0x100, 2, true, nativeTestPES(0xe0, nil, nonIDR)),
		psiPacket(0x100, 3, true, nativeTestPES(0xe0, nil, seiRecovery)),
	}
	// Segment 3: only non-IDR -> hls_missing_keyframe.
	seg3 := [][]byte{
		psiPacket(0x100, 4, true, nativeTestPES(0xe0, nil, nonIDR)),
	}
	// Segment 4: CC gap at start (CC jumps from 4 to 7) before non-IDR -> transport error suppresses keyframe notice.
	seg4 := [][]byte{
		psiPacket(0x100, 7, true, nativeTestPES(0xe0, nil, nonIDR)),
	}
	for name, pkts := range map[string][][]byte{
		"seg1.ts": seg1, "seg2.ts": seg2, "seg3.ts": seg3, "seg4.ts": seg4,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), bytes.Join(pkts, nil), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := filepath.Join(dir, "video.m3u8")
	playlist := "#EXTM3U\n#EXTINF:1,\nseg1.ts\n#EXTINF:1,\nseg2.ts\n#EXTINF:1,\nseg3.ts\n#EXTINF:1,\nseg4.ts\n#EXT-X-ENDLIST\n"
	if err := os.WriteFile(manifest, []byte(playlist), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Analyze(context.Background(), manifest, Options{})
	if err != nil {
		t.Fatal(err)
	}
	video := result.Report.Streams[0]
	if video.Frames != 6 || video.Keyframes != 2 {
		t.Fatalf("expected 6 frames and 2 keyframes, got %d frames / %d keyframes", video.Frames, video.Keyframes)
	}
	counts := result.Report.EventCounts
	if counts["hls_leading_non_keyframe"] != 1 || counts["hls_missing_keyframe"] != 1 || counts["cc_discontinuity"] != 1 {
		t.Fatalf("unexpected segment keyframe events: %+v (%+v)", counts, result.Report.Events)
	}

	// Also verify HEVC IRAP + TRAIL_N (nal0 == 0x00) picture counting.
	hevcPMT := section([]byte{0x02, 0xb0, 0x12, 0, 1, 0xc1, 0, 0, 0xe1, 0, 0xf0, 0, 0x24, 0xe1, 0, 0xf0, 0})
	hevcSPS := append([]byte{0, 0, 1}, decodeTestNAL(t, hevcMain10TestSPS)...)
	hevcIDR := []byte{0, 0, 1, 0x26, 0x01, 0x80, 0xaa}
	hevcTrailN := []byte{0, 0, 1, 0x00, 0x01, 0x80, 0xbb, 0, 0, 1, 0x00, 0x01, 0x20, 0xcc}
	hevcPackets := [][]byte{
		timestampProgramPackets()[0],
		psiPacket(0x1000, 0, true, append([]byte{0}, hevcPMT...)),
		psiPacket(0x100, 0, true, nativeTestPES(0xe0, nil, append(hevcSPS, hevcIDR...))),
		psiPacket(0x100, 1, true, nativeTestPES(0xe0, nil, hevcTrailN)),
	}
	hevcReport := analyzeNativePackets(t, hevcPackets)
	if hevcReport.Streams[0].Frames != 2 || hevcReport.Streams[0].Keyframes != 1 {
		t.Fatalf("expected HEVC 2 frames / 1 keyframe (including TRAIL_N), got %+v", hevcReport.Streams[0])
	}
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
