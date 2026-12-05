package analyzer

import "sort"

type codecDeclaration struct {
	program uint16
	codec   string
}

type codecScan struct {
	declared map[uint16]codecDeclaration
	tracks   map[uint16]*codecTrack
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
	if track.stream.Metadata == nil {
		track.consume(p, where, declaration.codec)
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

func (c *codecScan) summarize(streams []Stream, source *mediaSource) ([]Stream, ProbeStatus) {
	status := ProbeStatus{State: "disabled", Source: "native"}
	if c.tracks == nil {
		return streams, status
	}
	status.State = "empty"
	byPID := make(map[uint16]int, len(streams))
	for index, stream := range streams {
		byPID[stream.PID] = index
	}
	for pid, track := range c.tracks {
		if track.stream.Metadata == nil && !track.pes.incomplete() {
			if stream, valid := readSPS(track.video.nal, c.declared[pid].codec); valid {
				track.save(stream, "sps", track.video.start)
			}
		}
		stream := track.stream
		if stream.Metadata == nil {
			continue
		}
		stream.PID = pid
		if index, declared := byPID[pid]; declared {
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
	}
	sort.Slice(streams, func(i, j int) bool { return streams[i].PID < streams[j].PID })
	return streams, status
}

type codecTrack struct {
	pes    codecPES
	kind   string
	video  spsScan
	audio  adtsScan
	stream Stream
}

func (t *codecTrack) reset() {
	t.pes = codecPES{}
	t.kind = ""
	t.video = spsScan{}
	t.audio = adtsScan{}
}

func (t *codecTrack) consume(p packet, where location, codec string) {
	if p.pusi {
		if t.pes.incomplete() {
			t.reset()
		}
		t.pes = codecPES{active: true}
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
		t.video, t.audio = spsScan{}, adtsScan{}
		t.kind = kind
	}
	switch kind {
	case "video":
		if stream, found := t.video.append(data, where, codec); found {
			t.save(stream, "sps", t.video.start)
		}
	case "audio":
		if stream, found := t.audio.append(data, where, codec == ""); found {
			t.save(stream, "adts", t.audio.firstFrame)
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
