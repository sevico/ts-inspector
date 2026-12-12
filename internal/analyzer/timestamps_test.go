package analyzer

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPESReassemblyPreservesClockValuesAndOffset(t *testing.T) {
	setup := timestampProgramPackets()
	header := testPES(0xe0, 126000, valuePtr[int64](118800))
	setup = append(setup,
		psiPacket(0x100, 0, true, header[:7]),
		psiPacket(0x100, 1, false, header[7:]),
		psiPacket(0x101, 0, true, testPES(0xc0, 124080, nil)),
	)
	result := analyzeFixture(t, bytes.Join(setup, nil))
	tracks := result.Report.Timestamps.Tracks
	if len(tracks) != 2 || tracks[0].PTSCount != 1 || tracks[0].DTSCount != 1 || tracks[1].DTSCount != 0 {
		t.Fatalf("tracks: %+v", tracks)
	}
	video, audio := tracks[0].Points[0], tracks[1].Points[0]
	if video.Offset != 2*PacketSize || video.PacketIndex != 2 || video.PTS != 126000 || *video.DTS != 118800 ||
		video.RelativePTS != 0 || *video.RelativeDTS != -7200 || audio.RelativePTS != -1920 || audio.DTS != nil {
		t.Fatalf("video: %+v, audio: %+v", video, audio)
	}
	if expected := []AVStartOffset{{Program: 1, Epoch: 1, VideoPID: 0x100, AudioPID: 0x101,
		VideoOffset: 2 * PacketSize, AudioOffset: 4 * PacketSize, DeltaTicks: -1920}}; !reflect.DeepEqual(result.Report.Timestamps.AVOffsets, expected) {
		t.Fatalf("audio/video start offsets: %+v", result.Report.Timestamps.AVOffsets)
	}
	evidence, err := result.InspectTimestamp(0x100, 0)
	if err != nil || evidence.Selected.Offset != video.Offset || !evidence.Selected.PayloadStart ||
		evidence.Next == nil || evidence.Next.PayloadStart {
		t.Fatalf("wrong evidence for split PES start: %+v, %v", evidence, err)
	}
}

func TestDTSContinuityDistinguishesWrapReorderingGapAndReset(t *testing.T) {
	packets := timestampProgramPackets()
	dtsValues := []int64{
		timestampModulus - 7200, timestampModulus - 3600, 0, 3600, 7200, 10800,
		10800 + timestampRate, 0,
	}
	// PTS can run backwards in decode order for reordered pictures.
	ptsOffsets := []int64{7200, 0, 7200, 0, 3600, 7200, 3600, 7200}
	for i, dts := range dtsValues {
		raw := testPES(0xe0, (dts+ptsOffsets[i])%timestampModulus, &dts)
		packets = append(packets, psiPacket(0x100, uint8(i), true, raw))
	}
	result := analyzeFixture(t, bytes.Join(packets, nil))
	if got := result.Report.EventCounts; got["dts_gap"] != 1 || got["dts_regression"] != 1 {
		t.Fatalf("wrong timestamp findings: %+v", result.Report.Events)
	}
	track := result.Report.Timestamps.Tracks[0]
	if *track.Points[2].DTSDelta != 3600 || track.Points[2].Epoch != track.Points[1].Epoch {
		t.Fatalf("normal 33-bit wrap was not extended: %+v", track.Points)
	}
	if track.Points[7].Epoch == track.Points[6].Epoch || result.Report.Timestamps.Epochs[1].Reason != "suspected_reset" {
		t.Fatalf("unsignaled reset should start a suspected interval: %+v", result.Report.Timestamps.Epochs)
	}
	for _, index := range []int{6, 7} {
		finding := result.Report.Events[index-6]
		if finding.Timestamp == nil || *finding.Offset != int64(index+2)*PacketSize ||
			finding.Timestamp.PreviousOffset != int64(index+1)*PacketSize {
			t.Fatalf("incorrect DTS evidence: %+v", finding)
		}
	}
}

