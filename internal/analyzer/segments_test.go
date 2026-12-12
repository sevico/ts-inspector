package analyzer

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPlaylistBoundaryObservations(t *testing.T) {
	var cases = []struct {
		name       string
		firstDTS   int64
		wantDelta  int64
		wantStatus string
	}{
		{"continuous", 10800, 3600, "continuous"},
		{"regression", 0, -7200, "suspected"},
		{"gap", 360000, 352800, "suspected"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			packets := timestampProgramPackets()
			for i := range 3 {
				dts := int64(i) * 3600
				packets = append(packets, psiPacket(0x100, uint8(i), true, testPES(0xe0, dts+7200, &dts)))
			}
			path := writeFixture(t, bytes.Join(packets, nil))
			dir := filepath.Dir(path)
			var next [][]byte
			for i := range 3 {
				dts := tc.firstDTS + int64(i)*3600
				next = append(next, psiPacket(0x100, uint8(i+3), true, testPES(0xe0, dts+7200, &dts)))
			}
			if err := os.WriteFile(filepath.Join(dir, "next.ts"), bytes.Join(next, nil), 0o600); err != nil {
				t.Fatal(err)
			}
			playlist := filepath.Join(dir, "local.m3u8")
			content := "#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:9007199254740992\n#EXTINF:1,\nsample.ts\n#EXTINF:2,\nnext.ts\n"
			if err := os.WriteFile(playlist, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			analysis, err := Analyze(context.Background(), playlist, Options{SkipProbe: true})
			if err != nil {
				t.Fatal(err)
			}
			segment := analysis.Report.Segments[1]
			if segment.MediaSequence != "9007199254740993" || *segment.DeclaredDuration != 2 ||
				segment.Boundary.Status != tc.wantStatus || len(segment.Boundary.DTS) != 1 {
				t.Fatalf("wrong segment summary: %+v, boundary %+v", segment, segment.Boundary)
			}
			clock := segment.Boundary.DTS[0]
			track := segment.Tracks[0x100]
			if clock.DeltaTicks != tc.wantDelta || clock.PreviousOffset != 4*PacketSize || clock.Offset != 5*PacketSize ||
				track.FirstDTS.Ticks != tc.firstDTS || track.LastDTS.Ticks != tc.firstDTS+7200 {
				t.Fatalf("wrong boundary observation %+v, track %+v", clock, track)
			}
		})
	}
}

