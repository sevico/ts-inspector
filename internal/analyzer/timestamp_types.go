package analyzer

import "ts-inspector/internal/locale"

const (
	timestampRate          = 90000
	timestampModulus int64 = 1 << 33
)

type TimestampReport struct {
	ClockHz    int              `json:"clockHz"`
	EpochCount int              `json:"epochCount"`
	Tracks     []TimestampTrack `json:"tracks"`
	Epochs     []TimestampEpoch `json:"epochs"`
	AVOffsets  []AVStartOffset  `json:"avOffsets"`
}

type TimestampTrack struct {
	PID      uint16           `json:"pid"`
	Kind     string           `json:"kind"`
	PTSCount int64            `json:"ptsCount"`
	DTSCount int64            `json:"dtsCount"`
	Points   []TimestampPoint `json:"points"`
}

type TimestampPoint struct {
	Epoch       int           `json:"epoch"`
	Offset      int64         `json:"offset"`
	PacketIndex int64         `json:"packetIndex"`
	PTS         int64         `json:"pts"`
	DTS         *int64        `json:"dts,omitempty"`
	RelativePTS int64         `json:"relativePts"`
	RelativeDTS *int64        `json:"relativeDts,omitempty"`
	DTSDelta    *int64        `json:"dtsDelta,omitempty"`
	Source      *PacketSource `json:"source,omitempty"`
}

type TimestampEpoch struct {
	ID          int     `json:"id"`
	Program     *uint16 `json:"program,omitempty"`
	Reason      string  `json:"reason"`
	StartOffset int64   `json:"startOffset"`
	OriginPTS   int64   `json:"originPts"`
}

type AVStartOffset struct {
	Program     uint16 `json:"program"`
	Epoch       int    `json:"epoch"`
	VideoPID    uint16 `json:"videoPid"`
	AudioPID    uint16 `json:"audioPid"`
	VideoOffset int64  `json:"videoOffset"`
	AudioOffset int64  `json:"audioOffset"`
	DeltaTicks  int64  `json:"deltaTicks"`
}

type TimestampEvidence struct {
	PreviousDTS    int64 `json:"previousDts"`
	DTS            int64 `json:"dts"`
	DeltaTicks     int64 `json:"deltaTicks"`
	PreviousOffset int64 `json:"previousOffset"`
}

type SegmentInfo struct {
	Index            int                      `json:"index"`
	Name             string                   `json:"name"`
	StartOffset      int64                    `json:"startOffset"`
	SourceOffset     int64                    `json:"sourceOffset"`
	Length           int64                    `json:"length"`
	Discontinuity    bool                     `json:"discontinuity,omitempty"`
	Initialization   bool                     `json:"initialization,omitempty"`
	MediaSequence    string                   `json:"mediaSequence,omitempty"`
	DeclaredDuration *float64                 `json:"declaredDurationSeconds,omitempty"`
	Error            string                   `json:"error,omitempty"`
	EventCount       int64                    `json:"eventCount"`
	ContinuityErrors int64                    `json:"continuityErrors"`
	TransportErrors  int64                    `json:"transportErrors"`
	Tracks           map[uint16]*SegmentTrack `json:"tracks,omitempty"`
	Boundary         *SegmentBoundary         `json:"boundary,omitempty"`

	chineseError string
}

func (s *SegmentInfo) setError(err error) {
	s.Error = err.Error()
	s.chineseError = locale.Chinese.ErrorText(err)
}

func (s SegmentInfo) ErrorText(language locale.Language) string {
	return language.Text(s.Error, s.chineseError)
}

type SegmentClock struct {
	Ticks       int64 `json:"ticks"`
	Offset      int64 `json:"offset"`
	PacketIndex int64 `json:"packetIndex"`
}

type SegmentTrack struct {
	Kind     string        `json:"kind"`
	PTSCount int64         `json:"ptsCount"`
	DTSCount int64         `json:"dtsCount"`
	FirstPTS SegmentClock  `json:"firstPts"`
	LastPTS  SegmentClock  `json:"lastPts"`
	FirstDTS *SegmentClock `json:"firstDts,omitempty"`
	LastDTS  *SegmentClock `json:"lastDts,omitempty"`

	firstEpoch      int
	multiEpoch      bool
	minRelativePTS  int64
	maxRelativePTS  int64
	firstRelativeDTS int64
	lastRelativeDTS  int64
}

type SegmentBoundary struct {
	PreviousSegment int          `json:"previousSegment"`
	Status          string       `json:"status"`
	DTS             []SegmentDTS `json:"dts,omitempty"`
}

type SegmentDTS struct {
	PID            uint16 `json:"pid"`
	DeltaTicks     int64  `json:"deltaTicks"`
	PreviousOffset int64  `json:"previousOffset"`
	Offset         int64  `json:"offset"`
	Issue          string `json:"issue,omitempty"`
}

type PacketSource struct {
	Segment int    `json:"segment"`
	Name    string `json:"name"`
	Offset  int64  `json:"offset"`
}
