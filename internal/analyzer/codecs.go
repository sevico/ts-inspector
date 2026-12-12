package analyzer

import (
	"slices"
	"sort"
)

type codecDeclaration struct {
	program uint16
	codec   string
}

type segmentVideoState struct {
	unreliable       bool
	frames           int64
	keyframes        int64
	leadingNonKey    bool
	firstFrame       location
	firstNonKeyFrame location
}

type codecScan struct {
	declared map[uint16]codecDeclaration
	tracks   map[uint16]*codecTrack
	source   *mediaSource
}

func (c *codecScan) updatePrograms(programs map[uint16]pmt, pmtPIDs map[uint16]bool) {
	if c.tracks == nil {
		return
	}
	next := make(map[uint16]codecDeclaration)
	for program, table := range programs {
		for _, stream := range table.streams {
			previous, seen := next[stream.PID]
			if !seen || program < previous.program {
				next[stream.PID] = codecDeclaration{program, stream.Codec}
			}
		}
	}
	for pid, track := range c.tracks {
		previous, wasDeclared := c.declared[pid]
		current, declared := next[pid]
		if pmtPIDs[pid] || (wasDeclared && (!declared || current != previous)) ||
			(declared && track.stream.Metadata != nil && track.stream.Codec != current.codec) {
			delete(c.tracks, pid)
		}
	}
	c.declared = next
}

func (c *codecScan) consume(p packet, where location) {
	if c.tracks == nil {
		return
	}
	declaration, declared := c.declared[p.pid]
	if declared && declaration.codec != "h264" && declaration.codec != "hevc" && declaration.codec != "aac" {
		return
	}
	track := c.tracks[p.pid]
	if track == nil {
		if !p.pusi || (len(p.payload) >= 4 && pesStartKind(p.payload, declared) == "") {
			return
		}
		track = &codecTrack{}
		c.tracks[p.pid] = track
	}
	if track.stream.Metadata != nil && track.stream.Kind == "audio" {
		return
	}
	track.consume(p, where, declaration.codec, c.source)
}

func (c *codecScan) segmentIndexAt(offset int64) int {
	if c.source != nil && c.source.playlist {
		if piece := c.source.at(offset); piece != nil && !piece.Initialization && piece.Error == "" {
			return piece.Index
		}
	}
	return 0
}

func (c *codecScan) disruptPID(pid uint16, offset int64) {
	track := c.tracks[pid]
	if track == nil {
		return
	}
	track.reset()
	if seg := c.segmentIndexAt(offset); seg > 0 {
		track.markSegmentUnreliable(seg)
	}
}

func (c *codecScan) disruptAll(offset int64) {
	seg := c.segmentIndexAt(offset)
	for _, track := range c.tracks {
		track.reset()
		if seg > 0 {
			track.markSegmentUnreliable(seg)
		}
	}
}

func (c *codecScan) resetPID(pid uint16) {
	if track := c.tracks[pid]; track != nil {
		track.reset()
	}
}

func (c *codecScan) resetPending() {
	for _, track := range c.tracks {
		track.reset()
	}
}

func (c *codecScan) summarize(streams []Stream, source *mediaSource) ([]Stream, ProbeStatus, []Event) {
	status := ProbeStatus{State: "disabled", Source: "native"}
	if c.tracks == nil {
		return streams, status, nil
	}
	status.State = "empty"
	byPID := make(map[uint16]int, len(streams))
	for index, stream := range streams {
		byPID[stream.PID] = index
	}
	pids := make([]uint16, 0, len(c.tracks))
	for pid := range c.tracks {
		pids = append(pids, pid)
	}
	slices.Sort(pids)

	var findings []Event
	for _, pid := range pids {
		track := c.tracks[pid]
		if track.stream.Metadata == nil && !track.pes.incomplete() && track.video.collectSPS {
			if stream, valid := readSPS(track.video.nal, c.declared[pid].codec); valid {
				track.save(stream, "sps", track.video.spsStart)
			}
		}
		stream := track.stream
		index, declared := byPID[pid]
		if stream.Metadata != nil {
			stream.PID = pid
			stream.Frames, stream.Keyframes = track.frames, track.keyframes
			if declared {
				base := streams[index]
				if stream.Codec != base.Codec {
					continue
				}
				stream.StreamType, stream.Language = base.StreamType, base.Language
				streams[index] = stream
			} else {
				streams = append(streams, stream)
			}
			stream.Metadata.Source = source.location(stream.Metadata.Offset)
			status.State = "ok"
		} else if declared && track.frames > 0 && (streams[index].Codec == "h264" || streams[index].Codec == "hevc") {
			streams[index].Frames = track.frames
			streams[index].Keyframes = track.keyframes
		}

		activeVideo := (stream.Metadata != nil && stream.Kind == "video") ||
			(declared && (streams[index].Codec == "h264" || streams[index].Codec == "hevc"))
		if activeVideo && source.playlist && len(track.segments) > 0 {
			segIndices := make([]int, 0, len(track.segments))
			for segIndex := range track.segments {
				segIndices = append(segIndices, segIndex)
			}
			slices.Sort(segIndices)
			for _, segIndex := range segIndices {
				state := track.segments[segIndex]
				if state.unreliable || state.frames == 0 {
					continue
				}
				pidCopy := pid
				if state.keyframes == 0 {
					findings = append(findings, at("hls_missing_keyframe", "notice", &pidCopy, state.firstFrame,
						"HLS media segment contains video pictures without a keyframe (IDR/IRAP).",
						"HLS 媒体切片包含视频图像，但未检测到关键帧（IDR/IRAP）。"))
				} else if state.leadingNonKey {
					findings = append(findings, at("hls_leading_non_keyframe", "notice", &pidCopy, state.firstNonKeyFrame,
						"HLS media segment starts with non-keyframe video pictures before its first keyframe.",
						"HLS 媒体切片在首个关键帧之前出现了非关键帧视频图像。"))
				}
			}
		}
	}
	sort.Slice(streams, func(i, j int) bool { return streams[i].PID < streams[j].PID })
	return streams, status, findings
}

