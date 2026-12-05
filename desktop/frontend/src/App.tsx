import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { desktop, messageOf } from "./bridge";
import { EvidencePanel } from "./Evidence";
import { count, detailOf, fileSize, hex, pidText, spacedHex, timecode, titleOf } from "./format";
import { Icon } from "./Icon";
import type { EventEntry, Evidence, Progress, Report, TimestampReport } from "./model";
import { Segments } from "./Segments";
import { Sidebar, Summary } from "./Summary";
import { Timeline } from "./Timeline";
import { TimestampTimeline, type TimestampSelection } from "./TimestampTimeline";

const pageSize = 8;
type View = "bitrate" | "timestamps" | "segments";

export function App() {
  const [report, setReport] = useState<Report | null>(null);
  const [pid, setPID] = useState<number | null>(null);
  const [selected, setSelected] = useState<number | null>(null);
  const [view, setView] = useState<View>("bitrate");
  const [segmentIndex, setSegmentIndex] = useState<number | null>(null);
  const [segmentDetail, setSegmentDetail] = useState<{ index: number; timestamps?: TimestampReport; error?: string }>();
  const [timestamp, setTimestamp] = useState<TimestampSelection | null>(null);
  const [pendingPath, setPendingPath] = useState("");
  const [progress, setProgress] = useState<Progress | null>(null);
  const [notice, setNotice] = useState<{ text: string; error: boolean } | null>(null);
  const [evidence, setEvidence] = useState<Evidence>();
  const [evidenceError, setEvidenceError] = useState("");
  const [evidenceLoading, setEvidenceLoading] = useState(false);
  const [exporting, setExporting] = useState(false);
  const busy = useRef(false);
  const dialog = useRef(false);
  const noticeTimeout = useRef<ReturnType<typeof setTimeout>>();

  const showNotice = useCallback((text: string, error = false) => {
    clearTimeout(noticeTimeout.current);
    setNotice({ text, error });
    if (!error) noticeTimeout.current = setTimeout(() => setNotice(null), 5000);
  }, []);

  const load = useCallback(async (path: string) => {
    if (!path || busy.current) return;
    busy.current = true;
    setPendingPath(path);
    setNotice(null);
    setProgress(null);
    try {
      const next = await desktop().Analyze(path);
      setReport(next);
      setPID(null);
      setView(next.segments?.length ? "segments" : "bitrate");
      setSegmentIndex(null);
      setSegmentDetail(undefined);
      setTimestamp(null);
      const withOffset = next.events.findIndex(event => event.offset !== undefined);
      setSelected(next.events.length ? Math.max(0, withOffset) : null);
    } catch (err) {
      const detail = messageOf(err);
      showNotice(detail === "分析已取消" ? detail : "无法完成分析 · " + detail, detail !== "分析已取消");
    } finally {
      busy.current = false;
      setPendingPath("");
    }
  }, [showNotice]);

  const open = useCallback(async () => {
    if (busy.current || dialog.current) return;
    dialog.current = true;
    try {
      const path = await desktop().OpenFile();
      if (path) void load(path);
    } catch (err) {
      showNotice(messageOf(err), true);
    } finally {
      dialog.current = false;
    }
  }, [load, showNotice]);

  useEffect(() => {
    const runtime = window.runtime;
    const offProgress = runtime?.EventsOn("scan:progress", next => {
      if (busy.current) setProgress(next);
    });
    runtime?.OnFileDrop((_x, _y, paths) => {
      if (paths.length && !dialog.current) void load(paths[0]);
    }, true);
    if (window.go?.main?.App) {
      void desktop().InitialPath().then(path => {
        if (path) void load(path);
      }).catch(err => showNotice(messageOf(err), true));
    }
    const shortCut = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "o") {
        event.preventDefault();
        void open();
      }
    };
    window.addEventListener("keydown", shortCut);
    return () => {
      offProgress?.();
      runtime?.OnFileDropOff();
      window.removeEventListener("keydown", shortCut);
      clearTimeout(noticeTimeout.current);
    };
  }, [load, open, showNotice]);

  const chosenSegment = report?.segments?.find(row => row.index === segmentIndex);
  const segment = view === "segments" ? chosenSegment : undefined;
  const segmentName = segment && (segment.initialization ? "初始化段" : "切片 #" + (segment.mediaSequence ?? segment.index));
  const detail = segmentDetail?.index === segment?.index ? segmentDetail : undefined;
  useEffect(() => {
    setSegmentDetail(undefined);
    if (!segment || segment.error || segment.initialization || pendingPath) return;
    let current = true;
    void desktop().SegmentTimestamps(segment.index).then(timestamps => {
      if (current) setSegmentDetail({ index: segment.index, timestamps });
    }).catch(err => {
      if (current) setSegmentDetail({ index: segment.index, error: messageOf(err) });
    });
    return () => { current = false; };
  }, [segment, pendingPath]);

  const scope = useMemo(() => (report?.events ?? []).map((event, index) => ({ index, event }))
    .filter(({ event }) => !segment || event.source?.segment === segment.index), [report, segment]);
  const entries = useMemo(() => scope.filter(({ event }) =>
    pid === null || event.pid === undefined || event.pid === pid), [scope, pid]);
  const active = selected === null ? undefined : report?.events[selected];
  useEffect(() => {
    let current = true;
    setEvidence(undefined);
    setEvidenceError("");
    setEvidenceLoading(false);
    const request = timestamp ? (segment ? desktop().InspectOffset(timestamp.point.offset) :
      desktop().InspectTimestamp(timestamp.pid, timestamp.index)) :
      active?.offset !== undefined && selected !== null ? desktop().InspectEvent(selected) : null;
    if (request) {
      setEvidenceLoading(true);
      void request.then(data => {
        if (current) setEvidence(data);
      }).catch(err => {
        if (current) setEvidenceError(messageOf(err));
      }).finally(() => {
        if (current) setEvidenceLoading(false);
      });
    }
    return () => { current = false; };
  }, [report, selected, active, timestamp, segment]);

  const selectPID = (next: number | null) => {
    setPID(next);
    if (timestamp && (next === null || timestamp.pid === next)) return;
    setTimestamp(null);
    if (active && (next === null || active.pid === undefined || active.pid === next)) return;
    const entry = scope.find(({ event }) => next === null || event.pid === next || event.pid === undefined);
    setSelected(entry?.index ?? null);
  };

  function selectEvent(index: number) {
    setTimestamp(null);
    setSelected(index);
    if (view !== "segments" && report?.events[index]?.timestamp) setView("timestamps");
  }

  function selectTimestamp(point: TimestampSelection) {
    setSelected(null);
    setTimestamp(point);
  }

  function selectView(next: View) {
    if (next === view) return;
    setView(next);
    setTimestamp(null);
    setSelected(null);
  }

  function selectSegment(next: number | null) {
    setSegmentIndex(next);
    setTimestamp(null);
    const entry = report?.events.findIndex(event => (next === null || event.source?.segment === next) &&
      (pid === null || event.pid === undefined || event.pid === pid)) ?? -1;
    setSelected(entry < 0 ? null : entry);
  }

  async function exportReport() {
    if (dialog.current || busy.current) return;
    dialog.current = true;
    setExporting(true);
    try {
      const path = await desktop().ExportJSON();
      if (path) showNotice("已保存 " + path.split(/[\\/]/).at(-1));
    } catch (err) {
      showNotice("导出失败 · " + messageOf(err), true);
    } finally {
      dialog.current = false;
      setExporting(false);
    }
  }

  async function copyEvidence() {
    if ((!active && !timestamp) || !report) return;
    const parts = [report.file.name + " · " + (active ? titleOf(active) : "PES 时间戳")];
    if (active) {
      parts.push(detailOf(active));
      if (active.pid !== undefined) parts.push("PID " + pidText(active.pid));
      if (active.timeSeconds !== undefined) parts.push("PCR ~" + timecode(active.timeSeconds));
      if (active.packetIndex !== undefined) parts.push("包号 #" + active.packetIndex);
      if (active.offset !== undefined) parts.push("偏移 " + hex(active.offset));
      if (active.expected !== undefined) parts.push("预期 " + active.expected);
      if (active.actual !== undefined) parts.push("实际 " + active.actual);
      if (active.timestamp) parts.push("前一 DTS " + active.timestamp.previousDts + " · DTS " + active.timestamp.dts);
    }
    if (timestamp) {
      const { point } = timestamp;
      parts.push("PID " + pidText(timestamp.pid), "包号 #" + point.packetIndex, "偏移 " + hex(point.offset), "PTS " + point.pts);
      if (point.dts !== undefined) parts.push("DTS " + point.dts);
    }
    const source = active?.source ?? timestamp?.point.source;
    if (source) parts.push("切片 #" + source.segment + " · " + source.name + " · " + hex(source.offset));
    if (evidence) parts.push(spacedHex(evidence.selected.bytesHex));
    try {
      await desktop().CopyText(parts.join("\n"));
      showNotice("包证据已复制");
    } catch (err) {
      showNotice("复制失败 · " + messageOf(err), true);
    }
  }

  const running = pendingPath !== "";
  const busyLabel = progress?.phase === "done" ? "正在整理报告" : "正在扫描 TS 包";
  const fraction = progress?.sizeBytes ? Math.min(1, progress.readBytes / progress.sizeBytes) : undefined;
  return (
    <div className="application">
      <header className="app-bar">
        <div className="app-brand"><span className="brand-icon"><Icon name="brand" size={23} /></span>
          <div><strong>TS Inspector</strong><small>MPEG-TS 文件分析</small></div>
        </div>
        <div className="bar-actions">
          <button type="button" className="button" disabled={!report || running || exporting} onClick={() => void exportReport()}>
            <Icon name="export" size={16} />导出 JSON
          </button>
          <button type="button" className="button primary" disabled={running || exporting} onClick={() => void open()} title="Ctrl / Cmd + O">
            <Icon name="folder" size={17} />打开文件
          </button>
        </div>
      </header>
      <div className="app-body">
        <Sidebar report={report} pid={pid} onPID={selectPID} />
        <main className="workspace" aria-busy={running}>
          {running && <section className="scan-status" role="status" aria-live="polite">
            <div><strong>{busyLabel}</strong><span>{pendingPath.split(/[\\/]/).at(-1)}</span></div>
            <progress max={1} value={fraction} aria-label={busyLabel} />
            <button type="button" className="button small" onClick={() => void desktop().Cancel()}>取消</button>
          </section>}
          {!report && <div className="empty-workspace">
            <div className="empty-drop">
              <div className="empty-icon"><Icon name="brand" size={52} /></div>
              <h1>打开 TS 或本地 HLS</h1>
              <p>拖入 TS 文件，或打开与切片一起保存在本机的 .m3u8 清单。</p>
              <button type="button" className="button primary empty-action" onClick={() => void open()} disabled={running}>
                <Icon name="folder" size={18} />选择本地文件
              </button>
              <small>188 字节 TS 包 · 本地只读分析</small>
            </div>
          </div>}
          {report && <>
            <Summary report={report} />
            <div className="analysis-switch" role="group" aria-label="分析视图">
              <button type="button" aria-pressed={view === "bitrate"} onClick={() => selectView("bitrate")}>码率与包</button>
              <button type="button" aria-pressed={view === "timestamps"} onClick={() => selectView("timestamps")}>PTS / DTS</button>
              {!!report.segments?.length && <button type="button" aria-pressed={view === "segments"} onClick={() => selectView("segments")}>HLS 切片</button>}
            </div>
            {view === "bitrate" && <Timeline timeline={report.timeline} pid={pid} events={entries} selected={selected} onEvent={selectEvent} />}
            {view === "timestamps" && <TimestampTimeline timestamps={report.timestamps} segments={report.segments}
              size={report.file.sizeBytes} highlightedSegment={chosenSegment}
              pid={pid} selected={timestamp} onSelect={selectTimestamp} focusOffset={active?.offset} />}
            {view === "segments" && report.segments && <Segments key={report.file.name} segments={report.segments}
              selected={segment} pid={pid} onSelect={selectSegment} />}
            {segment && !segment.error && !segment.initialization && (detail?.timestamps
              ? <TimestampTimeline key={segment.index} timestamps={detail.timestamps} startOffset={segment.startOffset}
                size={segment.length} pid={pid} selected={timestamp} onSelect={selectTimestamp} focusOffset={active?.offset} />
              : <div className="panel segment-load" role={detail?.error ? "alert" : "status"}>{detail?.error ?? "正在读取切片时间戳"}</div>)}
            <div className="investigation">
              <EventList key={[report.file.name, pid, segment?.index].join(":")} entries={entries}
                total={segment ? segment.eventCount ?? scope.length : report.eventCount} stored={scope.length}
                selected={selected} onSelect={selectEvent} pid={pid} segmentName={segmentName} />
              <EvidencePanel key={timestamp ? timestamp.pid + ":" + timestamp.index : selected ?? "none"}
                event={active} timestamp={timestamp} evidence={evidence} loading={evidenceLoading}
                error={evidenceError} onCopy={() => void copyEvidence()} />
            </div>
          </>}
          {notice && <div className="notice" data-error={notice.error} role={notice.error ? "alert" : "status"}>
            <Icon name={notice.error ? "crosshair" : "check"} size={16} /><span>{notice.text}</span>
            <button className="icon-button" aria-label="关闭提示" onClick={() => setNotice(null)}><Icon name="x" size={15} /></button>
          </div>}
        </main>
      </div>
    </div>
  );
}

