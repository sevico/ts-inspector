package analyzer

import (
	"strconv"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h265"
)

const maxSPSLength = 8192

type pictureObservation struct {
	keyframe bool
	where    location
}

// videoScan detects Annex B start codes across packet boundaries. It buffers
// only an SPS candidate (while stream metadata is still needed) and up to 3
// NAL header bytes to classify pictures and keyframes in constant memory.
type videoScan struct {
	nal           []byte
	zeros         int
	zeroStart     location
	header        [3]byte
	headerSize    int
	nalActive     bool
	collectSPS    bool
	recoveryPoint bool
	start         location
	spsStart      location
}

func (s *videoScan) reset() {
	s.nal = s.nal[:0]
	s.zeros = 0
	s.headerSize = 0
	s.nalActive = false
	s.collectSPS = false
	s.recoveryPoint = false
}

func (s *videoScan) append(data []byte, where location, codec string, needSPS bool, onSPS func(Stream, location), onPicture func(pictureObservation)) string {
	for _, value := range data {
		if value == 0 {
			if s.zeros == 0 {
				s.zeroStart = where
			}
			s.zeros = min(s.zeros+1, maxSPSLength)
			continue
		}
		if value == 1 && s.zeros >= 2 {
			if s.collectSPS && len(s.nal) > 0 {
				if stream, valid := readSPS(s.nal, codec); valid {
					codec = stream.Codec
					needSPS = false
					onSPS(stream, s.spsStart)
				}
			}
			s.nal = s.nal[:0]
			s.zeros = 0
			s.headerSize = 0
			s.nalActive = true
			s.collectSPS = false
			continue
		}
		if s.nalActive {
			if s.headerSize == 0 {
				if s.zeros > 0 {
					s.start = s.zeroStart
				} else {
					s.start = where
				}
			}
			if s.collectSPS {
				if len(s.nal)+s.zeros+1 > maxSPSLength {
					s.nal = s.nal[:0]
					s.collectSPS = false
				} else if s.headerSize > 0 {
					s.nal = append(s.nal, make([]byte, s.zeros)...)
					s.nal = append(s.nal, value)
				}
			}
			for z := 0; z < s.zeros && s.headerSize < len(s.header); z++ {
				s.pushHeaderByte(0, codec, needSPS, onPicture)
			}
			if s.headerSize < len(s.header) {
				s.pushHeaderByte(value, codec, needSPS, onPicture)
			}
		}
		s.zeros = 0
	}
	return codec
}

func (s *videoScan) pushHeaderByte(value byte, codec string, needSPS bool, onPicture func(pictureObservation)) {
	index := s.headerSize
	s.header[index] = value
	s.headerSize++
	if index == 0 {
		if needSPS && spsCodec(value, codec) != "" {
			s.collectSPS = true
			s.spsStart = s.start
			s.nal = append(s.nal[:0], value)
		}
		if codec == "h264" && value&0x80 == 0 && value&0x1f == 9 {
			s.recoveryPoint = false
		}
		return
	}
	switch codec {
	case "h264":
		if index == 1 && s.header[0]&0x80 == 0 {
			nalType := s.header[0] & 0x1f
			if nalType == 6 && value == 6 {
				s.recoveryPoint = true
			} else if (nalType == 1 || nalType == 2 || nalType == 5) && value&0x80 != 0 {
				keyframe := nalType == 5 || s.recoveryPoint
				s.recoveryPoint = false
				onPicture(pictureObservation{keyframe: keyframe, where: s.start})
			}
		}
	case "hevc":
		if index == 2 && s.header[0]&0x80 == 0 {
			layerID := ((s.header[0] & 1) << 5) | (s.header[1] >> 3)
			tidPlus1 := s.header[1] & 7
			nalType := (s.header[0] >> 1) & 0x3f
			if layerID == 0 && tidPlus1 != 0 && value&0x80 != 0 {
				isIRAP := nalType >= 16 && nalType <= 21
				if isIRAP || nalType <= 9 {
					onPicture(pictureObservation{keyframe: isIRAP, where: s.start})
				}
			}
		}
	}
}

func spsCodec(header byte, codec string) string {
	if header&0x80 != 0 {
		return ""
	}
	if (codec == "" || codec == "h264") && header&0x1f == 7 && header&0x60 != 0 {
		return "h264"
	}
	if (codec == "" || codec == "hevc") && header == 33<<1 {
		return "hevc"
	}
	return ""
}

func readSPS(nal []byte, codec string) (Stream, bool) {
	if len(nal) == 0 {
		return Stream{}, false
	}
	switch spsCodec(nal[0], codec) {
	case "h264":
		return readAVCSPS(nal)
	case "hevc":
		if len(nal) > 1 && nal[1] == 1 { // Base layer, TemporalId 0.
			return readHEVCSPS(nal)
		}
	}
	return Stream{}, false
}