type codecTrack struct {
	pes       codecPES
	kind      string
	video     videoScan
	audio     adtsScan
	stream    Stream
	frames    int64
	keyframes int64
	segments  map[int]*segmentVideoState
}

func (t *codecTrack) reset() {
	t.pes = codecPES{}
	t.kind = ""
	t.video.reset()
	t.audio = adtsScan{}
}

func (t *codecTrack) markSegmentUnreliable(segIndex int) {
	if t.segments == nil {
		t.segments = make(map[int]*segmentVideoState)
	}
	state := t.segments[segIndex]
	if state == nil {
		state = &segmentVideoState{unreliable: true}
		t.segments[segIndex] = state
	} else if state.frames == 0 {
		state.unreliable = true
	}
}

func (t *codecTrack) recordPicture(obs pictureObservation, source *mediaSource) {
	t.frames++
	if obs.keyframe {
		t.keyframes++
	}
	if source == nil || !source.playlist {
		return
	}
	piece := source.at(obs.where.offset)
	if piece == nil || piece.Initialization || piece.Error != "" {
		return
	}
	if t.segments == nil {
		t.segments = make(map[int]*segmentVideoState)
	}
	state := t.segments[piece.Index]
	if state == nil {
		state = &segmentVideoState{}
		t.segments[piece.Index] = state
	}
	if state.frames == 0 {
		state.firstFrame = obs.where
		if !obs.keyframe {
			state.leadingNonKey = true
			state.firstNonKeyFrame = obs.where
		}
	}
	state.frames++
	if obs.keyframe {
		state.keyframes++
	}
}

func (t *codecTrack) consume(p packet, where location, codec string, source *mediaSource) {
	if p.pusi {
		if t.pes.incomplete() {
			t.reset()
		}
		t.pes = codecPES{active: true}
	}
	if codec == "" && t.stream.Metadata != nil {
		codec = t.stream.Codec
	}
	data, valid := t.pes.append(p.payload, codec != "")
	if !valid {
		t.reset()
		return
	}
	if len(data) == 0 {
		return
	}
	kind := t.pes.kind
	if codec != "" {
		expected := "video"
		if codec == "aac" {
			expected = "audio"
		}
		if kind != expected && kind != "private" {
			t.reset()
			return
		}
		kind = expected
	}
	if t.kind != kind {
		t.video.reset()
		t.audio = adtsScan{}
		t.kind = kind
	}
	switch kind {
	case "video":
		t.video.append(data, where, codec, t.stream.Metadata == nil,
			func(stream Stream, start location) {
				stream.Metadata = &StreamMetadata{Header: "sps", PacketIndex: start.index, Offset: start.offset}
				t.stream = stream
			},
			func(obs pictureObservation) {
				t.recordPicture(obs, source)
			},
		)
	case "audio":
		if t.stream.Metadata == nil {
			if stream, found := t.audio.append(data, where, codec == ""); found {
				t.save(stream, "adts", t.audio.firstFrame)
			}
		}
	}
}

func (t *codecTrack) save(stream Stream, header string, where location) {
	stream.Metadata = &StreamMetadata{Header: header, PacketIndex: where.index, Offset: where.offset}
	t.stream = stream
	t.reset()
}

// codecPES skips optional PES header data without buffering it. The codec
// scanners only see elementary stream bytes, including across PES boundaries.
type codecPES struct {
	fixed     [9]byte
	size      int
	skip      int
	remaining int
	active    bool
	kind      string
}

func (p *codecPES) incomplete() bool {
	return p.active && (p.size < len(p.fixed) || p.skip > 0 || p.remaining > 0)
}

func (p *codecPES) append(data []byte, allowPrivate bool) ([]byte, bool) {
	if !p.active {
		return nil, true
	}
	if p.size < len(p.fixed) {
		added := copy(p.fixed[p.size:], data)
		p.size += added
		data = data[added:]
		if p.size < len(p.fixed) {
			return nil, true
		}
		p.kind = pesStartKind(p.fixed[:], allowPrivate)
		length, valid := pesDataLength(p.fixed[:])
		if p.kind == "" || !valid {
			return nil, false
		}
		p.skip, p.remaining = int(p.fixed[8]), length
	}
	skip := min(p.skip, len(data))
	p.skip -= skip
	data = data[skip:]
	if p.remaining >= 0 {
		length := min(p.remaining, len(data))
		p.remaining -= length
		data = data[:length]
	}
	return data, true
}
