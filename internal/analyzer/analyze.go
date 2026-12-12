package analyzer

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"ts-inspector/internal/locale"
)

const maxEvents = 10000

type scanner struct {
	report              Report
	stats               [nullPID + 1]PIDStats
	continuity          [nullPID + 1]continuity
	pat                 patState
	pmts                map[uint16]pmt
	pmtPIDs             map[uint16]bool
	sections            map[uint16]*sectionAssembler
	clocks              map[uint16]*pcrClock
	clockOrder          []uint16
	declaredClocks      map[uint16]bool
	programClockChanged bool
	binWidth            int64
	timestamps          timestampScan
	codecs              codecScan
	source              *mediaSource
	runs                []packetRun
	scanningPrefix      bool
}

// Analyze scans a TS file or the local ranges in a media playlist.
func Analyze(ctx context.Context, input string, options Options) (*Analysis, error) {
	source, err := openMedia(ctx, input)
	if err != nil {
		return nil, err
	}
	s := newScanner(FileSummary{Name: filepath.Base(source.path), SizeBytes: source.size, PacketSize: PacketSize})
	if !options.SkipProbe {
		s.codecs.tracks = make(map[uint16]*codecTrack)
		s.codecs.source = source
	}
	notify := func(phase string, bytes int64) {
		if options.OnProgress != nil {
			options.OnProgress(Progress{Phase: phase, ReadBytes: bytes, SizeBytes: source.size})
		}
	}
	notify("scan", 0)
	if err := s.scanSource(ctx, source, notify); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.summarizePrograms()
	var codecFindings []Event
	s.report.Streams, s.report.Probe, codecFindings = s.codecs.summarize(s.report.Streams, source)
	for _, finding := range codecFindings {
		s.add(finding)
	}
	s.checkSegmentDurations()
	s.finishTimeline()
	if s.report.File.DurationSeconds == nil && source.duration > 0 {
		s.report.File.DurationSeconds = valuePtr(source.duration)
		s.report.File.DurationSource = "hls"
	}
	if duration := s.report.File.DurationSeconds; duration != nil && *duration > 0 && !s.report.Partial {
		s.report.File.AverageBitrate = valuePtr(float64(source.size) * 8 / *duration)
	}
	if !source.unchangedThrough(len(source.pieces)) {
		return nil, locale.NewError("source file changed during analysis; open it again", "源文件在分析期间已更改，请重新打开")
	}
	source.runs = s.runs
	s.report.Timestamps = s.timestamps.result(s.report.Streams, source)
	for index := range s.report.Events {
		event := &s.report.Events[index]
		if event.Offset != nil {
			event.Source = source.location(*event.Offset)
		}
	}
	s.finalize()
	notify("done", source.size)
	return &Analysis{Report: s.report, source: source}, nil
}

func newScanner(file FileSummary) *scanner {
	s := &scanner{
		report: Report{
			SchemaVersion: 1, ToolVersion: Version, File: file,
			Programs: []Program{}, Streams: []Stream{}, PIDs: []PIDStats{},
			Events: []Event{}, EventCounts: make(map[string]int64),
			Timeline: Timeline{Bins: []TimeBin{}},
		},
		pmts: make(map[uint16]pmt), sections: make(map[uint16]*sectionAssembler),
		clocks: make(map[uint16]*pcrClock), declaredClocks: make(map[uint16]bool),
		timestamps: newTimestampScan(),
	}
	s.createBins()
	return s
}

