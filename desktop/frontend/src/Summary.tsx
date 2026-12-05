import type { PIDStats, Report } from "./model";
import { version as appVersion } from "../package.json";
import { codecName, count, fileSize, fps, hex, kindName, pidText, timecode } from "./format";
import { Icon } from "./Icon";

export function Sidebar({ report, pid, onPID }: {
  report: Report | null; pid: number | null; onPID: (pid: number | null) => void;
}) {
  const systemPids = report?.pids.filter(row => !report.streams.some(stream => stream.pid === row.pid)) ?? [];
  return (
    <aside className="sidebar" aria-label="节目和 PID">
      <div className="sidebar-body">
        <div className="sidebar-label"><h2>节目与 PID</h2>{report && <span className="mono">{report.pids.length}</span>}</div>
        <button type="button" className="pid-button all-pids" aria-pressed={pid === null} disabled={!report} onClick={() => onPID(null)}>
          <Icon name="grid" size={15} /><span>全部 PID</span>{report && <small className="mono">{count(report.file.packetCount)}</small>}
        </button>
        {report ? <>
          {report.programs.map(program => <section key={program.number} className="program">
            <h3><Icon name="layers" size={15} />节目 {program.number}</h3>
            <p className="mono">PMT {pidText(program.pmtPid)}{program.pcrPid !== undefined && " · PCR " + pidText(program.pcrPid)}</p>
            <div>
              {program.streamPids.map((streamPID, index) => {
                const stream = report.streams.find(row => row.pid === streamPID);
                const stats = report.pids.find(row => row.pid === streamPID);
                return <PIDRow key={streamPID + ":" + index} pid={streamPID} stats={stats} active={pid === streamPID}
                  label={stream ? kindName(stream.kind) : "流"} icon={stream?.kind === "video" ? "film" : stream?.kind === "audio" ? "audio" : "layers"}
                  onClick={onPID} />;
              })}
            </div>
          </section>)}
          {report.streams.filter(stream => !report.programs.some(program => program.streamPids.includes(stream.pid))).map(stream =>
            <PIDRow key={stream.pid} pid={stream.pid} stats={report.pids.find(row => row.pid === stream.pid)}
              active={pid === stream.pid} label={kindName(stream.kind)} icon={stream.kind === "video" ? "film" : "audio"} onClick={onPID} />)}
          {systemPids.length > 0 && <details className="system-pids" open={systemPids.some(row => row.pid === pid) || undefined}>
            <summary>其他 PID <span className="mono">{systemPids.length}</span></summary>
            {systemPids.map(row => <PIDRow key={row.pid} pid={row.pid} stats={row} active={pid === row.pid}
              label={systemLabel(row.pid, report)} icon="layers" onClick={onPID} />)}
          </details>}
        </> : <p className="sidebar-empty">打开文件后显示节目表与各 PID。</p>}
      </div>
      <div className="sidebar-footer">
        <span className="status-dot" data-state={report?.probe.state ?? "idle"} />
        <span>本地分析</span>
        <span className="mono">v{report?.toolVersion ?? appVersion}</span>
      </div>
    </aside>
  );
}

function systemLabel(pid: number, report: Report) {
  if (pid === 0) return "PAT";
  if (pid === 0x11) return "SDT";
  if (pid === 0x1fff) return "空包";
  if (report.programs.some(program => program.pmtPid === pid)) return "PMT";
  if (report.programs.some(program => program.pcrPid === pid)) return "PCR";
  return "TS";
}

function PIDRow({ pid, active, stats, label, icon, onClick }: {
  pid: number; active: boolean; stats?: PIDStats; label: string; icon: string; onClick: (pid: number) => void;
}) {
  return <button type="button" className="pid-button pid-row" aria-pressed={active} onClick={() => onClick(pid)}>
    <Icon name={icon} size={15} /><span>{label}</span><strong className="mono">{pidText(pid)}</strong>
    {stats && <small className="mono" title={count(stats.packets) + " 包"}>{count(stats.packets)}</small>}
  </button>;
}

export function Summary({ report }: { report: Report }) {
  const file = report.file;
  const metrics = [
    ["估算时长", file.durationSeconds === undefined ? "—" : timecode(file.durationSeconds),
      file.durationSource === "pcr" ? "PCR 估算" : file.durationSource === "hls" ? "HLS EXTINF 总和" : "时基未定"],
    ["文件大小", fileSize(file.sizeBytes), count(file.sizeBytes) + " B"],
    ["平均总码率", file.averageBitrate === undefined ? "—" : (file.averageBitrate / 1e6).toFixed(2) + " Mb/s",
      report.partial ? "切片不全" : "全部 TS 字节"],
    ["TS 包长", file.packetSize + " B", count(file.packetCount) + " 包"],
  ];
  return <>
    <div className="file-heading">
      <h1>{file.name}</h1>
      <div className="file-meta"><strong>MPEG-TS</strong><span>{report.programs.length} 个节目</span>
        <span>{report.streams.length} 条流</span><span>{report.pids.length} 个 PID</span>
        {report.segments && <span>{report.segments.filter(segment => !segment.initialization).length} 个切片</span>}
        {report.transportId !== undefined && <span className="mono">TSID {hex(report.transportId, 4)}</span>}
        {file.skippedBytes > 0 && <span>跳过 {count(file.skippedBytes)} B</span>}
      </div>
    </div>
    <dl className="panel metric-grid">
      {metrics.map(([label, value, note]) => <div key={label} className="metric">
        <dt>{label}</dt><dd className="mono">{value}</dd><small>{note}</small>
      </div>)}
    </dl>
    {report.streams.length > 0 && <div className="stream-grid" aria-label="音视频参数">
      {report.streams.map(stream => {
        const dimensions = stream.width && stream.height ? stream.width + " × " + stream.height : undefined;
        const sampleRate = stream.sampleRate ? stream.sampleRate / 1000 + " kHz" : undefined;
        const values = stream.kind === "video" ? [
          dimensions ?? "分辨率未知",
          stream.frameRate ? fps(stream.frameRate) + (stream.frameRateSource === "sps_vui" ? "（SPS 声明）" : "") : "帧率未知",
          stream.profile, stream.pixelFormat,
        ] : stream.kind === "audio" ? [
          sampleRate ?? "采样率未知", stream.channels ? stream.channels + " 声道" : "声道数未知",
          stream.profile, stream.channelLayout,
        ] : [];
        const metadata = stream.metadata;
        const source = metadata?.source;
        return <section className="panel stream-card" key={stream.pid}>
          <span className="stream-icon"><Icon name={stream.kind === "video" ? "film" : stream.kind === "audio" ? "audio" : "layers"} size={18} /></span>
          <div className="stream-copy">
            <h2>{kindName(stream.kind)}<span> / </span>{codecName(stream)}</h2>
            {(values.length > 0 || stream.language) && <p>{[...values, stream.language].filter(Boolean).join(" · ")}</p>}
            {metadata && <p className="stream-source" title={source && source.name + " · " + hex(source.offset)}>
              {metadata.header.toUpperCase()} · 包 {count(metadata.packetIndex)} · <span className="mono">{hex(metadata.offset)}</span>
            </p>}
          </div>
          <span className="stream-pid mono">{pidText(stream.pid)}</span>
        </section>;
      })}
    </div>}
  </>;
}
