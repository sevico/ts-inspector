import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { desktop, problemOf, problemText, type Problem } from "./bridge";
import { EvidencePanel, type PacketLookup } from "./Evidence";
import { hex, pidText, spacedHex, timecode, useFormat } from "./format";
import { Icon } from "./Icon";
import type { LanguageChoice } from "./locale";
import type { MessageKey, MessageValues } from "./messages";
import type { Diagnostic, EventEntry, EvidenceView, Progress, ReportView, TimestampReport } from "./model";
import { Segments } from "./Segments";
import { Sidebar, Summary } from "./Summary";
import { Timeline } from "./Timeline";
import { TimestampTimeline, type TimestampSelection } from "./TimestampTimeline";

const pageSize = 8;
type View = "bitrate" | "timestamps" | "segments";
type LevelFilter = "all" | "error" | "warning" | "notice";
type Notice = { key: MessageKey; error?: boolean; values?: MessageValues; problem?: Problem };
const severityLevels: Array<Exclude<LevelFilter, "all">> = ["error", "warning", "notice"];

export function App() {
  const { language, choice, setChoice, t, detailOf, titleOf } = useFormat();
  const [analysis, setAnalysis] = useState<ReportView | null>(null);
  const report = analysis?.report ?? null;
  const [pid, setPID] = useState<number | null>(null);
  const [levelFilter, setLevelFilter] = useState<LevelFilter>("all");
  const [codeFilter, setCodeFilter] = useState<string | null>(null);
  const [selected, setSelected] = useState<number | null>(null);
  const [view, setView] = useState<View>("bitrate");
  const [segmentIndex, setSegmentIndex] = useState<number | null>(null);
  const [segmentDetail, setSegmentDetail] = useState<{ index: number; timestamps?: TimestampReport; error?: Problem }>();
  const [timestamp, setTimestamp] = useState<TimestampSelection | null>(null);
  const [lookup, setLookup] = useState<PacketLookup | null>(null);
  const [pendingPath, setPendingPath] = useState("");
  const [progress, setProgress] = useState<Progress | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
  const [evidence, setEvidence] = useState<EvidenceView>();
  const [evidenceError, setEvidenceError] = useState<Problem>();
  const [evidenceLoading, setEvidenceLoading] = useState(false);
  const [exporting, setExporting] = useState(false);
  const busy = useRef(false);
  const dialog = useRef(false);
  const noticeTimeout = useRef<ReturnType<typeof setTimeout>>();

  const showNotice = useCallback((next: Notice) => {
    clearTimeout(noticeTimeout.current);
    setNotice(next);
    if (!next.error) noticeTimeout.current = setTimeout(() => setNotice(null), 5000);
  }, []);

  const load = useCallback(async (path: string) => {
    if (!path || busy.current) return;
    busy.current = true;
    setPendingPath(path);
    setNotice(null);
    setProgress(null);
    try {
      const next = await desktop().Analyze(path);
      setAnalysis(next);
      setPID(null);
      setLevelFilter("all");
      setCodeFilter(null);
      setView(next.report.segments?.length ? "segments" : "bitrate");
      setSegmentIndex(null);
      setSegmentDetail(undefined);
      setTimestamp(null);
      setLookup(null);
      const withOffset = next.report.events.findIndex(event => event.offset !== undefined);
      setSelected(next.report.events.length ? Math.max(0, withOffset) : null);
    } catch (err) {
      const problem = problemOf(err);
      showNotice(problem.code === "analysis_canceled" ? { key: "analysisCanceled" } : { key: "analysisFailed", error: true, problem });
    } finally {
      busy.current = false;
      setPendingPath("");
    }
  }, [showNotice]);

  const open = useCallback(async () => {
    if (busy.current || dialog.current) return;
    dialog.current = true;
    try {
      const path = await desktop().OpenFile(language);
      if (path) void load(path);
    } catch (err) {
      showNotice({ key: "openFailed", error: true, problem: problemOf(err) });
    } finally {
      dialog.current = false;
    }
  }, [language, load, showNotice]);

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
      }).catch(err => showNotice({ key: "openFailed", error: true, problem: problemOf(err) }));
    }
    return () => {
      offProgress?.();
      runtime?.OnFileDropOff();
      clearTimeout(noticeTimeout.current);
    };
  }, [load, showNotice]);

  useEffect(() => {
    const shortCut = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "o") {
        event.preventDefault();
        void open();
      }
    };
    window.addEventListener("keydown", shortCut);
    return () => window.removeEventListener("keydown", shortCut);
  }, [open]);

  const chosenSegment = report?.segments?.find(row => row.index === segmentIndex);
  const segment = view === "segments" ? chosenSegment : undefined;
  const segmentName = segment && (segment.initialization ? t("initialization") : t("segmentNumber", { number: segment.mediaSequence ?? segment.index }));
  const detail = segmentDetail?.index === segment?.index ? segmentDetail : undefined;
  useEffect(() => {
    setSegmentDetail(undefined);
    if (!segment || segment.error || segment.initialization || pendingPath) return;
    let current = true;
    void desktop().SegmentTimestamps(segment.index).then(timestamps => {
      if (current) setSegmentDetail({ index: segment.index, timestamps });
    }).catch(err => {
      if (current) setSegmentDetail({ index: segment.index, error: problemOf(err) });
    });
    return () => { current = false; };
  }, [segment, pendingPath]);

  const scope = useMemo(() => (report?.events ?? []).map((event, index) => ({ index, event }))
    .filter(({ event }) => !segment || event.source?.segment === segment.index), [report, segment]);
  const pidEntries = useMemo(() => scope.filter(({ event }) =>
    pid === null || event.pid === undefined || event.pid === pid), [scope, pid]);
  const levelCounts = useMemo(() => {
    const counts = { error: 0, warning: 0, notice: 0 };
    for (const { event } of pidEntries) {
      if (event.level === "error" || event.level === "warning" || event.level === "notice") counts[event.level]++;
    }
    return counts;
  }, [pidEntries]);
  const levelEntries = useMemo(() => levelFilter === "all"
    ? pidEntries
    : pidEntries.filter(({ event }) => event.level === levelFilter), [pidEntries, levelFilter]);
  const codeGroups = useMemo(() => {
    const groups = new Map<string, { code: string; sample: Diagnostic; count: number }>();
    for (const { event } of levelEntries) {
      const existing = groups.get(event.code);
      if (existing) existing.count++;
      else groups.set(event.code, { code: event.code, sample: event, count: 1 });
    }
    return [...groups.values()];
  }, [levelEntries]);
  const activeCodeFilter = codeFilter && codeGroups.some(group => group.code === codeFilter) ? codeFilter : null;
  const entries = useMemo(() => activeCodeFilter === null
    ? levelEntries
    : levelEntries.filter(({ event }) => event.code === activeCodeFilter), [levelEntries, activeCodeFilter]);

  const active = selected === null ? undefined : report?.events[selected];
  const activeDetail = active && selected !== null ? detailOf(active, analysis?.chineseEventDetails?.[selected]) : "";
  useEffect(() => {
    let current = true;
    setEvidence(undefined);
    setEvidenceError(undefined);
    setEvidenceLoading(false);
    const request = lookup ? (lookup.kind === "packet" ? desktop().InspectPacket(lookup.packetIndex) : desktop().InspectOffset(lookup.offset))
      : timestamp ? (segment ? desktop().InspectOffset(timestamp.point.offset) :
        desktop().InspectTimestamp(timestamp.pid, timestamp.index))
      : active?.offset !== undefined && selected !== null ? desktop().InspectEvent(selected) : null;
    if (request) {
      setEvidenceLoading(true);
      void request.then(data => {
        if (current) setEvidence(data);
      }).catch(err => {
        if (current) setEvidenceError(problemOf(err));
      }).finally(() => {
        if (current) setEvidenceLoading(false);
      });
    }
    return () => { current = false; };
  }, [report, selected, active, timestamp, segment, lookup]);

  const selectPID = (next: number | null) => {
    setPID(next);
    if (lookup) return;
    if (timestamp && (next === null || timestamp.pid === next)) return;
    setTimestamp(null);
    const matching = scope.filter(({ event }) =>
      (next === null || event.pid === undefined || event.pid === next) &&
      (levelFilter === "all" || event.level === levelFilter) &&
      (activeCodeFilter === null || event.code === activeCodeFilter));
    if (active && matching.some(entry => entry.index === selected)) return;
    setSelected(matching[0]?.index ?? null);
  };

  function selectLevel(next: LevelFilter) {
    setLevelFilter(next);
    setCodeFilter(null);
    if (timestamp || lookup) return;
    const matching = pidEntries.filter(({ event }) => next === "all" || event.level === next);
    if (active && matching.some(entry => entry.index === selected)) return;
    setSelected(matching[0]?.index ?? null);
  }

  function selectCode(next: string | null) {
    setCodeFilter(next);
    if (timestamp || lookup) return;
    const matching = levelEntries.filter(({ event }) => next === null || event.code === next);
    if (active && matching.some(entry => entry.index === selected)) return;
    setSelected(matching[0]?.index ?? null);
  }

  function selectEvent(index: number) {
    setTimestamp(null);
    setLookup(null);
    setSelected(index);
    if (view !== "segments" && report?.events[index]?.timestamp) setView("timestamps");
  }

  function selectTimestamp(point: TimestampSelection) {
    setSelected(null);
    setLookup(null);
    setTimestamp(point);
  }

  function inspectDirect(target: PacketLookup) {
    setSelected(null);
    setTimestamp(null);
    setLookup(target);
  }

  function selectView(next: View) {
    if (next === view) return;
    setView(next);
    setTimestamp(null);
    setLookup(null);
    setSelected(null);
  }

  function selectSegment(next: number | null) {
    setSegmentIndex(next);
    setTimestamp(null);
    setLookup(null);
    const entry = report?.events.findIndex(event => (next === null || event.source?.segment === next) &&
      (pid === null || event.pid === undefined || event.pid === pid) &&
      (levelFilter === "all" || event.level === levelFilter) &&
      (activeCodeFilter === null || event.code === activeCodeFilter)) ?? -1;
    setSelected(entry < 0 ? null : entry);
  }

  async function exportReport() {
    if (dialog.current || busy.current) return;
    dialog.current = true;
    setExporting(true);
    try {
      const path = await desktop().ExportJSON(language);
      if (path) showNotice({ key: "saved", values: { name: path.split(/[\\/]/).at(-1) ?? path } });
    } catch (err) {
      showNotice({ key: "exportFailed", error: true, problem: problemOf(err) });
    } finally {
      dialog.current = false;
      setExporting(false);
    }
  }

  async function copyEvidence() {
    if ((!active && !timestamp && !lookup) || !report) return;
    const heading = active ? titleOf(active) : timestamp ? t("pesTimestamp") : t("directPacketInspection");
    const parts = [report.file.name + " · " + heading];
    if (active) {
      parts.push(activeDetail);
      if (active.pid !== undefined) parts.push("PID " + pidText(active.pid));
      if (active.timeSeconds !== undefined) parts.push("PCR ~" + timecode(active.timeSeconds));
      if (active.packetIndex !== undefined) parts.push(t("packetNumber") + " #" + active.packetIndex);
      if (active.offset !== undefined) parts.push(t("byteOffset") + " " + hex(active.offset));
      if (active.expected !== undefined) parts.push(t("expected") + " " + active.expected);
      if (active.actual !== undefined) parts.push(t("actual") + " " + active.actual);
      if (active.timestamp) parts.push(t("previousDTS") + " " + active.timestamp.previousDts + " · DTS " + active.timestamp.dts);
    }
    if (timestamp) {
      const { point } = timestamp;
      parts.push("PID " + pidText(timestamp.pid), t("packetNumber") + " #" + point.packetIndex,
        t("byteOffset") + " " + hex(point.offset), "PTS " + point.pts);
      if (point.dts !== undefined) parts.push("DTS " + point.dts);
    }
    if (lookup && !active && !timestamp) {
      const selectedPacket = evidence?.evidence.selected;
      if (selectedPacket?.pid !== undefined) parts.push("PID " + pidText(selectedPacket.pid));
      if (selectedPacket?.packetIndex !== undefined) parts.push(t("packetNumber") + " #" + selectedPacket.packetIndex);
      else if (lookup.kind === "packet") parts.push(t("packetNumber") + " #" + lookup.packetIndex);
      if (selectedPacket !== undefined) parts.push(t("byteOffset") + " " + hex(selectedPacket.offset));
      else if (lookup.kind === "offset") parts.push(t("byteOffset") + " " + hex(lookup.offset));
    }
    const source = active?.source ?? timestamp?.point.source ?? evidence?.evidence.selected.source;
    if (source) parts.push(t("segmentNumber", { number: source.segment }) + " · " + source.name + " · " + hex(source.offset));
    if (evidence) parts.push(spacedHex(evidence.evidence.selected.bytesHex));
    try {
      await desktop().CopyText(parts.join("\n"));
      showNotice({ key: "evidenceCopied" });
    } catch (err) {
      showNotice({ key: "copyFailed", error: true, problem: problemOf(err) });
    }
  }

  const running = pendingPath !== "";
  const busyLabel = t(progress?.phase === "done" ? "preparingReport" : "scanningPackets");
  const fraction = progress?.sizeBytes ? Math.min(1, progress.readBytes / progress.sizeBytes) : undefined;
  const focusedOffset = active?.offset ?? (lookup ? (evidence?.evidence.selected.offset ?? (lookup.kind === "offset" ? lookup.offset : undefined)) : undefined);
  return (
    <div className="application">
      <header className="app-bar">
        <div className="app-brand"><span className="brand-icon"><Icon name="brand" size={23} /></span>
          <div><strong>TS Inspector</strong><small>{t("appSubtitle")}</small></div>
        </div>
        <div className="bar-actions">
          <select className="button language-select" aria-label={t("language")} value={choice}
            onChange={event => setChoice(event.currentTarget.value as LanguageChoice)}>
            <option value="auto">{t("followSystem")}</option>
            <option value="en" lang="en">English</option>
            <option value="zh-CN" lang="zh-CN">简体中文</option>
          </select>
          <button type="button" className="button" disabled={!report || running || exporting} onClick={() => void exportReport()}>
            <Icon name="export" size={16} />{t("exportJSON")}
          </button>
          <button type="button" className="button primary" disabled={running || exporting} onClick={() => void open()} title="Ctrl / Cmd + O">
            <Icon name="folder" size={17} />{t("openFile")}
          </button>
        </div>
      </header>
      <div className="app-body">
        <Sidebar report={report} pid={pid} onPID={selectPID} />
        <main className="workspace" aria-busy={running}>
          {running && <section className="scan-status" role="status" aria-live="polite">
            <div><strong>{busyLabel}</strong><span>{pendingPath.split(/[\\/]/).at(-1)}</span></div>
            <progress max={1} value={fraction} aria-label={busyLabel} />
            <button type="button" className="button small" onClick={() => void desktop().Cancel()}>{t("cancel")}</button>
          </section>}
          {!report && <div className="empty-workspace">
            <div className="empty-drop">
              <div className="empty-icon"><Icon name="brand" size={52} /></div>
              <h1>{t("openInput")}</h1>
              <p>{t("dropInput")}</p>
              <button type="button" className="button primary empty-action" onClick={() => void open()} disabled={running}>
                <Icon name="folder" size={18} />{t("chooseFile")}
              </button>
              <small>{t("supportedInput")}</small>
            </div>
          </div>}
          {report && <>
            <Summary report={report} />
            <div className="analysis-switch" role="group" aria-label={t("analysisViews")}>
              <button type="button" aria-pressed={view === "bitrate"} onClick={() => selectView("bitrate")}>{t("bitrateAndPackets")}</button>
              <button type="button" aria-pressed={view === "timestamps"} onClick={() => selectView("timestamps")}>PTS / DTS</button>
              {!!report.segments?.length && <button type="button" aria-pressed={view === "segments"} onClick={() => selectView("segments")}>{t("hlsSegments")}</button>}
            </div>
            {view === "bitrate" && <Timeline timeline={report.timeline} pid={pid} events={entries} selected={selected} onEvent={selectEvent} />}
            {view === "timestamps" && <TimestampTimeline timestamps={report.timestamps} segments={report.segments}
              size={report.file.sizeBytes} highlightedSegment={chosenSegment}
              pid={pid} selected={timestamp} onSelect={selectTimestamp} focusOffset={focusedOffset} />}
            {view === "segments" && report.segments && <Segments key={report.file.name} segments={report.segments}
              selected={segment} pid={pid} onSelect={selectSegment}
              selectedError={segment && language === "zh-CN" ? analysis?.chineseSegmentErrors?.[segment.index] : undefined} />}
            {segment && !segment.error && !segment.initialization && (detail?.timestamps
              ? <TimestampTimeline key={segment.index} timestamps={detail.timestamps} startOffset={segment.startOffset}
                size={segment.length} pid={pid} selected={timestamp} onSelect={selectTimestamp} focusOffset={focusedOffset} />
              : <div className="panel segment-load" role={detail?.error ? "alert" : "status"}>
                {detail?.error ? t("segmentReadFailed", { detail: problemText(detail.error, language) }) : t("segmentLoading")}
              </div>)}
            <div className="investigation">
              <EventList key={[report.file.name, pid, segment?.index, levelFilter, activeCodeFilter].join(":")}
                entries={entries} unscopedCount={pidEntries.length}
                levelFilter={levelFilter} levelCounts={levelCounts} onLevel={selectLevel}
                codeFilter={activeCodeFilter} codeGroups={codeGroups} onCode={selectCode}
                total={segment ? segment.eventCount ?? scope.length : report.eventCount} stored={scope.length}
                selected={selected} onSelect={selectEvent} pid={pid} segmentName={segmentName} />
              <EvidencePanel hasReport={Boolean(report)}
                event={active} eventDetail={activeDetail} timestamp={timestamp} lookup={lookup}
                evidence={evidence} loading={evidenceLoading}
                error={evidenceError ? t("evidenceReadFailed", { detail: problemText(evidenceError, language) }) : ""}
                onLookup={inspectDirect} onCopy={() => void copyEvidence()} />
            </div>
          </>}
          {notice && <div className="notice" data-error={notice.error} role={notice.error ? "alert" : "status"}>
            <Icon name={notice.error ? "crosshair" : "check"} size={16} />
            <span>{t(notice.key, notice.problem ? { detail: problemText(notice.problem, language) } : notice.values)}</span>
            <button className="icon-button" aria-label={t("closeNotice")} onClick={() => setNotice(null)}><Icon name="x" size={15} /></button>
          </div>}
        </main>
      </div>
    </div>
  );
}