func readAVCSPS(nal []byte) (Stream, bool) {
	var sps h264.SPS
	if sps.Unmarshal(nal) != nil || sps.ID > 31 || sps.ChromaFormatIdc > 3 {
		return Stream{}, false
	}
	fields := int64(1)
	if !sps.FrameMbsOnlyFlag {
		fields = 2
	}
	width := 16 * (int64(sps.PicWidthInMbsMinus1) + 1)
	height := 16 * fields * (int64(sps.PicHeightInMapUnitsMinus1) + 1)
	if crop := sps.FrameCropping; crop != nil {
		x, y := cropUnits(sps.ChromaFormatIdc, sps.SeparateColourPlaneFlag)
		width -= x * (int64(crop.LeftOffset) + int64(crop.RightOffset))
		height -= y * fields * (int64(crop.TopOffset) + int64(crop.BottomOffset))
	}
	if !validPictureSize(width, height) || sps.BitDepthLumaMinus8 > 6 || sps.BitDepthChromaMinus8 > 6 {
		return Stream{}, false
	}
	profile := avcProfiles[sps.ProfileIdc]
	if sps.ProfileIdc == 66 && sps.ConstraintSet1Flag {
		profile = "Constrained Baseline"
	}
	stream := Stream{
		Kind: "video", Codec: "h264", Profile: profile, Width: int(width), Height: int(height),
		PixelFormat: pixelFormat(sps.ChromaFormatIdc, sps.BitDepthLumaMinus8, sps.BitDepthChromaMinus8),
	}
	if sps.FrameMbsOnlyFlag && sps.VUI != nil && sps.VUI.TimingInfo != nil {
		timing := sps.VUI.TimingInfo
		setSPSRate(&stream, uint64(timing.TimeScale), 2*uint64(timing.NumUnitsInTick))
	}
	return stream, true
}

func readHEVCSPS(nal []byte) (Stream, bool) {
	var sps h265.SPS
	if sps.Unmarshal(nal) != nil || sps.ID > 15 || sps.MaxSubLayersMinus1 > 6 {
		return Stream{}, false
	}
	width, height := int64(sps.PicWidthInLumaSamples), int64(sps.PicHeightInLumaSamples)
	if crop := sps.ConformanceWindow; crop != nil {
		x, y := cropUnits(sps.ChromaFormatIdc, sps.SeparateColourPlaneFlag)
		width -= x * (int64(crop.LeftOffset) + int64(crop.RightOffset))
		height -= y * (int64(crop.TopOffset) + int64(crop.BottomOffset))
	}
	if !validPictureSize(width, height) || sps.BitDepthLumaMinus8 > 8 || sps.BitDepthChromaMinus8 > 8 {
		return Stream{}, false
	}
	stream := Stream{
		Kind: "video", Codec: "hevc", Width: int(width), Height: int(height),
		PixelFormat: pixelFormat(sps.ChromaFormatIdc, sps.BitDepthLumaMinus8, sps.BitDepthChromaMinus8),
	}
	if sps.ProfileTierLevel.GeneralProfileSpace == 0 {
		stream.Profile = hevcProfiles[sps.ProfileTierLevel.GeneralProfileIdc]
	}
	if sps.VUI != nil && !sps.VUI.FieldSeqFlag {
		if timing := sps.VUI.TimingInfo; timing != nil && timing.POCProportionalToTimingFlag {
			ticksPerPicture := uint64(timing.NumTicksPOCDiffOneMinus1) + 1
			setSPSRate(&stream, uint64(timing.TimeScale), uint64(timing.NumUnitsInTick)*ticksPerPicture)
		}
	}
	return stream, true
}

var avcProfiles = map[uint8]string{
	44: "CAVLC 4:4:4 Intra", 66: "Baseline", 77: "Main", 83: "Scalable Baseline", 86: "Scalable High",
	88: "Extended", 100: "High", 110: "High 10", 118: "Multiview High", 122: "High 4:2:2",
	128: "Stereo High", 244: "High 4:4:4 Predictive",
}

var hevcProfiles = map[uint8]string{
	1: "Main", 2: "Main 10", 3: "Main Still Picture", 4: "Range Extensions", 9: "Screen Content Coding",
}

func validPictureSize(width, height int64) bool {
	return width > 0 && height > 0 && width <= 65536 && height <= 65536
}

func cropUnits(chroma uint32, separatePlanes bool) (int64, int64) {
	switch {
	case separatePlanes:
		return 1, 1
	case chroma == 1:
		return 2, 2
	case chroma == 2:
		return 2, 1
	default:
		return 1, 1
	}
}

func pixelFormat(chroma, lumaDepth, chromaDepth uint32) string {
	const formats = 4
	base := [formats]string{"gray", "yuv420p", "yuv422p", "yuv444p"}
	if chroma >= formats || (chroma != 0 && lumaDepth != chromaDepth) {
		return ""
	}
	if lumaDepth == 0 {
		return base[chroma]
	}
	return base[chroma] + strconv.FormatUint(uint64(lumaDepth+8), 10)
}

func setSPSRate(stream *Stream, numerator, denominator uint64) {
	if numerator == 0 || denominator == 0 {
		return
	}
	a, b := numerator, denominator
	for b != 0 {
		a, b = b, a%b
	}
	stream.FrameRate = strconv.FormatUint(numerator/a, 10) + "/" + strconv.FormatUint(denominator/a, 10)
	stream.FrameRateSource = "sps_vui"
}
