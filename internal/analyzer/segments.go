package analyzer

import (
	"bufio"
	"context"
	"maps"
	"os"

	"ts-inspector/internal/locale"
)

func (s *scanner) segmentAt(offset int64) *SegmentInfo {
	if s.source != nil {
		if piece := s.source.at(offset); piece != nil {
			return &s.report.Segments[piece.Index-1]
		}
	}
	return nil
}

func (s *scanner) recordSegmentTimestamp(pid uint16, kind string, point TimestampPoint) {
	segment := s.segmentAt(point.Offset)
	if segment == nil || segment.Initialization {
		return
	}
	if segment.Tracks == nil {
		segment.Tracks = make(map[uint16]*SegmentTrack)
	}
	clock := SegmentClock{Ticks: point.PTS, Offset: point.Offset, PacketIndex: point.PacketIndex}
	track := segment.Tracks[pid]
	if track == nil {
		track = &SegmentTrack{Kind: kind, FirstPTS: clock}
		segment.Tracks[pid] = track
	}
	track.PTSCount++
	track.LastPTS = clock
	if point.DTS != nil {
		clock.Ticks = *point.DTS
		if track.DTSCount == 0 {
			track.FirstDTS, track.LastDTS = valuePtr(clock), valuePtr(clock)
		}
		*track.LastDTS = clock
		track.DTSCount++
	}
}

func (s *scanner) recordSegmentBoundary(pid uint16, previous, offset, delta int64, issue string, missingDTS bool) {
	segment := s.segmentAt(offset)
	if segment == nil || segment.Boundary == nil {
		return
	}
	boundary := segment.Boundary
	preceding := s.segmentAt(previous)
	if preceding == nil || preceding.Index != boundary.PreviousSegment ||
		boundary.Status == "declared" || boundary.Status == "unavailable" {
		return
	}
	if issue != "" {
		boundary.Status = "suspected"
	} else if !missingDTS && boundary.Status == "unknown" {
		boundary.Status = "continuous"
	}
	boundary.DTS = append(boundary.DTS, SegmentDTS{
		PID: pid, DeltaTicks: delta, PreviousOffset: previous, Offset: offset, Issue: issue,
	})
}

func (s *scanner) saveSegmentStart(piece *inputPiece) {
	piece.firstPacket = s.report.File.PacketCount
	piece.pat, piece.transportID = s.pat, s.report.TransportID
	piece.pat.sections = maps.Clone(s.pat.sections)
	piece.pmts, piece.pmtPIDs = maps.Clone(s.pmts), maps.Clone(s.pmtPIDs)
}

// AnalyzeSegmentTimestamps reads the selected range with its preceding program tables
// and aggregate packet numbering.
func AnalyzeSegmentTimestamps(ctx context.Context, input string, index int) (TimestampReport, error) {
	source, err := openMedia(ctx, input)
	if err != nil {
		return TimestampReport{}, err
	}
	piece, err := source.mediaSegment(index)
	if err != nil {
		return TimestampReport{}, err
	}
	if index > 1 {
		prefix := *source
		prefix.pieces, prefix.size = source.pieces[:index-1], piece.StartOffset
		s := newScanner(FileSummary{SizeBytes: prefix.size, PacketSize: PacketSize})
		s.scanningPrefix = true
		if err := s.scanSource(ctx, &prefix, func(string, int64) {}); err != nil {
			return TimestampReport{}, err
		}
		s.saveSegmentStart(piece)
	}
	result, err := source.scanSegmentTimestamps(ctx, piece)
	if err != nil {
		return TimestampReport{}, err
	}
	if !source.unchangedThrough(index) {
		return TimestampReport{}, locale.NewError("source file changed during analysis; open it again", "源文件在分析期间已更改，请重新打开")
	}
	return result, nil
}

// SegmentTimestamps rescans the selected range using the original analysis's coordinates.
func (a *Analysis) SegmentTimestamps(ctx context.Context, index int) (TimestampReport, error) {
	piece, err := a.source.mediaSegment(index)
	if err != nil {
		return TimestampReport{}, err
	}
	return a.source.scanSegmentTimestamps(ctx, piece)
}

func (source *mediaSource) mediaSegment(index int) (*inputPiece, error) {
	if !source.playlist || index < 1 || index > len(source.pieces) {
		return nil, locale.Errorf("segment %d is outside the playlist", "切片 %d 超出播放清单范围", index)
	}
	piece := &source.pieces[index-1]
	if piece.Initialization || piece.Error != "" {
		return nil, locale.NewError("the selected segment has no readable media timestamps", "所选切片没有可读取的媒体时间戳")
	}
	return piece, nil
}

func (source *mediaSource) scanSegmentTimestamps(ctx context.Context, piece *inputPiece) (TimestampReport, error) {
	if err := ctx.Err(); err != nil {
		return TimestampReport{}, err
	}
	playlist, err := os.Stat(source.path)
	if err != nil || !sameSnapshot(source.stamp, playlist) {
		return TimestampReport{}, locale.NewError("playlist changed since analysis; open it again", "播放清单自分析后已更改，请重新打开")
	}
	s := newScanner(FileSummary{SizeBytes: piece.StartOffset + piece.Length, PacketCount: piece.firstPacket, PacketSize: PacketSize})
	// A cut can inherit PAT/PMT from an initialization range or earlier media.
	s.pat, s.report.TransportID = piece.pat, piece.transportID
	s.pat.sections = maps.Clone(piece.pat.sections)
	maps.Copy(s.pmts, piece.pmts)
	s.pmtPIDs = maps.Clone(piece.pmtPIDs)
	s.timestamps.updatePrograms(s.pmts)
	reader := bufio.NewReaderSize(nil, 2*syncWindow)
	if err := s.scanPiece(ctx, reader, piece, func(string, int64) {}); err != nil {
		return TimestampReport{}, err
	}
	info, err := os.Stat(piece.path)
	if err != nil || !sameSnapshot(piece.stamp, info) {
		return TimestampReport{}, locale.NewError("segment changed while reading timestamps; open the playlist again",
			"切片在读取时间戳期间已更改，请重新打开播放清单")
	}
	if err := ctx.Err(); err != nil {
		return TimestampReport{}, err
	}
	s.summarizePrograms()
	return s.timestamps.result(s.report.Streams, source), nil
}

// InspectOffset reads packet evidence at a plotted or reported aggregate offset.
func (a *Analysis) InspectOffset(offset int64) (Evidence, error) {
	return a.source.inspect(offset, 0, "")
}