func (s *scanner) scanSource(ctx context.Context, source *mediaSource, notify func(string, int64)) error {
	reader := bufio.NewReaderSize(nil, 2*syncWindow)
	if !source.playlist {
		return s.scanPiece(ctx, reader, &source.pieces[0], notify)
	}
	s.source = source
	s.report.Segments = make([]SegmentInfo, len(source.pieces))
	previous := 0
	for i, piece := range source.pieces {
		s.report.Segments[i] = piece.SegmentInfo
		if !piece.Initialization {
			if previous != 0 {
				s.report.Segments[i].Boundary = &SegmentBoundary{PreviousSegment: previous, Status: "unknown"}
			}
			previous = piece.Index
		}
	}

	gap := false
	for i := range source.pieces {
		if err := ctx.Err(); err != nil {
			return err
		}
		piece, segment := &source.pieces[i], &s.report.Segments[i]
		where := location{offset: piece.StartOffset, index: s.report.File.PacketCount}
		if piece.Discontinuity {
			s.resetHLSClock(where, "hls_discontinuity")
			if segment.Boundary != nil {
				segment.Boundary.Status = "declared"
			}
			if s.report.File.PacketCount > 0 && piece.Length > 0 {
				s.addAt("hls_discontinuity", "notice", nil, where,
					"The local HLS playlist declares EXT-X-DISCONTINUITY at this segment.", "本地清单为该切片标注了 EXT-X-DISCONTINUITY。")
			}
		} else if gap {
			s.resetHLSClock(where, "hls_gap")
			if segment.Boundary != nil {
				segment.Boundary.Status = "unavailable"
			}
		}
		if !s.scanningPrefix && !piece.Initialization && piece.Error == "" {
			s.saveSegmentStart(piece)
		}
		if err := s.scanPiece(ctx, reader, piece, notify); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var fileError *os.PathError
			if errors.As(err, &fileError) {
				err = fileError.Err
			}
			piece.setError(err)
			segment.Error, segment.chineseError = piece.Error, piece.chineseError
			if segment.Boundary != nil {
				segment.Boundary.Status = "unavailable"
				segment.Boundary.DTS = nil
			}
			s.report.Partial, s.programClockChanged, gap = true, true, true
			s.add(Event{
				Code: "hls_segment_unavailable", Level: "error", Detail: segment.Error, chineseDetail: segment.chineseError,
				Source: &PacketSource{Segment: segment.Index, Name: segment.Name, Offset: segment.SourceOffset},
			})
		} else if !piece.Initialization {
			gap = false
		}
		notify("scan", piece.StartOffset+piece.Length)
	}
	return nil
}

func (s *scanner) scanPiece(ctx context.Context, reader *bufio.Reader, piece *inputPiece, notify func(string, int64)) error {
	file, err := piece.open()
	if err != nil {
		return err
	}
	defer file.Close()
	reader.Reset(io.NewSectionReader(file, piece.SourceOffset, piece.Length))
	return s.scan(ctx, reader, piece.StartOffset, notify)
}

func (s *scanner) resetHLSClock(where location, reason string) {
	s.timestamps.markAll(where, reason)
	s.clearPacketHistory()
	if s.report.File.PacketCount > 0 {
		s.programClockChanged = true
	}
	clear(s.clocks)
	s.clockOrder = s.clockOrder[:0]
}

func (s *scanner) clearPacketHistory() {
	clear(s.continuity[:])
	clear(s.timestamps.pending)
	s.codecs.resetPending()
	for _, assembler := range s.sections {
		assembler.reset()
	}
}

func (s *scanner) scan(ctx context.Context, reader *bufio.Reader, base int64, notify func(string, int64)) error {
	detected, err := probeLayout(reader)
	if err != nil {
		return err
	}
	offset := base + int64(detected.start)
		if detected.start > 0 {
		raw, err := reader.Peek(min(detected.start, 4))
		if err != nil {
			return err
		}
		s.noteSyncLoss(base, int64(detected.start), raw, true)
		s.codecs.disruptAll(base)
		s.clearPacketHistory()
		if _, err := reader.Discard(detected.start); err != nil {
			return err
		}
	}
	lastReport := time.Now()
	for {
		if s.report.File.PacketCount%2048 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			if offset > 0 && time.Since(lastReport) >= 150*time.Millisecond {
				notify("scan", offset)
				lastReport = time.Now()
			}
		}
		data, err := reader.Peek(PacketSize)
		if err == io.EOF {
			if len(data) > 0 {
				s.report.File.TailBytes += int64(len(data))
				where := location{offset, s.report.File.PacketCount, headerHex(data)}
				event := at("trailing_bytes", "warning", nil, where,
					"File ends with an incomplete TS packet or extra bytes.", "文件以不完整的 TS 包或额外字节结尾。")
				event.ByteCount = int64(len(data))
				event.Actual = strconv.Itoa(len(data))
				event.Expected = strconv.Itoa(PacketSize)
				s.add(event)
				s.clearPacketHistory()
			}
			return nil
		}
		if err != nil {
			return err
		}
		if data[0] != 0x47 {
			firstBytes := append([]byte(nil), data[:4]...)
			skipped, recovered, err := resync(ctx, reader)
			if err != nil {
				return err
			}
			s.noteSyncLoss(offset, skipped, firstBytes, recovered)
			s.codecs.disruptAll(offset)
			offset += skipped
			s.clearPacketHistory()
			if !recovered {
				return nil
			}
			continue
		}
		s.consumePacket(data, offset)
		if _, err := reader.Discard(PacketSize); err != nil {
			return err
		}
		offset += PacketSize
	}
}