func TestLocalHLSDeclaredBreakAndSourceCoordinates(t *testing.T) {
	packets := timestampProgramPackets()
	packets = append(packets, psiPacket(0x100, 0, true, testPES(0xe0, 900000, valuePtr[int64](897000))),
		psiPacket(0x101, 0, true, testPES(0xc0, 898080, nil)),
		psiPacket(0x100, 1, true, testPES(0xe0, 903000, valuePtr[int64](900000))))
	segment := bytes.Join(packets, nil)
	path := writeFixture(t, append(bytes.Clone(segment), segment...))
	manifest := filepath.Join(filepath.Dir(path), "local.m3u8")
	playlist := "#EXTM3U\n#EXTINF:1,\n#EXT-X-BYTERANGE:940@0\nsample.ts\n" +
		"#EXT-X-DISCONTINUITY\n#EXTINF:1,\n#EXT-X-BYTERANGE:940\nsample.ts\n#EXT-X-ENDLIST\n"
	if err := os.WriteFile(manifest, []byte(playlist), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Analyze(context.Background(), manifest, Options{SkipProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	report := result.Report
	if len(report.Segments) != 2 || report.EventCounts["hls_discontinuity"] != 1 ||
		report.EventCounts["dts_regression"] != 0 || len(report.Timestamps.Epochs) != 2 ||
		report.Timestamps.Epochs[1].Reason != "hls_discontinuity" || report.File.DurationSource != "hls" {
		t.Fatalf("playlist accounting: %+v, epochs: %+v", report.EventCounts, report.Timestamps.Epochs)
	}
	secondSegment := report.Segments[1]
	if secondSegment.MediaSequence != "1" || *secondSegment.DeclaredDuration != 1 ||
		secondSegment.Boundary.Status != "declared" || len(secondSegment.Boundary.DTS) != 0 ||
		secondSegment.Tracks[0x100].LastDTS.Ticks != 900000 {
		t.Fatalf("wrong second segment summary: %+v", secondSegment)
	}
	second, err := result.InspectTimestamp(0x100, 2)
	if err != nil || second.Selected.Source == nil || second.Selected.Source.Segment != 2 ||
		second.Selected.Source.Offset != 7*PacketSize || !result.IsSource(path) {
		t.Fatalf("wrong source mapping: %+v, %v", second, err)
	}
	detail, err := result.SegmentTimestamps(context.Background(), 2)
	if err != nil || len(detail.Tracks) != 2 || detail.Tracks[0].PTSCount != 2 {
		t.Fatalf("could not read the selected segment: %+v, %v", detail, err)
	}
	firstPoint := detail.Tracks[0].Points[0]
	if firstPoint.Offset != second.Selected.Offset || firstPoint.Source.Offset != second.Selected.Source.Offset ||
		firstPoint.PacketIndex != 7 {
		t.Fatalf("focused timeline changed the source coordinates: %+v", firstPoint)
	}

	playlist = strings.ReplaceAll(playlist, "sample.ts", "https://example.org/sample.ts")
	if err := os.WriteFile(manifest, []byte(playlist), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Analyze(context.Background(), manifest, Options{SkipProbe: true}); err == nil ||
		!strings.Contains(err.Error(), "local file") {
		t.Fatalf("remote playlist reference accepted: %v", err)
	}
}

func TestTimestampSamplingKeepsEndpoints(t *testing.T) {
	packets := timestampProgramPackets()
	for i := range 1800 {
		packets = append(packets, psiPacket(0x101, uint8(i%16), true, testPES(0xc0, int64(i)*1920, nil)))
	}
	result := analyzeFixture(t, bytes.Join(packets, nil))
	track := result.Report.Timestamps.Tracks[0]
	if track.PTSCount != 1800 || len(track.Points) > maxTimestampPoints ||
		track.Points[0].PTS != 0 || track.Points[len(track.Points)-1].PTS != 1799*1920 {
		t.Fatalf("sample count %d, stored %d, ending %+v",
			track.PTSCount, len(track.Points), track.Points[len(track.Points)-1])
	}
}

func TestPTSBeforeDTSDetection(t *testing.T) {
	packets := timestampProgramPackets()
	dts0 := int64(90000)
	dts1 := int64(93600)
	// Valid frame (PTS == DTS), followed by invalid frame (PTS < DTS by 3600 ticks = -40 ms).
	packets = append(packets,
		psiPacket(0x100, 0, true, testPES(0xe0, dts0, &dts0)),
		psiPacket(0x100, 1, true, testPES(0xe0, dts1-3600, &dts1)),
	)
	result := analyzeFixture(t, bytes.Join(packets, nil))
	if got := result.Report.EventCounts["pts_before_dts"]; got != 1 {
		t.Fatalf("expected 1 pts_before_dts event, got %d (%+v)", got, result.Report.Events)
	}
	ev := result.Report.Events[0]
	if ev.Code != "pts_before_dts" || ev.Level != "warning" || *ev.PacketIndex != 3 ||
		ev.Expected != "PTS >= DTS" || ev.Actual != "-40.000 ms" {
		t.Fatalf("unexpected pts_before_dts event: %+v", ev)
	}
}

func timestampProgramPackets() [][]byte {
	patData := section([]byte{0x00, 0xb0, 0x0d, 0, 1, 0xc1, 0, 0, 0, 1, 0xf0, 0})
	pmtData := section([]byte{0x02, 0xb0, 0x17, 0, 1, 0xc1, 0, 0, 0xe1, 0, 0xf0, 0,
		0x1b, 0xe1, 0, 0xf0, 0, 0x0f, 0xe1, 1, 0xf0, 0})
	return [][]byte{
		psiPacket(0, 0, true, append([]byte{0}, patData...)),
		psiPacket(0x1000, 0, true, append([]byte{0}, pmtData...)),
	}
}

func testPES(id byte, pts int64, dts *int64) []byte {
	header := []byte{0, 0, 1, id, 0, 0, 0x80, 0x80, 5}
	prefix := byte(2)
	if dts != nil {
		header[7], header[8], prefix = 0xc0, 10, 3
	}
	header = append(header, testTimestampBytes(prefix, pts)...)
	if dts != nil {
		header = append(header, testTimestampBytes(1, *dts)...)
	}
	header = append(header, 0xaa)
	binary.BigEndian.PutUint16(header[4:6], uint16(len(header)-6))
	return header
}

func testTimestampBytes(prefix byte, ticks int64) []byte {
	return []byte{prefix<<4 | byte(ticks>>29)&0x0e | 1, byte(ticks >> 22),
		byte(ticks>>14)&0xfe | 1, byte(ticks >> 7), byte(ticks<<1) | 1}
}
