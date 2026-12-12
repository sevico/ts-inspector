import type { Diagnostic, Stream } from "./model";
import { useLanguage } from "./locale";
import type { MessageKey } from "./messages";

const integers = { en: new Intl.NumberFormat("en"), "zh-CN": new Intl.NumberFormat("zh-CN") };
export const hex = (value: number, digits = 0) => "0x" + value.toString(16).toUpperCase().padStart(digits, "0");
export const pidText = (pid: number) => hex(pid, 4);

function fileSize(bytes: number, count: (value: number) => string) {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  const power = Math.min(Math.max(0, Math.floor(Math.log2(Math.max(bytes, 1)) / 10)), units.length - 1);
  return (power ? (bytes / (1024 ** power)).toFixed(2) : count(bytes)) + " " + units[power];
}

export function timecode(seconds: number) {
  const ms = Math.max(0, Math.round(seconds * 1000));
  const minutes = Math.floor(ms / 60000);
  const rest = ms % 60000;
  return String(minutes).padStart(2, "0") + ":" +
    String(Math.floor(rest / 1000)).padStart(2, "0") + "." + String(rest % 1000).padStart(3, "0");
}

export function spacedHex(bytes: string) {
  return bytes.match(/.{1,2}/g)?.join(" ") ?? "";
}

export function signedMilliseconds(ticks: number, clockHz = 90_000) {
  const value = ticks * 1000 / clockHz;
  return (value > 0 ? "+" : "") + value.toFixed(3) + " ms";
}

const codecs: Record<string, string> = {
  h264: "H.264 / AVC", hevc: "H.265 / HEVC", vvc: "H.266 / VVC",
  aac: "AAC / ADTS", aac_latm: "AAC / LATM", ac3: "AC-3", eac3: "E-AC-3",
  mp2: "MP2", mp3: "MP3", timed_id3: "ID3", mpeg2video: "MPEG-2 Video",
};

export function fps(rate: string) {
  const [numerator, denominator] = rate.split("/").map(Number);
  return Number((numerator / denominator).toFixed(3)) + " fps";
}

const eventLabels: Partial<Record<string, MessageKey>> = {
  cc_discontinuity: "ccDiscontinuity", tei: "teiSet", sync_loss: "syncLoss", trailing_bytes: "trailingBytes",
  packet_invalid: "invalidPacket", psi_invalid: "invalidPSI", psi_crc: "psiCRC", pat_missing: "missingPAT",
  pmt_missing: "missingPMT", scrambled: "scrambledPacket", pcr_jump: "pcrJump", pcr_discontinuity: "pcrDiscontinuity",
  pcr_pid_changed: "pcrPIDChanged", dts_regression: "dtsRegressionNotice", dts_gap: "dtsGapNotice",
  pts_before_dts: "ptsBeforeDTS", hls_discontinuity: "hlsDiscontinuity", hls_segment_unavailable: "unavailableSegment",
  hls_duration_mismatch: "hlsDurationMismatch", hls_missing_keyframe: "hlsMissingKeyframe",
  hls_leading_non_keyframe: "hlsLeadingNonKeyframe", pes_discontinuity: "pesDiscontinuity",
};

export function useFormat() {
  const settings = useLanguage();
  const { language, t } = settings;
  const count = integers[language].format;
  return {
    ...settings,
    count,
    fileSize: (bytes: number) => fileSize(bytes, count),
    codecName: (stream: Stream) => codecs[stream.codec ?? ""] ?? stream.codec ?? t("unknownCodec"),
    kindName: (kind: string) => kind === "video" || kind === "audio" || kind === "subtitle" || kind === "data" ? t(kind) : kind,
    titleOf: (event: Diagnostic) => {
      const key = eventLabels[event.code];
      return key ? t(key) : event.code;
    },
    detailOf: (event: Diagnostic, chinese?: string) => language === "zh-CN" && chinese ? chinese : event.detail,
    severity: (level: string) => level === "error" || level === "warning" || level === "notice" ? t(level) : level,
  };
}
