package analyzer

import "ts-inspector/internal/locale"

const (
	Version    = "0.5.0"
	PacketSize = 188
	nullPID    = 0x1fff
)

type Report struct {
	SchemaVersion int              `json:"schemaVersion"`
	ToolVersion   string           `json:"toolVersion"`
	File          FileSummary      `json:"file"`
	TransportID   *uint16          `json:"transportId,omitempty"`
	Programs      []Program        `json:"programs"`
	Streams       []Stream         `json:"streams"`
	PIDs          []PIDStats       `json:"pids"`
	Probe         ProbeStatus      `json:"probe"`
	Timeline      Timeline         `json:"timeline"`
	Timestamps    TimestampReport  `json:"timestamps"`
	Segments      []SegmentInfo    `json:"segments,omitempty"`
	Partial       bool             `json:"partial,omitempty"`
	EventCount    int64            `json:"eventCount"`
	EventCounts   map[string]int64 `json:"eventCounts"`
	Events        []Event          `json:"events"`
}

type FileSummary struct {
	Name            string   `json:"name"`
	SizeBytes       int64    `json:"sizeBytes"`
	PacketSize      int      `json:"packetSize"`
	PacketCount     int64    `json:"packetCount"`
	SkippedBytes    int64    `json:"skippedBytes"`
	TailBytes       int64    `json:"tailBytes"`
	DurationSeconds *float64 `json:"durationSeconds,omitempty"`
	DurationSource  string   `json:"durationSource,omitempty"`
	AverageBitrate  *float64 `json:"averageBitrate,omitempty"`
}

type Program struct {
	Number     uint16   `json:"number"`
	PMTPID     uint16   `json:"pmtPid"`
	PCRPID     *uint16  `json:"pcrPid,omitempty"`
	PMTVersion *uint8   `json:"pmtVersion,omitempty"`
	StreamPIDs []uint16 `json:"streamPids"`
}

type Stream struct {
	PID             uint16          `json:"pid"`
	Kind            string          `json:"kind"`
	Codec           string          `json:"codec,omitempty"`
	StreamType      *uint8          `json:"streamType,omitempty"`
	Language        string          `json:"language,omitempty"`
	Profile         string          `json:"profile,omitempty"`
	Width           int             `json:"width,omitempty"`
	Height          int             `json:"height,omitempty"`
	PixelFormat     string          `json:"pixelFormat,omitempty"`
	FrameRate       string          `json:"frameRate,omitempty"`
	FrameRateSource string          `json:"frameRateSource,omitempty"`
	SampleRate      int             `json:"sampleRate,omitempty"`
	Channels        int             `json:"channels,omitempty"`
	ChannelLayout   string          `json:"channelLayout,omitempty"`
	Frames          int64           `json:"frames,omitempty"`
	Keyframes       int64           `json:"keyframes,omitempty"`
	Metadata        *StreamMetadata `json:"metadata,omitempty"`
}

type StreamMetadata struct {
	Header      string        `json:"header"`
	PacketIndex int64         `json:"packetIndex"`
	Offset      int64         `json:"offset"`
	Source      *PacketSource `json:"source,omitempty"`
}

type PIDStats struct {
	PID              uint16 `json:"pid"`
	Packets          int64  `json:"packets"`
	PayloadPackets   int64  `json:"payloadPackets"`
	ContinuityErrors int64  `json:"continuityErrors"`
	TransportErrors  int64  `json:"transportErrors"`
	Duplicates       int64  `json:"duplicates"`
	ScrambledPackets int64  `json:"scrambledPackets"`
	PCRSamples       int64  `json:"pcrSamples"`
}

type Event struct {
	Code        string             `json:"code"`
	Level       string             `json:"level"`
	PID         *uint16            `json:"pid,omitempty"`
	PacketIndex *int64             `json:"packetIndex,omitempty"`
	Offset      *int64             `json:"offset,omitempty"`
	TimeSeconds *float64           `json:"timeSeconds,omitempty"`
	HeaderHex   string             `json:"headerHex,omitempty"`
	Detail      string             `json:"detail"`
	Expected    string             `json:"expected,omitempty"`
	Actual      string             `json:"actual,omitempty"`
	ByteCount   int64              `json:"byteCount,omitempty"`
	Source      *PacketSource      `json:"source,omitempty"`
	Timestamp   *TimestampEvidence `json:"timestamp,omitempty"`

	chineseDetail string
}

func (e Event) DetailText(language locale.Language) string {
	return language.Text(e.Detail, e.chineseDetail)
}

type Timeline struct {
	Axis           string    `json:"axis"`
	PCRPID         *uint16   `json:"pcrPid,omitempty"`
	FallbackReason string    `json:"fallbackReason,omitempty"`
	Bins           []TimeBin `json:"bins"`
}

type TimeBin struct {
	StartByte int64            `json:"startByte"`
	EndByte   int64            `json:"endByte"`
	StartTime *float64         `json:"startTime,omitempty"`
	EndTime   *float64         `json:"endTime,omitempty"`
	Packets   int64            `json:"packets"`
	ByPID     map[uint16]int64 `json:"byPid"`
}

type ProbeStatus struct {
	State  string `json:"state"`
	Source string `json:"source"`
}

type Options struct {
	SkipProbe  bool
	OnProgress func(Progress)
}

type Progress struct {
	Phase     string `json:"phase"`
	ReadBytes int64  `json:"readBytes"`
	SizeBytes int64  `json:"sizeBytes"`
}

type Analysis struct {
	Report Report
	source *mediaSource
}

type Evidence struct {
	Selected PacketView  `json:"selected"`
	Previous *PacketView `json:"previous,omitempty"`
	Next     *PacketView `json:"next,omitempty"`
}

type PacketView struct {
	Offset        int64         `json:"offset"`
	PacketIndex   *int64        `json:"packetIndex,omitempty"`
	BytesHex      string        `json:"bytesHex"`
	HeaderHex     string        `json:"headerHex,omitempty"`
	PID           *uint16       `json:"pid,omitempty"`
	CC            *uint8        `json:"cc,omitempty"`
	TEI           bool          `json:"tei"`
	PayloadStart  bool          `json:"payloadStart"`
	Payload       bool          `json:"payload"`
	Adaptation    bool          `json:"adaptation"`
	Discontinuity bool          `json:"discontinuity"`
	Scrambling    uint8         `json:"scrambling"`
	PCRTicks      *int64        `json:"pcrTicks,omitempty"`
	HeaderProblem string        `json:"headerProblem,omitempty"`
	Source        *PacketSource `json:"source,omitempty"`

	chineseHeaderProblem string
}

func (p PacketView) HeaderProblemText(language locale.Language) string {
	return language.Text(p.HeaderProblem, p.chineseHeaderProblem)
}

func valuePtr[T any](value T) *T {
	return &value
}
