package analyzer

import (
	"bufio"
	"context"
	"io"

	"ts-inspector/internal/locale"
)

const syncWindow = 32 * 1024

type layout struct {
	stride int
	start  int
	run    int
}

func headerMatch(data []byte, pos int) bool {
	return pos >= 0 && pos+4 <= len(data) && data[pos] == 0x47 && data[pos+3]&0x30 != 0
}

func matchingHeaders(data []byte, position, stride, maximum int) int {
	count := 0
	for count < maximum && headerMatch(data, position+count*stride) {
		count++
	}
	return count
}

func detectLayout(data []byte, endOfFile bool) (layout, error) {
	// Prefer runs of at least three headers. Short files can be checked at their
	// normal alignment, but a lone header inside arbitrary bytes isn't enough.
	best := layout{}
	for start, first := range data {
		if first != 0x47 || start+PacketSize > len(data) {
			continue
		}
		for _, stride := range [...]int{PacketSize, 192, 204} {
			run := matchingHeaders(data, start, stride, 8)
			if run >= 3 && (best.run == 0 || run > best.run) {
				best = layout{stride: stride, start: start, run: run}
			}
		}
	}
	if best.run != 0 {
		// Preserve early aligned packets even if one of the initial headers is damaged.
		canonical := 0
		if best.stride == 192 {
			canonical = 4
		}
		if best.start%best.stride == canonical && headerMatch(data, canonical) {
			best.start = canonical
		} else {
			for best.start >= best.stride && headerMatch(data, best.start-best.stride) {
				best.start -= best.stride
			}
		}
		return best, nil
	}
	if endOfFile {
		for _, stride := range [...]int{PacketSize, 192, 204} {
			start := 0
			if stride == 192 {
				start = 4
			}
			if len(data) == 2*stride && matchingHeaders(data, start, stride, 2) == 2 {
				return layout{stride: stride, start: start, run: 2}, nil
			}
		}
		if len(data) >= PacketSize && len(data) < 3*PacketSize {
			wholePackets := len(data) / PacketSize
			if matchingHeaders(data, 0, PacketSize, wholePackets) == wholePackets {
				return layout{stride: PacketSize, run: wholePackets}, nil
			}
			if len(data) == 192 && headerMatch(data, 4) {
				return layout{stride: 192, start: 4, run: 1}, nil
			}
		}
	}
	return layout{}, locale.NewError("could not find aligned MPEG-TS packets in the first 32 KiB", "在前 32 KiB 内找不到对齐的 MPEG-TS 包")
}

func probeLayout(reader *bufio.Reader) (layout, error) {
	data, err := reader.Peek(syncWindow)
	if err != nil && err != io.EOF {
		return layout{}, err
	}
	detected, err := detectLayout(data, err == io.EOF)
	if err != nil {
		return layout{}, err
	}
	if detected.stride != PacketSize {
		return layout{}, locale.Errorf("detected %d-byte transport packets; this version supports 188-byte MPEG-TS",
			"检测到 %d 字节的传输包，当前版本支持 188 字节的 MPEG-TS 包", detected.stride)
	}
	return detected, nil
}

func resync(ctx context.Context, reader *bufio.Reader) (int64, bool, error) {
	var skipped int64
	for {
		if err := ctx.Err(); err != nil {
			return skipped, false, err
		}
		data, err := reader.Peek(syncWindow)
		if err != nil && err != io.EOF {
			return skipped, false, err
		}
		eof := err == io.EOF
		start := 0
		if skipped == 0 {
			start = 1 // the current packet starts with a damaged sync byte
		}
		for pos := start; pos+PacketSize <= len(data); pos++ {
			headers := matchingHeaders(data, pos, PacketSize, 3)
			remaining := len(data) - pos
			reliableTail := eof && ((headers == 2 && remaining < 3*PacketSize) ||
				(headers == 1 && remaining == PacketSize))
			if headers == 3 || reliableTail {
				_, err := reader.Discard(pos)
				return skipped + int64(pos), err == nil, err
			}
		}
		advance := len(data)
		if !eof {
			advance -= 3 * PacketSize
		}
		if _, err := reader.Discard(advance); err != nil {
			return skipped, false, err
		}
		skipped += int64(advance)
		if eof {
			return skipped, false, nil
		}
	}
}