function EventList({ entries, unscopedCount, levelFilter, levelCounts, onLevel, codeFilter, codeGroups, onCode, total, stored, selected, onSelect, pid, segmentName }: {
  entries: EventEntry[];
  unscopedCount: number;
  levelFilter: LevelFilter;
  levelCounts: Record<Exclude<LevelFilter, "all">, number>;
  onLevel: (next: LevelFilter) => void;
  codeFilter: string | null;
  codeGroups: Array<{ code: string; sample: Diagnostic; count: number }>;
  onCode: (next: string | null) => void;
  total: number;
  stored: number;
  selected: number | null;
  onSelect: (index: number) => void;
  pid: number | null;
  segmentName?: string;
}) {
  const { t, count, titleOf, severity } = useFormat();
  const [page, setPage] = useState(0);
  const selectedPosition = entries.findIndex(entry => entry.index === selected);
  const maxPage = Math.max(0, Math.ceil(entries.length / pageSize) - 1);
  const currentPage = Math.min(page, maxPage);
  useEffect(() => {
    if (selectedPosition >= 0) setPage(Math.floor(selectedPosition / pageSize));
  }, [selectedPosition]);
  const visible = entries.slice(currentPage * pageSize, (currentPage + 1) * pageSize);
  const presentLevels = severityLevels.filter(level => levelCounts[level] > 0);
  const filtered = levelFilter !== "all" || codeFilter !== null;
  const showLevels = presentLevels.length > 1 || levelFilter !== "all";
  const showCodes = codeGroups.length > 1 || codeFilter !== null;
  const badgeCount = pid === null && !filtered ? total : entries.length;
  return (
    <section className="panel events-panel" aria-labelledby="events-title">
      <div className="panel-heading">
        <div><h2 id="events-title">{t("events")}</h2>
          <p>{segmentName && segmentName + " · "}{pid === null ? t("allObservedPIDs") : "PID " + pidText(pid)}</p></div>
        <span className="event-count mono">{count(badgeCount)}</span>
      </div>
      {total > stored && <div className="event-limit">{t("limitedEvents", { count: count(stored) })}</div>}
      {(showLevels || showCodes) && <div className="event-filters">
        {showLevels && <div className="segmented" role="group" aria-label={t("filterBySeverity")}>
          <button type="button" aria-pressed={levelFilter === "all"} onClick={() => onLevel("all")}>
            {t("allLevels")} <span className="mono">{count(unscopedCount)}</span>
          </button>
          {presentLevels.map(level => <button key={level} type="button" aria-pressed={levelFilter === level} onClick={() => onLevel(level)}>
            <span className="event-dot" data-level={level} />{severity(level)} <span className="mono">{count(levelCounts[level])}</span>
          </button>)}
        </div>}
        {showCodes && <div className="event-chips" role="group" aria-label={t("filterByType")}>
          <button type="button" className="event-chip" aria-pressed={codeFilter === null} onClick={() => onCode(null)}>
            {t("allLevels")}
          </button>
          {codeGroups.map(group => <button key={group.code} type="button" className="event-chip"
            aria-pressed={codeFilter === group.code}
            onClick={() => onCode(codeFilter === group.code ? null : group.code)}>
            <span className="event-dot" data-level={group.sample.level} />
            <span>{titleOf(group.sample)}</span>
            <span className="mono">{count(group.count)}</span>
          </button>)}
        </div>}
      </div>}
      {visible.length > 0 ? <>
        <div className="event-columns" aria-hidden="true"><span>{t("location")}</span><span>{t("event")}</span><span>PID</span></div>
        <div className="event-list" aria-label={t("locatableEvents")}>
          {visible.map(({ index, event }) => {
            const location = event.timeSeconds !== undefined ? timecode(event.timeSeconds)
              : event.offset !== undefined ? hex(event.offset) : event.source ? t("segmentNumber", { number: event.source.segment }) : t("wholeFile");
            return <button type="button" key={index} className="event-row" aria-pressed={index === selected} onClick={() => onSelect(index)}>
              <span className="mono event-position">{location}</span>
              <span className="event-name"><span className="event-dot" data-level={event.level} />{titleOf(event)}</span>
              <span className="mono event-pid">{event.pid === undefined ? "—" : pidText(event.pid)}</span>
            </button>;
          })}
        </div>
        {maxPage > 0 && <div className="event-pages">
          <span>{count(currentPage * pageSize + 1)}–{count(currentPage * pageSize + visible.length)} / {count(entries.length)}</span>
          {maxPage > 1 && <button className="icon-button" type="button" disabled={currentPage === 0} aria-label={t("firstPage")} onClick={() => setPage(0)}><Icon name="first" size={16} /></button>}
          <button className="icon-button" type="button" disabled={currentPage === 0} aria-label={t("previousPage")} onClick={() => setPage(currentPage - 1)}><Icon name="back" size={16} /></button>
          <button className="icon-button" type="button" disabled={currentPage >= maxPage} aria-label={t("nextPage")} onClick={() => setPage(currentPage + 1)}><Icon name="chevron" size={16} /></button>
          {maxPage > 1 && <button className="icon-button" type="button" disabled={currentPage >= maxPage} aria-label={t("lastPage")} onClick={() => setPage(maxPage)}><Icon name="last" size={16} /></button>}
        </div>}
      </> : <div className="panel-placeholder">
        <Icon name="check" size={22} />
        <span>{t(filtered && unscopedCount > 0 ? "noMatchingEvents" : total > stored ? "noStoredEvents" : "noEvents")}</span>
        {filtered && unscopedCount > 0 && <button type="button" className="button small ghost" onClick={() => onLevel("all")}>{t("resetFilters")}</button>}
      </div>}
    </section>
  );
}
