export interface Report {
  schemaVersion: number;
  toolVersion: string;
  file: FileSummary;
  transportId?: number;
  programs: Program[];
  streams: Stream[];
  pids: PIDStats[];
  probe: { state: string; source: string };
  timeline: Timeline;
  timestamps: TimestampReport;
  segments?: SegmentInfo[];
  partial?: boolean;
  eventCount: number;
  eventCounts: Record<string, number>;
  events: Diagnostic[];
}

export interface ReportView {
  report: Report;
  chineseEventDetails?: string[];
  chineseSegmentErrors?: Record<number, string>;
}

interface FileSummary {
  name: string;
  sizeBytes: number;
  packetSize: number;
  packetCount: number;
  skippedBytes: number;
  tailBytes: number;
  durationSeconds?: number;
  durationSource?: string;
  averageBitrate?: number;
}

interface Program {
  number: number;
  pmtPid: number;
  pcrPid?: number;
  pmtVersion?: number;
  streamPids: number[];
}

export interface Stream {
  pid: number;
  kind: string;
  codec?: string;
  streamType?: number;
  language?: string;
  profile?: string;
  width?: number;
  height?: number;
  pixelFormat?: string;
  frameRate?: string;
  frameRateSource?: string;
  sampleRate?: number;
  channels?: number;
  channelLayout?: string;
  frames?: number;
  keyframes?: number;
  metadata?: { header: string; packetIndex: number; offset: number; source?: PacketSource };
}

export interface PIDStats {
  pid: number;
  packets: number;
  payloadPackets: number;
  continuityErrors: number;
  transportErrors: number;
  duplicates: number;
  scrambledPackets: number;
  pcrSamples: number;
}

export interface Diagnostic {
  code: string;
  level: string;
  pid?: number;
  packetIndex?: number;
  offset?: number;
  timeSeconds?: number;
  headerHex?: string;
  detail: string;
  expected?: string;
  actual?: string;
  byteCount?: number;
  source?: PacketSource;
  timestamp?: { previousDts: number; dts: number; deltaTicks: number; previousOffset: number };
}

export interface PacketSource {
  segment: number;
  name: string;
  offset: number;
}

export interface SegmentInfo {
  index: number;
  name: string;
  startOffset: number;
  sourceOffset: number;
  length: number;
  discontinuity?: boolean;
  initialization?: boolean;
  mediaSequence?: string;
  declaredDurationSeconds?: number;
  error?: string;
  eventCount?: number;
  continuityErrors?: number;
  transportErrors?: number;
  tracks?: Record<string, SegmentTrack>;
  boundary?: {
    previousSegment: number;
    status: "unknown" | "continuous" | "declared" | "suspected" | "unavailable";
    dts?: Array<{ pid: number; deltaTicks: number; previousOffset: number; offset: number; issue?: string }>;
  };
}

interface SegmentClock {
  ticks: number;
  offset: number;
  packetIndex: number;
}

export interface SegmentTrack {
  kind: string;
  ptsCount: number;
  dtsCount: number;
  firstPts: SegmentClock;
  lastPts: SegmentClock;
  firstDts?: SegmentClock;
  lastDts?: SegmentClock;
}

export interface TimestampReport {
  clockHz: number;
  epochCount: number;
  tracks: TimestampTrack[];
  epochs: Array<{ id: number; program?: number; reason: string; startOffset: number; originPts: number }>;
  avOffsets: Array<{
    program: number; epoch: number; videoPid: number; audioPid: number;
    videoOffset: number; audioOffset: number; deltaTicks: number;
  }>;
}

export interface TimestampTrack {
  pid: number;
  kind: string;
  ptsCount: number;
  dtsCount: number;
  points: TimestampPoint[];
}

export interface TimestampPoint {
  epoch: number;
  offset: number;
  packetIndex: number;
  pts: number;
  dts?: number;
  relativePts: number;
  relativeDts?: number;
  dtsDelta?: number;
  source?: PacketSource;
}

export interface EventEntry {
  index: number;
  event: Diagnostic;
}

export interface Timeline {
  axis: "time" | "byte";
  pcrPid?: number;
  fallbackReason?: string;
  bins: TimeBin[];
}

export interface TimeBin {
  startByte: number;
  endByte: number;
  startTime?: number;
  endTime?: number;
  packets: number;
  byPid: Record<string, number>;
}

export interface Evidence {
  selected: PacketView;
  previous?: PacketView;
  next?: PacketView;
}

export interface EvidenceView {
  evidence: Evidence;
  chineseHeaderProblems?: Partial<Record<"selected" | "previous" | "next", string>>;
}

export interface PacketView {
  offset: number;
  packetIndex?: number;
  bytesHex: string;
  headerHex?: string;
  pid?: number;
  cc?: number;
  tei: boolean;
  payloadStart: boolean;
  payload: boolean;
  adaptation: boolean;
  discontinuity: boolean;
  scrambling: number;
  pcrTicks?: number;
  headerProblem?: string;
  source?: PacketSource;
}

export interface Progress {
  phase: "scan" | "done";
  readBytes: number;
  sizeBytes: number;
}