func (s *scanner) consumePacket(data []byte, offset int64) {
	p, err := parsePacket(data)
	packetIndex := s.report.File.PacketCount
	s.report.File.PacketCount++
	if !s.scanningPrefix {
		s.runs = appendPacketRun(s.runs, packetIndex, offset)
	}

	stats := &s.stats[p.pid]
	stats.PID = p.pid
	stats.Packets++
	binNumber := min(int(offset/s.binWidth), len(s.report.Timeline.Bins)-1)
	bin := &s.report.Timeline.Bins[binNumber]
	bin.Packets++
	bin.ByPID[p.pid]++

	where := location{offset: offset, index: packetIndex}
	evidence := func() location {
		where.header = headerHex(data)
		return where
	}
	if p.tei {
		stats.TransportErrors++
		s.addAt("tei", "error", valuePtr(p.pid), evidence(), "transport_error_indicator is set.", "TS 包头的传输错误标志为 1。")
	}
	if p.scrambling != 0 {
		stats.ScrambledPackets++
		if stats.ScrambledPackets == 1 && p.pid != nullPID {
			s.addAt("scrambled", "notice", valuePtr(p.pid), evidence(), "Transport packet is marked scrambled.", "TS 包头的加扰控制字段已置位。")
		}
	}
	if err != nil {
		s.addAt("packet_invalid", "warning", valuePtr(p.pid), evidence(), err.Error(), locale.Chinese.ErrorText(err))
	}
	if err != nil || p.tei {
		s.continuity[p.pid].seen = false
		s.resetSection(p.pid)
		delete(s.timestamps.pending, p.pid)
		s.codecs.disruptPID(p.pid, offset)
		return
	}
	if p.hasPayload {
		stats.PayloadPackets++
	}
	if p.pid == nullPID {
		return
	}

	cc := s.continuity[p.pid].observe(p, data)
	if cc.mismatch {
		stats.ContinuityErrors++
		event := at("cc_discontinuity", "warning", valuePtr(p.pid), evidence(),
			"Continuity counter differs from the expected value for this PID.", "同一 PID 的连续计数器与预期值不符。")
		event.Expected = strconv.Itoa(int(cc.expected))
		event.Actual = strconv.Itoa(int(p.cc))
		s.add(event)
	}
	if cc.mismatch || p.discontinuity || p.scrambling != 0 {
		s.resetSection(p.pid)
		delete(s.timestamps.pending, p.pid)
		if cc.mismatch || p.scrambling != 0 {
			s.codecs.disruptPID(p.pid, offset)
		} else {
			s.codecs.resetPID(p.pid)
		}
	}
	if p.hasPCR {
		stats.PCRSamples++
	}
	if cc.duplicate {
		stats.Duplicates++
	}
	if p.hasPCR || p.discontinuity {
		s.observeClock(p, evidence(), binNumber)
	}
	if p.discontinuity && s.timestamps.markPID(p.pid, evidence()) {
		s.addAt("pes_discontinuity", "notice", valuePtr(p.pid), where,
			"The TS discontinuity indicator starts a new timestamp comparison interval.", "TS 包中的不连续标记开启了新的时间戳区间。")
	}
	if cc.duplicate || p.scrambling != 0 || !p.hasPayload {
		return
	}
	if p.pid == 0 || s.pmtPIDs[p.pid] {
		s.feedSection(p, evidence())
	} else if !s.scanningPrefix {
		s.readTimestamp(p, data, where)
		s.codecs.consume(p, where)
	}
}