function EventList({ entries, total, stored, selected, onSelect, pid, segmentName }: {
  entries: EventEntry[]; total: number; stored: number; selected: number | null;
  onSelect: (index: number) => void; pid: number | null; segmentName?: string;
}) {
  const [page, setPage] = useState(0);
  const selectedPosition = entries.findIndex(entry => entry.index === selected);
  const maxPage = Math.max(0, Math.ceil(entries.length / pageSize) - 1);
  const currentPage = Math.min(page, maxPage);
  useEffect(() => {
    if (selectedPosition >= 0) setPage(Math.floor(selectedPosition / pageSize));
  }, [selectedPosition]);
  const visible = entries.slice(currentPage * pageSize, (currentPage + 1) * pageSize);
  return (
    <section className="panel events-panel" aria-labelledby="events-title">
      <div className="panel-heading">
        <div><h2 id="events-title">异常与观察</h2>
          <p>{segmentName && segmentName + " · "}{pid === null ? "全部已扫描 PID" : "PID " + pidText(pid)}</p></div>
        <span className="event-count mono">{count(pid === null ? total : entries.length)}</span>
      </div>
      {total > stored && <div className="event-limit">定位列表记录了 {count(stored)} 项，全量计数可在 JSON 中查看。</div>}
      {visible.length > 0 ? <>
        <div className="event-columns" aria-hidden="true"><span>位置</span><span>事件</span><span>PID</span></div>
        <div className="event-list" aria-label="可定位的诊断事件">
          {visible.map(({ index, event }) => {
            const location = event.timeSeconds !== undefined ? timecode(event.timeSeconds)
              : event.offset !== undefined ? hex(event.offset) : event.source ? "切片 #" + event.source.segment : "全文件";
            return <button type="button" key={index} className="event-row" aria-pressed={index === selected} onClick={() => onSelect(index)}>
              <span className="mono event-position">{location}</span>
              <span className="event-name"><span className="event-dot" data-level={event.level} />{titleOf(event)}</span>
              <span className="mono event-pid">{event.pid === undefined ? "—" : pidText(event.pid)}</span>
            </button>;
          })}
        </div>
        {maxPage > 0 && <div className="event-pages">
          <span>{count(currentPage * pageSize + 1)}–{count(currentPage * pageSize + visible.length)} / {count(entries.length)}</span>
          <button className="icon-button" type="button" disabled={currentPage === 0} aria-label="上一页" onClick={() => setPage(currentPage - 1)}><Icon name="back" size={16} /></button>
          <button className="icon-button" type="button" disabled={currentPage >= maxPage} aria-label="下一页" onClick={() => setPage(currentPage + 1)}><Icon name="chevron" size={16} /></button>
        </div>}
      </> : <div className="panel-placeholder"><Icon name="check" size={22} />{total > stored ? "此筛选条件下没有已记录的事件" : "当前范围未发现已检查的异常"}</div>}
    </section>
  );
}
