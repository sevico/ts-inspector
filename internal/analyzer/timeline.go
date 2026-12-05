package analyzer

import (
	"fmt"
	"sort"
)

const (
	chartBins    = 240
	pcrFrequency = 27000000
	pcrJumpLimit = 2 * pcrFrequency
)

type clockAnchor struct {
	offset int64
	ticks  int64
}

type clockBin struct {
	first clockAnchor
	last  clockAnchor
	index int
}

type pcrClock struct {
	raw    int64
	ticks  int64
	seen   bool
	broken bool
	bins   []clockBin
}

func (s *scanner) createBins() {
	packets := (s.report.File.SizeBytes-1)/PacketSize + 1
	packetsPerBin := max(16, (packets-1)/chartBins+1)
	s.binWidth = packetsPerBin * PacketSize
	size := s.report.File.SizeBytes
	for start := int64(0); start < size; start += s.binWidth {
		s.report.Timeline.Bins = append(s.report.Timeline.Bins, TimeBin{
			StartByte: start, EndByte: start + min(s.binWidth, size-start),
			ByPID: make(map[uint16]int64),
		})
	}
}

func (s *scanner) observeClock(p packet, where location, bin int) {
	clock := s.clocks[p.pid]
	if clock == nil {
		if !p.hasPCR || (len(s.clocks) >= 32 && !s.declaredClocks[p.pid]) {
			return
		}
		clock = &pcrClock{}
		s.clocks[p.pid] = clock
		s.clockOrder = append(s.clockOrder, p.pid)
	}
	if p.discontinuity && clock.seen && !clock.broken {
		clock.broken = true
		s.addAt("pcr_discontinuity", "notice", valuePtr(p.pid), where,
			"TS discontinuity_indicator on a PCR PID", "承载 PCR 的 PID 上出现了不连续标志。")
	}
	if !p.hasPCR {
		return
	}
	delta := p.pcr - clock.raw
	if delta < -pcrModulus/2 {
		delta += pcrModulus
	} else if delta > pcrModulus/2 {
		delta -= pcrModulus
	}
	if clock.seen && !p.discontinuity && (delta < 0 || delta > pcrJumpLimit) {
		clock.broken = true
		event := at("pcr_jump", "notice", valuePtr(p.pid), where,
			"PCR changed abruptly within this file; confirm with the original HLS segments.", "相邻 PCR 发生明显变化。可结合原始 HLS 切片确认。")
		event.Actual = fmt.Sprintf("%+.3f s", float64(delta)/pcrFrequency)
		s.add(event)
	}
	if !clock.seen {
		clock.seen = true
	} else if delta > 0 {
		clock.ticks += delta
	}
	clock.raw = p.pcr
	if clock.broken || (len(clock.bins) > 0 && clock.bins[len(clock.bins)-1].last.ticks == clock.ticks) {
		return
	}
	anchor := clockAnchor{offset: where.offset, ticks: clock.ticks}
	if count := len(clock.bins); count > 0 && clock.bins[count-1].index == bin {
		clock.bins[count-1].last = anchor
	} else {
		clock.bins = append(clock.bins, clockBin{first: anchor, last: anchor, index: bin})
	}
}

func (s *scanner) selectClock() (uint16, *pcrClock) {
	for _, program := range s.report.Programs {
		if program.PCRPID == nil {
			continue
		}
		pid := *program.PCRPID
		if clock := s.clocks[pid]; clock != nil {
			return pid, clock
		}
	}
	for _, pid := range s.clockOrder {
		if clock := s.clocks[pid]; len(clock.bins) > 1 || clock.broken ||
			(len(clock.bins) == 1 && clock.bins[0].first != clock.bins[0].last) {
			return pid, clock
		}
	}
	return 0, nil
}

func (s *scanner) finishTimeline() {
	axis := &s.report.Timeline
	axis.Axis = "byte"
	if s.programClockChanged {
		axis.FallbackReason = "pcr_discontinuity"
		return
	}
	pid, clock := s.selectClock()
	if clock == nil {
		axis.FallbackReason = "insufficient_pcr"
		return
	}
	axis.PCRPID = valuePtr(pid)
	if clock.broken {
		axis.FallbackReason = "pcr_discontinuity"
		return
	}
	anchors := make([]clockAnchor, 0, 2*len(clock.bins))
	for _, bin := range clock.bins {
		anchors = append(anchors, bin.first)
		if bin.first != bin.last {
			anchors = append(anchors, bin.last)
		}
	}
	if len(anchors) < 2 {
		axis.FallbackReason = "insufficient_pcr"
		return
	}
	firstTime := interpolateSeconds(anchors, 0)
	lastTime := interpolateSeconds(anchors, s.report.File.SizeBytes)
	lastPCR := float64(anchors[len(anchors)-1].ticks) / pcrFrequency
	// Avoid extrapolating well outside the span actually observed in the file.
	if firstTime < -0.5 || lastTime-lastPCR > 0.5 || lastTime <= firstTime {
		axis.FallbackReason = "insufficient_pcr_coverage"
		return
	}
	axis.Axis = "time"
	s.report.File.DurationSeconds = valuePtr(lastTime - firstTime)
	s.report.File.DurationSource = "pcr"
	for index := range axis.Bins {
		bin := &axis.Bins[index]
		bin.StartTime = valuePtr(interpolateSeconds(anchors, bin.StartByte) - firstTime)
		bin.EndTime = valuePtr(interpolateSeconds(anchors, bin.EndByte) - firstTime)
	}
	for index := range s.report.Events {
		event := &s.report.Events[index]
		if event.Offset != nil {
			event.TimeSeconds = valuePtr(interpolateSeconds(anchors, *event.Offset) - firstTime)
		}
	}
}

func interpolateSeconds(anchors []clockAnchor, offset int64) float64 {
	index := sort.Search(len(anchors), func(i int) bool { return anchors[i].offset >= offset })
	index = min(max(index, 1), len(anchors)-1)
	left, right := anchors[index-1], anchors[index]
	weight := float64(offset-left.offset) / float64(right.offset-left.offset)
	return (float64(left.ticks) + weight*float64(right.ticks-left.ticks)) / pcrFrequency
}
