package analyzer

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"ts-inspector/internal/locale"
)

type inputPiece struct {
	SegmentInfo
	path        string
	stamp       os.FileInfo
	firstPacket int64
	pat         patState
	transportID *uint16
	pmts        map[uint16]pmt
	pmtPIDs     map[uint16]bool
}

type packetRun struct {
	firstPacket int64
	startOffset int64
	count       int64
}

type mediaSource struct {
	path     string
	stamp    os.FileInfo
	pieces   []inputPiece
	runs     []packetRun
	size     int64
	playlist bool
	duration float64
}

func openMedia(ctx context.Context, input string) (*mediaSource, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := filepath.Abs(input)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, locale.NewError("select a nonempty regular file", "请选择非空的普通文件")
	}
	source := &mediaSource{path: path, stamp: info, playlist: strings.EqualFold(filepath.Ext(path), ".m3u8")}
	if source.playlist {
		if err := source.readPlaylist(ctx); err != nil {
			return nil, err
		}
		return source, nil
	}
	source.size = info.Size()
	source.pieces = []inputPiece{{path: path, stamp: info, SegmentInfo: SegmentInfo{
		Index: 1, Name: filepath.Base(path), Length: source.size,
	}}}
	return source, nil
}

func (p inputPiece) open() (*os.File, error) {
	if p.Error != "" {
		return nil, locale.NewError(p.Error, p.chineseError)
	}
	file, err := os.Open(p.path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !sameSnapshot(p.stamp, info) {
		file.Close()
		return nil, locale.NewError("source file changed since analysis; open it again", "源文件自分析后已更改，请重新打开")
	}
	return file, nil
}

func (s *mediaSource) at(offset int64) *inputPiece {
	if offset < 0 || offset >= s.size {
		return nil
	}
	index := sort.Search(len(s.pieces), func(i int) bool {
		return s.pieces[i].StartOffset+s.pieces[i].Length > offset
	})
	return &s.pieces[index]
}

func (s *mediaSource) location(offset int64) *PacketSource {
	if !s.playlist {
		return nil
	}
	if part := s.at(offset); part != nil {
		return &PacketSource{Segment: part.Index, Name: part.Name, Offset: part.SourceOffset + offset - part.StartOffset}
	}
	return nil
}

func appendPacketRun(runs []packetRun, packetIndex, offset int64) []packetRun {
	if n := len(runs); n > 0 {
		last := &runs[n-1]
		if last.firstPacket+last.count == packetIndex && last.startOffset+last.count*PacketSize == offset {
			last.count++
			return runs
		}
	}
	return append(runs, packetRun{firstPacket: packetIndex, startOffset: offset, count: 1})
}

func (s *mediaSource) offsetOfPacket(packetIndex int64) (int64, bool) {
	if packetIndex < 0 || len(s.runs) == 0 {
		return 0, false
	}
	index := sort.Search(len(s.runs), func(i int) bool {
		return s.runs[i].firstPacket+s.runs[i].count > packetIndex
	})
	if index >= len(s.runs) || packetIndex < s.runs[index].firstPacket {
		return 0, false
	}
	return s.runs[index].startOffset + (packetIndex-s.runs[index].firstPacket)*PacketSize, true
}

func (s *mediaSource) packetAtOffset(offset int64) *int64 {
	if offset < 0 || len(s.runs) == 0 {
		return nil
	}
	index := sort.Search(len(s.runs), func(i int) bool {
		return s.runs[i].startOffset+s.runs[i].count*PacketSize > offset
	})
	if index >= len(s.runs) || offset < s.runs[index].startOffset || (offset-s.runs[index].startOffset)%PacketSize != 0 {
		return nil
	}
	packetIndex := s.runs[index].firstPacket + (offset-s.runs[index].startOffset)/PacketSize
	return &packetIndex
}

func (s *mediaSource) unchangedThrough(pieceCount int) bool {
	now, err := os.Stat(s.path)
	if err != nil || !sameSnapshot(s.stamp, now) {
		return false
	}
	for _, piece := range s.pieces[:pieceCount] {
		if piece.stamp == nil {
			continue
		}
		info, err := os.Stat(piece.path)
		if err != nil || !sameSnapshot(piece.stamp, info) {
			return false
		}
	}
	return true
}

func (s *mediaSource) isSource(path string) bool {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	info, err := os.Stat(absolute)
	equal := func(path string, stamp os.FileInfo) bool {
		if relative, err := filepath.Rel(path, absolute); err == nil && relative == "." {
			return true
		}
		return info != nil && stamp != nil && os.SameFile(stamp, info)
	}
	if equal(s.path, s.stamp) {
		return true
	}
	for _, piece := range s.pieces {
		if equal(piece.path, piece.stamp) {
			return true
		}
	}
	return false
}

type playlistRange struct {
	length   int64
	offset   int64
	explicit bool
}

func parsePlaylistRange(value string) (*playlistRange, error) {
	lengthValue, offsetValue, explicit := strings.Cut(strings.TrimSpace(value), "@")
	length, err := strconv.ParseInt(lengthValue, 10, 64)
	if err != nil || length <= 0 {
		return nil, locale.Errorf("invalid HLS byte range %q", "无效的 HLS 字节范围 %q", value)
	}
	var offset int64
	if explicit {
		offset, err = strconv.ParseInt(offsetValue, 10, 64)
		if err != nil || offset < 0 {
			return nil, locale.Errorf("invalid HLS byte range offset %q", "无效的 HLS 字节范围偏移 %q", offsetValue)
		}
	}
	return &playlistRange{length, offset, explicit}, nil
}

func (s *mediaSource) readPlaylist(ctx context.Context) error {
	file, err := os.Open(s.path)
	if err != nil {
		return err
	}
	defer file.Close()
	lines := bufio.NewScanner(file)
	var nextRange, mapRange *playlistRange
	var nextDuration, duration float64
	var hasDuration, missingDuration, discontinuity, mediaSeen bool
	var nextMap, activeMap string
	var previousPath string
	var previousRangeEnd int64
	var sequence, mediaCount uint64
	header := false
	lineNo := 0

	for lines.Scan() {
		lineNo++
		if err := ctx.Err(); err != nil {
			return err
		}
		line := strings.TrimSpace(strings.TrimPrefix(lines.Text(), "\ufeff"))
		if line == "" {
			continue
		}
		if !header {
			if line != "#EXTM3U" {
				return locale.NewError("expected a local HLS media playlist beginning with #EXTM3U", "请选择以 #EXTM3U 开头的本地 HLS 媒体清单")
			}
			header = true
			continue
		}
		if strings.HasPrefix(line, "#") {
			tag, value, _ := strings.Cut(line, ":")
			switch tag {
			case "#EXT-X-STREAM-INF", "#EXT-X-I-FRAME-STREAM-INF":
				return locale.NewError("open an HLS media playlist containing TS segments", "请打开包含 TS 切片的 HLS 媒体清单")
			case "#EXT-X-KEY":
				if playlistAttribute(value, "METHOD") != "NONE" {
					return locale.Errorf("line %d: encrypted HLS segments are not supported", "第 %d 行：仅支持未加密的 HLS 切片", lineNo)
				}
			case "#EXTINF":
				value, _, _ := strings.Cut(value, ",")
				nextDuration, err = strconv.ParseFloat(strings.TrimSpace(value), 64)
				hasDuration = err == nil && nextDuration >= 0 && !math.IsNaN(nextDuration) && !math.IsInf(nextDuration, 0)
			case "#EXT-X-MEDIA-SEQUENCE":
				sequence, err = strconv.ParseUint(strings.TrimSpace(value), 10, 64)
				if err != nil || mediaSeen {
					return locale.Errorf("line %d: invalid HLS media sequence", "第 %d 行：HLS 媒体序号无效", lineNo)
				}
			case "#EXT-X-DISCONTINUITY":
				discontinuity = true
			case "#EXT-X-BYTERANGE":
				nextRange, err = parsePlaylistRange(value)
				if err != nil {
					return playlistLineError(lineNo, err)
				}
			case "#EXT-X-MAP":
				nextMap = playlistAttribute(value, "URI")
				if nextMap == "" {
					return locale.Errorf("line %d: HLS initialization section has no URI", "第 %d 行：HLS 初始化段缺少 URI", lineNo)
				}
				mapRange = nil
				if value := playlistAttribute(value, "BYTERANGE"); value != "" {
					mapRange, err = parsePlaylistRange(value)
					if err != nil {
						return playlistLineError(lineNo, err)
					}
				}
			}
			continue
		}

		if nextMap != "" {
			mapKey := nextMap
			if mapRange != nil {
				mapKey += fmt.Sprintf(":%d@%d", mapRange.length, mapRange.offset)
			}
			if mapKey != activeMap || discontinuity {
				if _, err := s.addPiece(nextMap, mapRange, SegmentInfo{Initialization: true}, "", 0); err != nil {
					return playlistLineError(lineNo, locale.WrapError(err, "initialization section", "初始化段"))
				}
				activeMap = mapKey
			}
		}
		if mediaCount > math.MaxUint64-sequence {
			return locale.Errorf("line %d: HLS media sequence overflows", "第 %d 行：HLS 媒体序号超出范围", lineNo)
		}
		segment := SegmentInfo{MediaSequence: strconv.FormatUint(sequence+mediaCount, 10), Discontinuity: discontinuity}
		if hasDuration {
			segment.DeclaredDuration = valuePtr(nextDuration)
		}
		piece, err := s.addPiece(line, nextRange, segment, previousPath, previousRangeEnd)
		if err != nil {
			return playlistLineError(lineNo, err)
		}
		previousPath = ""
		if nextRange != nil {
			previousPath, previousRangeEnd = piece.path, piece.SourceOffset+nextRange.length
		}
		mediaCount++
		mediaSeen = true
		if hasDuration {
			duration += nextDuration
		} else {
			missingDuration = true
		}
		discontinuity, hasDuration, nextRange = false, false, nil
	}
	if err := lines.Err(); err != nil {
		return err
	}
	if !mediaSeen {
		return locale.NewError("the playlist contains no local TS media segments", "清单中没有本地 TS 媒体切片")
	}
	if !missingDuration && !math.IsInf(duration, 0) {
		s.duration = duration
	}
	return nil
}

func playlistLineError(line int, err error) error {
	return locale.WrapError(err, fmt.Sprintf("line %d", line), fmt.Sprintf("第 %d 行", line))
}

func (s *mediaSource) addPiece(uri string, subrange *playlistRange, segment SegmentInfo, previousPath string, previousEnd int64) (inputPiece, error) {
	path, err := localPlaylistPath(filepath.Dir(s.path), uri)
	if err != nil {
		return inputPiece{}, err
	}
	segment.Index, segment.Name, segment.StartOffset = len(s.pieces)+1, filepath.Base(path), s.size
	if subrange != nil {
		segment.SourceOffset = subrange.offset
		if !subrange.explicit && !segment.Initialization {
			if previousPath != path {
				return inputPiece{}, locale.NewError("an implicit HLS byte range needs the previous range of the same file",
					"省略 HLS 字节范围偏移时，前一个范围必须引用同一文件")
			}
			segment.SourceOffset = previousEnd
		}
		if segment.SourceOffset > math.MaxInt64-subrange.length {
			return inputPiece{}, locale.NewError("HLS byte range end is too large", "HLS 字节范围的结束偏移过大")
		}
	}
	info, statErr := os.Stat(path)
	switch {
	case errors.Is(statErr, os.ErrNotExist):
		segment.setError(locale.NewError("Local file is missing.", "本地文件缺失。"))
	case statErr != nil:
		segment.setError(locale.NewError("Cannot access the local file.", "无法访问本地文件。"))
	case !info.Mode().IsRegular() || info.Size() == 0:
		segment.setError(locale.NewError("Expected a nonempty regular file.", "需要非空的普通文件。"))
	case subrange == nil:
		segment.Length = info.Size()
	case segment.SourceOffset > info.Size() || subrange.length > info.Size()-segment.SourceOffset:
		segment.setError(locale.NewError("HLS byte range extends past the local file.", "HLS 字节范围超出本地文件末尾。"))
	default:
		segment.Length = subrange.length
	}
	if segment.Length > math.MaxInt64-s.size-PacketSize {
		return inputPiece{}, locale.NewError("playlist byte count is too large", "清单引用的文件总字节数过大")
	}
	piece := inputPiece{path: path, stamp: info, SegmentInfo: segment}
	s.pieces = append(s.pieces, piece)
	s.size += segment.Length
	return piece, nil
}

func localPlaylistPath(base, uri string) (string, error) {
	if strings.HasPrefix(strings.ReplaceAll(uri, "\\", "/"), "//") {
		return "", locale.Errorf("HLS segment URI %q must point to a local file", "HLS 切片 URI %q 必须指向本地文件", uri)
	}
	if filepath.IsAbs(uri) {
		return filepath.Clean(uri), nil
	}
	parsed, err := url.Parse(strings.ReplaceAll(uri, "\\", "/"))
	if err != nil {
		return "", err
	}
	if parsed.Host != "" && !(parsed.Scheme == "file" && parsed.Host == "localhost") ||
		(parsed.Scheme != "" && parsed.Scheme != "file") || parsed.Opaque != "" {
		return "", locale.Errorf("HLS segment URI %q must point to a local file", "HLS 切片 URI %q 必须指向本地文件", uri)
	}
	path := parsed.Path
	if path == "" {
		return "", locale.Errorf("empty local HLS segment URI %q", "本地 HLS 切片 URI %q 为空", uri)
	}
	if len(path) >= 4 && path[0] == '/' && path[2] == ':' && filepath.VolumeName(path[1:]) != "" {
		path = path[1:]
	}
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	return filepath.Clean(path), nil
}

func playlistAttribute(list, wanted string) string {
	for list != "" {
		key, rest, ok := strings.Cut(list, "=")
		if !ok {
			return ""
		}
		key = strings.TrimSpace(key)
		var value string
		if strings.HasPrefix(rest, "\"") {
			value, rest, ok = strings.Cut(rest[1:], "\"")
			if !ok {
				return ""
			}
			list = strings.TrimPrefix(strings.TrimSpace(rest), ",")
		} else {
			value, list, _ = strings.Cut(rest, ",")
			value = strings.TrimSpace(value)
		}
		if key == wanted {
			return value
		}
	}
	return ""
}
