package analyzer

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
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

// SegmentTimestamps rescans just the selected local range for a denser timeline.
// It uses the original aggregate coordinates and creates local clock epochs.
func (a *Analysis) SegmentTimestamps(ctx context.Context, index int) (TimestampReport, error) {
	if !a.source.playlist || index < 1 || index > len(a.source.pieces) {
		return TimestampReport{}, fmt.Errorf("segment %d is outside the playlist", index)
	}
	piece := &a.source.pieces[index-1]
	if piece.Initialization || piece.Error != "" {
		return TimestampReport{}, errors.New("the selected segment has no readable media timestamps")
	}
	if err := ctx.Err(); err != nil {
		return TimestampReport{}, err
	}
	playlist, err := os.Stat(a.source.path)
	if err != nil || !sameSnapshot(a.source.stamp, playlist) {
		return TimestampReport{}, errors.New("playlist changed since analysis; open it again")
	}
	s := newScanner(FileSummary{SizeBytes: piece.StartOffset + piece.Length, PacketCount: piece.firstPacket, PacketSize: PacketSize})
	// A cut can inherit PAT/PMT from an initialization range or earlier media.
	s.pmts, s.pmtPIDs = maps.Clone(piece.pmts), maps.Clone(piece.pmtPIDs)
	s.timestamps.updatePrograms(s.pmts)
	reader := bufio.NewReaderSize(nil, 2*syncWindow)
	if err := s.scanPiece(ctx, reader, piece, func(string, int64) {}); err != nil {
		return TimestampReport{}, err
	}
	info, err := os.Stat(piece.path)
	if err != nil || !sameSnapshot(piece.stamp, info) {
		return TimestampReport{}, errors.New("segment changed while reading timestamps; open the playlist again")
	}
	if err := ctx.Err(); err != nil {
		return TimestampReport{}, err
	}
	return s.timestamps.result(a.Report.Streams, a.source), nil
}

// InspectOffset reads packet evidence at a plotted or reported aggregate offset.
func (a *Analysis) InspectOffset(offset int64) (Evidence, error) {
	return a.source.inspect(offset, 0, "")
}
