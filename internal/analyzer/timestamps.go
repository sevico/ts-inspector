package analyzer

import (
	"fmt"
	"slices"
	"sort"
)

const (
	maxTimestampPoints = 512
	maxTimestampEpochs = 4096
	maxAVOffsets       = 2048
)

type timestampStream struct {
	kind    string
	program int
}

type timestampStart struct {
	point TimestampPoint
	kind  string
}

type timestampEpochState struct {
	report TimestampEpoch
	starts map[uint16]timestampStart
}

type timestampBoundary struct {
	offset int64
	reason string
}

type timestampTrackState struct {
	report          TimestampTrack
	last            TimestampPoint
	lastDTS         *TimestampPoint
	adjacent        int64
	intervals       []int64
	stride          int64
	afterMissingDTS bool
}

type timestampScan struct {
	pending         map[uint16]pesHeader
	streams         map[uint16]timestampStream
	clockPrograms   map[uint16][]int
	tracks          map[uint16]*timestampTrackState
	active          map[int]*timestampEpochState
	boundaries      map[int]timestampBoundary
	defaultBoundary timestampBoundary
	epochs          []TimestampEpoch
	epochCount      int
	avOffsets       []AVStartOffset
}

func newTimestampScan() timestampScan {
	return timestampScan{
		pending:         make(map[uint16]pesHeader),
		streams:         make(map[uint16]timestampStream),
		clockPrograms:   make(map[uint16][]int),
		tracks:          make(map[uint16]*timestampTrackState),
		active:          make(map[int]*timestampEpochState),
		boundaries:      make(map[int]timestampBoundary),
		defaultBoundary: timestampBoundary{reason: "initial"},
	}
}

func (t *timestampScan) updatePrograms(programs map[uint16]pmt) {
	clear(t.streams)
	clear(t.clockPrograms)
	for number, table := range programs {
		if table.pcrPID != nullPID {
			t.clockPrograms[table.pcrPID] = append(t.clockPrograms[table.pcrPID], int(number))
		}
		for _, stream := range table.streams {
			if stream.Kind != "audio" && stream.Kind != "video" {
				continue
			}
			group := int(number)
			if _, shared := t.streams[stream.PID]; shared {
				// A PID shared by multiple programs stays inspectable but has no
				// unique program clock for cross-track comparisons.
				group = -int(stream.PID) - 1
			}
			t.streams[stream.PID] = timestampStream{program: group, kind: stream.Kind}
		}
	}
}

func (t *timestampScan) group(pid uint16) (int, string) {
	if stream, known := t.streams[pid]; known {
		return stream.program, stream.kind
	}
	return -int(pid) - 1, ""
}

func (t *timestampScan) markAll(where location, reason string) {
	groups := make([]int, 0, len(t.active))
	for group := range t.active {
		groups = append(groups, group)
	}
	sort.Ints(groups)
	for _, group := range groups {
		t.closeEpoch(group)
	}
	clear(t.pending)
	clear(t.boundaries)
	t.defaultBoundary = timestampBoundary{where.offset, reason}
}

func (t *timestampScan) markPID(pid uint16, where location) bool {
	group, _ := t.group(pid)
	cut := false
	for _, clockGroup := range t.clockPrograms[pid] {
		if t.active[clockGroup] != nil {
			cut = t.markGroup(clockGroup, where, "ts_discontinuity") || cut
		}
	}
	if track := t.tracks[pid]; track != nil && t.active[group] != nil &&
		track.last.Epoch == t.active[group].report.ID {
		cut = t.markGroup(group, where, "ts_discontinuity") || cut
	}
	return cut
}

func (t *timestampScan) markGroup(group int, where location, reason string) bool {
	if t.active[group] == nil {
		return false
	}
	for pid := range t.pending {
		if currentGroup, _ := t.group(pid); currentGroup == group {
			delete(t.pending, pid)
		}
	}
	t.closeEpoch(group)
	t.boundaries[group] = timestampBoundary{where.offset, reason}
	return true
}

func (t *timestampScan) closeEpoch(group int) {
	epoch := t.active[group]
	if epoch == nil {
		return
	}
	delete(t.active, group)
	if epoch.report.Program == nil || len(t.avOffsets) >= maxAVOffsets {
		return
	}
	var video, audio []uint16
	for pid, sample := range epoch.starts {
		switch sample.kind {
		case "video":
			video = append(video, pid)
		case "audio":
			audio = append(audio, pid)
		}
	}
	slices.Sort(video)
	slices.Sort(audio)
	for _, videoPID := range video {
		for _, audioPID := range audio {
			if len(t.avOffsets) == maxAVOffsets {
				return
			}
			v, a := epoch.starts[videoPID].point, epoch.starts[audioPID].point
			t.avOffsets = append(t.avOffsets, AVStartOffset{
				Program: *epoch.report.Program, Epoch: epoch.report.ID, VideoPID: videoPID, AudioPID: audioPID,
				VideoOffset: v.Offset, AudioOffset: a.Offset, DeltaTicks: a.RelativePTS - v.RelativePTS,
			})
		}
	}
}

