import type { PIDStats, Report } from "./model";
import { version as appVersion } from "../package.json";
import { fps, hex, pidText, timecode, useFormat } from "./format";
import { Icon } from "./Icon";
import type { Translate } from "./messages";

export function Sidebar({ report, pid, onPID }: {
  report: Report | null; pid: number | null; onPID: (pid: number | null) => void;
}) {
  const { t, count, kindName } = useFormat();
  const systemPids = report?.pids.filter(row => !report.streams.some(stream => stream.pid === row.pid)) ?? [];
  return (
    <aside className="sidebar" aria-label={t("programsAndPIDs")}>
      <div className="sidebar-body">
        <div className="sidebar-label"><h2>{t("programsAndPIDs")}</h2>{report && <span className="mono">{report.pids.length}</span>}</div>
        <button type="button" className="pid-button all-pids" aria-pressed={pid === null} disabled={!report} onClick={() => onPID(null)}>
          <Icon name="grid" size={15} /><span>{t("allPIDs")}</span>{report && <small className="mono">{count(report.file.packetCount)}</small>}
        </button>
        {report ? <>
          {report.programs.map(program => <section key={program.number} className="program">
            <h3><Icon name="layers" size={15} />{t("program", { number: program.number })}</h3>
            <p className="mono">PMT {pidText(program.pmtPid)}{program.pcrPid !== undefined && " · PCR " + pidText(program.pcrPid)}</p>
            <div>
              {program.streamPids.map((streamPID, index) => {
                const stream = report.streams.find(row => row.pid === streamPID);
                const stats = report.pids.find(row => row.pid === streamPID);
                return <PIDRow key={streamPID + ":" + index} pid={streamPID} stats={stats} active={pid === streamPID}
                  label={stream ? kindName(stream.kind) : t("stream")} icon={stream?.kind === "video" ? "film" : stream?.kind === "audio" ? "audio" : "layers"}
                  onClick={onPID} />;
              })}
            </div>
          </section>)}
          {report.streams.filter(stream => !report.programs.some(program => program.streamPids.includes(stream.pid))).map(stream =>
            <PIDRow key={stream.pid} pid={stream.pid} stats={report.pids.find(row => row.pid === stream.pid)}
              active={pid === stream.pid} label={kindName(stream.kind)} icon={stream.kind === "video" ? "film" : "audio"} onClick={onPID} />)}
          {systemPids.length > 0 && <details className="system-pids" open={systemPids.some(row => row.pid === pid) || undefined}>
            <summary>{t("otherPIDs")} <span className="mono">{systemPids.length}</span></summary>
            {systemPids.map(row => <PIDRow key={row.pid} pid={row.pid} stats={row} active={pid === row.pid}
              label={systemLabel(row.pid, report, t)} icon="layers" onClick={onPID} />)}
          </details>}
        </> : <p className="sidebar-empty">{t("noPrograms")}</p>}
      </div>
      <div className="sidebar-footer">
        <span className="status-dot" data-state={report?.probe.state ?? "idle"} />
        <span>{t("localAnalysis")}</span>
        <span className="mono">v{report?.toolVersion ?? appVersion}</span>
      </div>
    </aside>
  );
}

function systemLabel(pid: number, report: Report, t: Translate) {
  if (pid === 0) return "PAT";
  if (pid === 0x11) return "SDT";
  if (pid === 0x1fff) return t("nullPacket");
  if (report.programs.some(program => program.pmtPid === pid)) return "PMT";
  if (report.programs.some(program => program.pcrPid === pid)) return "PCR";
  return "TS";
}

function PIDRow({ pid, active, stats, label, icon, onClick }: {
  pid: number; active: boolean; stats?: PIDStats; label: string; icon: string; onClick: (pid: number) => void;
}) {
  const { t, count } = useFormat();
  return <button type="button" className="pid-button pid-row" aria-pressed={active} onClick={() => onClick(pid)}>
    <Icon name={icon} size={15} /><span>{label}</span><strong className="mono">{pidText(pid)}</strong>
    {stats && <small className="mono" title={t("packetCount", { count: count(stats.packets) })}>{count(stats.packets)}</small>}
  </button>;
}

export function Summary({ report }: { report: Report }) {
  const { t, count, fileSize, kindName, codecName } = useFormat();
  const file = report.file;
  const metrics = [
    ["estimatedDuration", file.durationSeconds === undefined ? "—" : timecode(file.durationSeconds),
      t(file.durationSource === "pcr" ? "pcrEstimate" : file.durationSource === "hls" ? "extinfTotal" : "unknownTimeBase")],
    ["fileSize", fileSize(file.sizeBytes), count(file.sizeBytes) + " B"],
    ["averageBitrate", file.averageBitrate === undefined ? "—" : (file.averageBitrate / 1e6).toFixed(2) + " Mb/s",
      t(report.partial ? "partialAnalysis" : "allTSBytes")],
    ["tsPacketSize", file.packetSize + " B", t("packetCount", { count: count(file.packetCount) })],
  ] as const;
  return <>
    <div className="file-heading">
      <h1>{file.name}</h1>
      <div className="file-meta"><strong>MPEG-TS</strong><span>{t("programCount", { count: report.programs.length })}</span>
        <span>{t("streamCount", { count: report.streams.length })}</span><span>{t("pidCount", { count: report.pids.length })}</span>
        {report.segments && <span>{t("segmentCount", { count: report.segments.filter(segment => !segment.initialization).length })}</span>}
        {report.transportId !== undefined && <span className="mono">TSID {hex(report.transportId, 4)}</span>}
        {file.skippedBytes > 0 && <span>{t("skippedBytes", { count: count(file.skippedBytes) })}</span>}
      </div>
    </div>
    <dl className="panel metric-grid">
      {metrics.map(([label, value, note]) => <div key={label} className="metric">
        <dt>{t(label)}</dt><dd className="mono">{value}</dd><small>{note}</small>
      </div>)}
    </dl>
    {report.streams.length > 0 && <div className="stream-grid" aria-label={t("avParameters")}>
      {report.streams.map(stream => {
        const dimensions = stream.width && stream.height ? stream.width + " × " + stream.height : undefined;
        const sampleRate = stream.sampleRate ? stream.sampleRate / 1000 + " kHz" : undefined;
        const values = stream.kind === "video" ? [
          dimensions ?? t("unknownResolution"),
          stream.frameRate ? fps(stream.frameRate) + (stream.frameRateSource === "sps_vui" ? " (" + t("spsDeclared") + ")" : "") : t("unknownFrameRate"),
          stream.profile, stream.pixelFormat,
          stream.frames ? t("keyframesOfFrames", { keyframes: count(stream.keyframes ?? 0), frames: count(stream.frames) }) : undefined,
        ] : stream.kind === "audio" ? [
          sampleRate ?? t("unknownSampleRate"), stream.channels ? t("channels", { count: stream.channels }) : t("unknownChannelCount"),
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
              {metadata.header.toUpperCase()} · {t("packet", { number: count(metadata.packetIndex) })} · <span className="mono">{hex(metadata.offset)}</span>
            </p>}
          </div>
          <span className="stream-pid mono">{pidText(stream.pid)}</span>
        </section>;
      })}
    </div>}
  </>;
}
