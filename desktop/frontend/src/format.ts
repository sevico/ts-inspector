import type { Diagnostic, Stream } from "./model";

const integer = new Intl.NumberFormat("zh-CN");
export const count = (value: number) => integer.format(value);
export const hex = (value: number, digits = 0) => "0x" + value.toString(16).toUpperCase().padStart(digits, "0");
export const pidText = (pid: number) => hex(pid, 4);

export function fileSize(bytes: number) {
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

export function codecName(stream: Stream) {
  return codecs[stream.codec ?? ""] ?? stream.codec ?? "未知编码";
}

export function kindName(kind: string) {
  return ({ video: "视频", audio: "音频", subtitle: "字幕", data: "数据" } as Record<string, string>)[kind] ?? kind;
}

export function fps(rate: string) {
  const [numerator, denominator] = rate.split("/").map(Number);
  return Number((numerator / denominator).toFixed(3)) + " fps";
}

const eventLabels: Record<string, [string, string?]> = {
  cc_discontinuity: ["CC 不连续", "同一 PID 的连续计数器与预期值不符。"],
  tei: ["TEI 置位", "TS 包头的传输错误标志为 1。"],
  sync_loss: ["包同步丢失", "扫描在该偏移处失去 188 字节对齐，证据显示跳过的字节。"],
  trailing_bytes: ["文件末尾残包", "文件以不完整的 TS 包或额外字节结尾。"],
  packet_invalid: ["TS 包头异常"],
  psi_invalid: ["节目表结构异常"],
  psi_crc: ["节目表 CRC 错误", "PAT 或 PMT 的 CRC-32/MPEG-2 校验不匹配。"],
  pat_missing: ["未读到有效 PAT", "切片可能依赖 HLS 播放列表指定的初始化段。"],
  pmt_missing: ["未读到有效 PMT"],
  scrambled: ["包标记为加扰", "TS 包头的加扰控制字段已置位。"],
  pcr_jump: ["PCR 跳变 · 待确认", "相邻 PCR 发生明显变化。可结合原始 HLS 切片确认。"],
  pcr_discontinuity: ["PCR 不连续标记", "承载 PCR 的 PID 上出现了不连续标志。"],
  pcr_pid_changed: ["PCR PID 变化", "当前节目的 PMT 更新了 PCR PID。"],
  dts_regression: ["DTS 回退 · 待确认", "处理正常回绕后，同一 PID 的解码时间戳向后跳变。"],
  dts_gap: ["DTS 间隔过大 · 待确认", "相邻已记录的 DTS 间隔超过当前参考值。"],
  hls_discontinuity: ["HLS 声明的断点", "本地清单为该切片标注了 EXT-X-DISCONTINUITY。"],
  hls_segment_unavailable: ["切片不可用"],
  pes_discontinuity: ["TS 声明的断点", "TS 包中的不连续标记开启了新的时间戳区间。"],
};

export const titleOf = (event: Diagnostic) => eventLabels[event.code]?.[0] ?? event.code;
export const detailOf = (event: Diagnostic) => eventLabels[event.code]?.[1] ?? event.detail;
export const severity = (level: string) => ({ error: "错误", warning: "警告", notice: "提示" }[level] ?? level);