func (t *timestampScan) epoch(group int, where location, rawPTS int64) *timestampEpochState {
	epoch := t.active[group]
	if epoch != nil {
		return epoch
	}
	start, specific := t.boundaries[group]
	if !specific {
		start = t.defaultBoundary
		if start.reason == "initial" {
			start.offset = where.offset
		}
	}
	t.epochCount++
	info := TimestampEpoch{ID: t.epochCount, StartOffset: start.offset, Reason: start.reason, OriginPTS: rawPTS}
	if group >= 0 {
		info.Program = valuePtr(uint16(group))
	}
	if len(t.epochs) < maxTimestampEpochs {
		t.epochs = append(t.epochs, info)
	}
	epoch = &timestampEpochState{report: info, starts: make(map[uint16]timestampStart)}
	t.active[group] = epoch
	return epoch
}

func (s *scanner) readTimestamp(p packet, raw []byte, where location) {
	t := &s.timestamps
	header, waiting := t.pending[p.pid]
	if p.pusi {
		if len(p.payload) >= 4 && (p.payload[0] != 0 || p.payload[1] != 0 || p.payload[2] != 1) {
			delete(t.pending, p.pid)
			return
		}
		where.header = headerHex(raw)
		header = pesHeader{start: where}
	} else if !waiting {
		return
	}
	group, kind := t.group(p.pid)
	value, found, done := header.append(p.payload, kind != "")
	if !done {
		t.pending[p.pid] = header
		return
	}
	delete(t.pending, p.pid)
	if !found {
		return
	}
	if kind == "" {
		kind = value.kind
	}
	s.observeTimestamp(p.pid, group, kind, header.start, value)
}

func (s *scanner) observeTimestamp(pid uint16, group int, kind string, where location, value pesTimestamp) {
	t := &s.timestamps
	epoch := t.epoch(group, where, value.pts)
	track := t.tracks[pid]
	if track == nil {
		track = &timestampTrackState{report: TimestampTrack{PID: pid, Kind: kind}, stride: 1}
		t.tracks[pid] = track
	}
	adjacent := epoch.report.OriginPTS
	if track.last.Epoch == epoch.report.ID {
		adjacent = track.adjacent
	} else {
		track.lastDTS = nil
		track.intervals = track.intervals[:0]
		track.afterMissingDTS = false
	}
	point := TimestampPoint{
		Epoch: epoch.report.ID, Offset: where.offset, PacketIndex: where.index,
		PTS: value.pts, DTS: value.dts,
	}
	var extendedDTS int64
	if value.dts != nil {
		extendedDTS = extendTicks(*value.dts, adjacent)
		point.RelativeDTS = valuePtr(extendedDTS - epoch.report.OriginPTS)
		s.compareDTS(pid, where, track, &point)
		if point.DTSDelta != nil && *point.DTSDelta < 0 {
			t.markGroup(group, where, "suspected_reset")
			epoch = t.epoch(group, where, value.pts)
			point.Epoch = epoch.report.ID
			extendedDTS = extendTicks(*value.dts, epoch.report.OriginPTS)
			point.RelativeDTS = valuePtr(extendedDTS - epoch.report.OriginPTS)
		}
		adjacent = extendedDTS
		track.report.DTSCount++
	} else {
		track.afterMissingDTS = true
	}
	presentation := extendTicks(value.pts, adjacent)
	point.RelativePTS = presentation - epoch.report.OriginPTS
	if value.dts != nil && presentation < extendedDTS {
		delta := presentation - extendedDTS
		event := at("pts_before_dts", "warning", valuePtr(pid), where,
			"Presentation timestamp is earlier than decode timestamp in the same PES header.",
			"同一 PES 包头中的显示时间戳（PTS）早于解码时间戳（DTS）。")
		event.Expected = "PTS >= DTS"
		event.Actual = fmt.Sprintf("%+.3f ms", float64(delta)*1000/timestampRate)
		s.add(event)
	}
	track.adjacent = presentation
	if point.RelativeDTS != nil {
		track.adjacent = adjacent
		track.lastDTS = &point
		track.afterMissingDTS = false
	}
	if _, seen := epoch.starts[pid]; !seen {
		epoch.starts[pid] = timestampStart{point, kind}
	}
	track.store(point)
	s.recordSegmentTimestamp(pid, kind, point)
}