func TestPlaylistKeepsReadableSegmentsAfterMissingOrInvalidInput(t *testing.T) {
	packets := timestampProgramPackets()
	for i := range 3 {
		dts := int64(i) * 3600
		packets = append(packets, psiPacket(0x100, uint8(i), true, testPES(0xe0, dts+7200, &dts)))
	}
	data := bytes.Join(packets, nil)
	dir := filepath.Dir(writeFixture(t, data))
	if err := os.WriteFile(filepath.Join(dir, "bad.ts"), make([]byte, 3*PacketSize), 0o600); err != nil {
		t.Fatal(err)
	}
	playlist := filepath.Join(dir, "local.m3u8")
	content := "#EXTM3U\n#EXTINF:1,\nsample.ts\n#EXTINF:1,\nmissing.ts\n#EXTINF:1,\nbad.ts\n#EXTINF:1,\nsample.ts\n"
	if err := os.WriteFile(playlist, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	analysis, err := Analyze(context.Background(), playlist, Options{SkipProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	report := analysis.Report
	if !report.Partial || report.File.PacketCount != 10 || report.File.AverageBitrate != nil ||
		report.EventCounts["hls_segment_unavailable"] != 2 || report.EventCounts["dts_regression"] != 0 ||
		report.EventCounts["cc_discontinuity"] != 0 {
		t.Fatalf("wrong partial result: %+v, events %+v", report.File, report.Events)
	}
	for index := 1; index <= 2; index++ {
		segment := report.Segments[index]
		if segment.Error == "" || segment.EventCount != 1 || report.Events[index-1].Source.Segment != index+1 {
			t.Fatalf("missing row diagnostic: %+v", segment)
		}
		if _, err := analysis.SegmentTimestamps(context.Background(), index+1); err == nil {
			t.Fatal("unavailable segment should not be rescanned")
		}
	}
	last := report.Segments[3]
	if last.Boundary.Status != "unavailable" || last.StartOffset != int64(len(data)+3*PacketSize) ||
		report.Timestamps.Epochs[1].Reason != "hls_gap" {
		t.Fatalf("gap must separate comparison intervals: %+v, %+v", last, report.Timestamps.Epochs)
	}
	evidence, err := analysis.InspectOffset(last.Tracks[0x100].FirstDTS.Offset)
	if err != nil || evidence.Selected.Source.Segment != 4 || evidence.Selected.Source.Offset != 2*PacketSize {
		t.Fatalf("wrong post-gap packet evidence: %+v, %v", evidence, err)
	}
	detail, err := AnalyzeSegmentTimestamps(context.Background(), playlist, 4)
	if err != nil {
		t.Fatal(err)
	}
	point := detail.Tracks[0].Points[0]
	if point.Offset != last.Tracks[0x100].FirstDTS.Offset || point.PacketIndex != 7 ||
		point.Source == nil || *point.Source != *evidence.Selected.Source {
		t.Fatalf("wrong focused packet coordinates after unavailable ranges: %+v", point)
	}
}

func TestSegmentTimestampsInheritInitializationTables(t *testing.T) {
	packets := timestampProgramPackets()
	for i := range 3 {
		dts := int64(i) * 3600
		packets = append(packets,
			psiPacket(0x100, uint8(i), true, testPES(0xe0, dts+7200, &dts)),
			psiPacket(0x101, uint8(i), true, testPES(0xc0, dts+5280, nil)),
		)
	}
	dir := filepath.Dir(writeFixture(t, bytes.Join(packets, nil)))
	playlist := filepath.Join(dir, "local.m3u8")
	content := "#EXTM3U\n#EXT-X-MAP:URI=\"sample.ts\",BYTERANGE=\"376@0\"\n" +
		"#EXT-X-MEDIA-SEQUENCE:37\n#EXTINF:1,\n#EXT-X-BYTERANGE:1128@376\nsample.ts\n"
	if err := os.WriteFile(playlist, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	analysis, err := Analyze(context.Background(), playlist, Options{SkipProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if analysis.Report.Segments[0].MediaSequence != "" || analysis.Report.Segments[1].MediaSequence != "37" {
		t.Fatalf("initialization consumed a media sequence: %+v", analysis.Report.Segments)
	}
	detail, err := analysis.SegmentTimestamps(context.Background(), 2)
	if err != nil || len(detail.AVOffsets) != 1 || detail.AVOffsets[0].DeltaTicks != -1920 {
		t.Fatalf("expected common program clock in the focused range: %+v, %v", detail, err)
	}
	if point := detail.Tracks[0].Points[0]; point.Source == nil || point.Source.Offset != 376 || point.PacketIndex != 2 {
		t.Fatalf("wrong initialization range coordinates: %+v", point)
	}
}

func TestSegmentTimestampsApplyPMTUpdateWithInheritedPAT(t *testing.T) {
	dir := filepath.Dir(writeFixture(t, bytes.Join(timestampProgramPackets(), nil)))
	pmtUpdate := section([]byte{
		0x02, 0xb0, 0x1d, 0, 1, 0xc3, 0, 0, 0xe1, 0, 0xf0, 0,
		0x1b, 0xe1, 0, 0xf0, 0, 0x06, 0xe1, 2, 0xf0, 0x06, 0x05, 0x04, 'A', 'C', '-', '3',
	})
	media := [][]byte{psiPacket(0x1000, 1, true, append([]byte{0}, pmtUpdate...))}
	for i := range 3 {
		dts := int64(i) * 3600
		media = append(media,
			psiPacket(0x100, uint8(i), true, testPES(0xe0, dts+7200, &dts)),
			psiPacket(0x102, uint8(i), true, testPES(0xbd, dts+5280, nil)),
		)
	}
	if err := os.WriteFile(filepath.Join(dir, "media.ts"), bytes.Join(media, nil), 0o600); err != nil {
		t.Fatal(err)
	}
	playlist := filepath.Join(dir, "local.m3u8")
	content := "#EXTM3U\n#EXT-X-MAP:URI=\"sample.ts\"\n#EXTINF:1,\nmedia.ts\n"
	if err := os.WriteFile(playlist, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	analysis, err := Analyze(ctx, playlist, Options{SkipProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if track := analysis.Report.Segments[1].Tracks[0x102]; track == nil || track.PTSCount != 3 {
		t.Fatalf("expected the updated PMT's private audio in the full analysis, got %+v", track)
	}
	detail, err := analysis.SegmentTimestamps(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Tracks) != 2 || detail.Tracks[1].PID != 0x102 || detail.Tracks[1].PTSCount != 3 {
		t.Fatalf("expected private audio timestamps in the focus report, got %+v", detail.Tracks)
	}
	if len(detail.AVOffsets) != 1 || detail.AVOffsets[0].DeltaTicks != -1920 {
		t.Fatalf("expected audio and video in the same program clock, got %+v", detail.AVOffsets)
	}
	direct, err := AnalyzeSegmentTimestamps(ctx, playlist, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(direct, detail) {
		t.Fatalf("direct focus differs from rescan: got %+v, want %+v", direct, detail)
	}
}

func TestPlaylistDurationMismatchDetection(t *testing.T) {
	buildSegment := func(startFrame int, count int) []byte {
		packets := timestampProgramPackets()
		for i := range count {
			dts := int64(startFrame+i) * 3600
			packets = append(packets, psiPacket(0x100, uint8(i%16), true, testPES(0xe0, dts+3600, &dts)))
		}
		return bytes.Join(packets, nil)
	}
	dir := t.TempDir()
	// 15 frames at 25 fps = 0.600 s observed duration.
	if err := os.WriteFile(filepath.Join(dir, "seg0.ts"), buildSegment(0, 15), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "seg1.ts"), buildSegment(15, 15), 0o600); err != nil {
		t.Fatal(err)
	}
	// seg0 declares 3.0 s (diff 2.4 s -> mismatch); seg1 declares 1.0 s (diff 0.4 s -> within 0.75 s rounding tolerance).
	playlist := filepath.Join(dir, "duration.m3u8")
	content := "#EXTM3U\n#EXTINF:3.000,\nseg0.ts\n#EXTINF:1,\nseg1.ts\n#EXT-X-ENDLIST\n"
	if err := os.WriteFile(playlist, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	analysis, err := Analyze(context.Background(), playlist, Options{SkipProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := analysis.Report.EventCounts["hls_duration_mismatch"]; got != 1 {
		t.Fatalf("expected 1 hls_duration_mismatch event, got %d (%+v)", got, analysis.Report.Events)
	}
	ev := analysis.Report.Events[0]
	if ev.Source == nil || ev.Source.Segment != 1 || ev.Expected != "3.000 s" || ev.Actual != "0.600 s" {
		t.Fatalf("unexpected duration mismatch event: %+v (source %+v)", ev, ev.Source)
	}
}
