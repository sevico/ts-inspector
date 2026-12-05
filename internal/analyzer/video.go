package analyzer

import (
	"strconv"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h265"
)

const maxSPSLength = 8192

// spsScan detects Annex B start codes across packet boundaries. It keeps only
// an SPS candidate and pending zero bytes, regardless of the size of a picture.
type spsScan struct {
	nal        []byte
	zeros      int
	wantHeader bool
	start      location
}

func (s *spsScan) append(data []byte, where location, codec string) (Stream, bool) {
	for _, value := range data {
		if value == 0 {
			s.zeros = min(s.zeros+1, maxSPSLength)
			continue
		}
		if value == 1 && s.zeros >= 2 {
			if len(s.nal) > 0 {
				if stream, valid := readSPS(s.nal, codec); valid {
					return stream, true
				}
			}
			s.nal = s.nal[:0]
			s.zeros = 0
			s.wantHeader = true
			continue
		}
		switch {
		case s.wantHeader:
			if s.zeros == 0 && spsCodec(value, codec) != "" {
				s.nal = append(s.nal, value)
				s.start = where
			}
			s.wantHeader = false
		case len(s.nal) > 0:
			if len(s.nal)+s.zeros+1 > maxSPSLength {
				s.nal = s.nal[:0]
			} else {
				s.nal = append(s.nal, make([]byte, s.zeros)...)
				s.nal = append(s.nal, value)
			}
		}
		s.zeros = 0
	}
	return Stream{}, false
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