func (s *scanner) compareDTS(pid uint16, where location, track *timestampTrackState, current *TimestampPoint) {
	if track.lastDTS == nil {
		return
	}
	previous := track.lastDTS
	delta := *current.RelativeDTS - *previous.RelativeDTS
	current.DTSDelta = valuePtr(delta)

	// Start conservatively, then adapt to the recent cadence. Missing DTS
	// values may make adjacent observations sparse, so don't test such gaps.
	limit := int64(2 * timestampRate)
	if len(track.intervals) >= 4 {
		var sorted [9]int64
		values := sorted[:len(track.intervals)]
		copy(values, track.intervals)
		slices.Sort(values)
		limit = max(timestampRate/2, 6*values[len(values)/2])
	}
	var code, detail, chinese string
	switch {
	case delta < 0:
		code, detail = "dts_regression", "Decode timestamp moved backwards within the observed clock sequence."
		chinese = "处理正常回绕后，同一 PID 的解码时间戳向后跳变。"
	case !track.afterMissingDTS && delta > limit:
		code, detail = "dts_gap", "Adjacent observed decode timestamps exceeded the recent cadence limit."
		chinese = "相邻已记录的 DTS 间隔超过当前参考值。"
	case !track.afterMissingDTS && delta > 0:
		if len(track.intervals) == 9 {
			copy(track.intervals, track.intervals[1:])
			track.intervals = track.intervals[:8]
		}
		track.intervals = append(track.intervals, delta)
	}
	s.recordSegmentBoundary(pid, previous.Offset, current.Offset, delta, code, track.afterMissingDTS)
	if code == "" {
		return
	}
	track.intervals = track.intervals[:0]
	event := at(code, "notice", valuePtr(pid), where, detail, chinese)
	event.Actual = fmt.Sprintf("%+.3f ms", float64(delta)*1000/timestampRate)
	if code == "dts_gap" {
		event.Expected = fmt.Sprintf("≤ %.3f ms", float64(limit)*1000/timestampRate)
	}
	event.Timestamp = &TimestampEvidence{
		PreviousDTS: *previous.DTS, DTS: *current.DTS, DeltaTicks: delta, PreviousOffset: previous.Offset,
	}
	s.add(event)
}

// Uniformly thin long tracks while keeping the first and final PES samples.
func (t *timestampTrackState) store(point TimestampPoint) {
	index := t.report.PTSCount
	t.report.PTSCount++
	t.last = point
	if index%t.stride != 0 {
		return
	}
	if len(t.report.Points) == maxTimestampPoints {
		for i := range maxTimestampPoints / 2 {
			t.report.Points[i] = t.report.Points[2*i]
		}
		t.report.Points = t.report.Points[:maxTimestampPoints/2]
		t.stride *= 2
	}
	t.report.Points = append(t.report.Points, point)
}

func (t *timestampScan) result(streams []Stream, source *mediaSource) TimestampReport {
	result := TimestampReport{ClockHz: timestampRate, EpochCount: t.epochCount, Tracks: []TimestampTrack{},
		Epochs: []TimestampEpoch{}, AVOffsets: []AVStartOffset{}}
	for group := range t.active {
		t.closeEpoch(group)
	}
	if len(t.epochs) > 0 {
		result.Epochs = t.epochs
	}
	if len(t.avOffsets) > 0 {
		result.AVOffsets = t.avOffsets
		sort.Slice(result.AVOffsets, func(i, j int) bool {
			left, right := result.AVOffsets[i], result.AVOffsets[j]
			if left.Epoch != right.Epoch {
				return left.Epoch < right.Epoch
			}
			if left.VideoPID != right.VideoPID {
				return left.VideoPID < right.VideoPID
			}
			return left.AudioPID < right.AudioPID
		})
	}
	kinds := make(map[uint16]string, len(streams))
	for _, stream := range streams {
		kinds[stream.PID] = stream.Kind
	}
	for _, track := range t.tracks {
		report := track.report
		if kind := kinds[report.PID]; kind == "video" || kind == "audio" {
			report.Kind = kind
		}
		if report.Points[len(report.Points)-1].Offset != track.last.Offset {
			if len(report.Points) == maxTimestampPoints {
				report.Points = report.Points[:maxTimestampPoints-1]
			}
			report.Points = append(report.Points, track.last)
		}
		for i := range report.Points {
			report.Points[i].Source = source.location(report.Points[i].Offset)
		}
		result.Tracks = append(result.Tracks, report)
	}
	sort.Slice(result.Tracks, func(i, j int) bool { return result.Tracks[i].PID < result.Tracks[j].PID })
	return result
}