func (s *scanner) feedSection(p packet, where location) {
	assembler := s.sections[p.pid]
	if assembler == nil {
		assembler = &sectionAssembler{}
		s.sections[p.pid] = assembler
	}
	err := assembler.feed(p.payload, p.pusi, where, func(data []byte, start location) {
		s.acceptSection(p.pid, data, start)
	})
	if err != nil {
		s.addAt("psi_invalid", "warning", valuePtr(p.pid), where, err.Error(), locale.Chinese.ErrorText(err))
	}
}

func (s *scanner) resetSection(pid uint16) {
	if assembler := s.sections[pid]; assembler != nil {
		assembler.reset()
	}
}

func (s *scanner) noteSyncLoss(offset, skipped int64, raw []byte, recovered bool) {
	s.report.File.SkippedBytes += skipped
	where := location{offset, s.report.File.PacketCount, headerHex(raw)}
	detail := "Could not reestablish 188-byte alignment before the end of the file."
	chinese := "到达文件末尾前未能恢复 188 字节包对齐。"
	if recovered {
		detail = "Skipped bytes before recovering 188-byte packet alignment."
		chinese = "跳过了部分字节，已恢复 188 字节包对齐。"
	}
	event := at("sync_loss", "error", nil, where, detail, chinese)
	event.ByteCount = skipped
	s.add(event)
}

func (s *scanner) finalize() {
	for _, stats := range s.stats {
		if stats.Packets > 0 {
			s.report.PIDs = append(s.report.PIDs, stats)
		}
	}
	sort.SliceStable(s.report.Events, func(i, j int) bool {
		left, right := s.report.Events[i].Offset, s.report.Events[j].Offset
		return left != nil && (right == nil || *left < *right)
	})
}

func at(code, level string, pid *uint16, where location, detail, chinese string) Event {
	return Event{
		Code: code, Level: level, PID: pid, Detail: detail, HeaderHex: where.header,
		Offset: valuePtr(where.offset), PacketIndex: valuePtr(where.index), chineseDetail: chinese,
	}
}

func (s *scanner) addAt(code, level string, pid *uint16, where location, detail, chinese string) {
	s.add(at(code, level, pid, where, detail, chinese))
}

func (s *scanner) add(event Event) {
	s.report.EventCount++
	s.report.EventCounts[event.Code]++
	var segment *SegmentInfo
	if event.Source != nil && s.source != nil {
		segment = &s.report.Segments[event.Source.Segment-1]
	} else if event.Offset != nil {
		segment = s.segmentAt(*event.Offset)
	}
	if segment != nil {
		segment.EventCount++
		switch event.Code {
		case "cc_discontinuity":
			segment.ContinuityErrors++
		case "tei":
			segment.TransportErrors++
		}
	}
	if len(s.report.Events) < maxEvents {
		s.report.Events = append(s.report.Events, event)
	}
}

func headerHex(data []byte) string {
	if len(data) > 4 {
		data = data[:4]
	}
	return strings.ToUpper(hex.EncodeToString(data))
}

func sameSnapshot(before, after os.FileInfo) bool {
	return after != nil && os.SameFile(before, after) &&
		before.Size() == after.Size() && before.ModTime().Equal(after.ModTime())
}

func (a *Analysis) IsSource(path string) bool {
	return a.source.isSource(path)
}

func (a *Analysis) InspectEvent(index int) (Evidence, error) {
	if index < 0 || index >= len(a.Report.Events) {
		return Evidence{}, locale.Errorf("event index %d is out of range", "事件索引 %d 超出范围", index)
	}
	event := a.Report.Events[index]
	if event.Offset == nil {
		return Evidence{}, locale.NewError("this event has no packet offset", "此事件没有包偏移")
	}
	return a.source.inspect(*event.Offset, event.ByteCount, event.Code)
}
