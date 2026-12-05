import { useEffect, useMemo, useRef, useState } from "react";
import { hex, pidText, signedMilliseconds, useFormat } from "./format";
import { Icon } from "./Icon";
import type { SegmentInfo, TimestampPoint, TimestampReport, TimestampTrack } from "./model";

export interface TimestampSelection {
  pid: number;
  index: number;
  point: TimestampPoint;
}

interface Props {
  timestamps: TimestampReport;
  segments?: SegmentInfo[];
  size: number;
  startOffset?: number;
  highlightedSegment?: SegmentInfo;
  pid: number | null;
  selected: TimestampSelection | null;
  onSelect: (selection: TimestampSelection) => void;
  focusOffset?: number;
}

const plotHeight = 94;
const plotTop = 13;
const plotBottom = 81;
const xLeft = 49;

function nearestPoint(points: TimestampPoint[], offset: number) {
  let low = 0;
  let high = points.length;
  while (low < high) {
    const middle = Math.floor((low + high) / 2);
    if (points[middle].offset < offset) low = middle + 1;
    else high = middle;
  }
  const right = Math.min(low, points.length - 1);
  if (right === 0) return right;
  return offset - points[right - 1].offset <= points[right].offset - offset ? right - 1 : right;
}

export function TimestampTimeline({ timestamps, segments, size, startOffset, highlightedSegment, pid, selected, onSelect, focusOffset }: Props) {
  const { t, fileSize } = useFormat();
  const surface = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(720);
  useEffect(() => {
    if (!surface.current) return;
    const observer = new ResizeObserver(([entry]) => setWidth(Math.round(entry.contentRect.width)));
    observer.observe(surface.current);
    return () => observer.disconnect();
  }, []);
  const tracks = useMemo(() => timestamps.tracks.filter(track => pid === null || track.pid === pid), [timestamps, pid]);
  const pairs = timestamps.avOffsets.filter(row => pid === null || row.videoPid === pid || row.audioPid === pid);
  const scaleRight = Math.max(xLeft + 20, width - 33);
  const start = startOffset ?? 0;
  const x = (offset: number) => xLeft + (scaleRight - xLeft) * (offset - start) / Math.max(1, size);
  const values = tracks.flatMap(track => track.points.flatMap(point =>
    point.relativeDts === undefined ? [point.relativePts] : [point.relativePts, point.relativeDts]));
  const lowest = values.reduce((minimum, value) => Math.min(minimum, value), 0);
  const highest = values.reduce((maximum, value) => Math.max(maximum, value), 0);
  const interval = Math.max(0.1, (highest - lowest) / (4 * timestamps.clockHz));
  const magnitude = 10 ** Math.floor(Math.log10(interval));
  const step = ([1, 2, 2.5, 5, 10].find(value => value * magnitude >= interval) ?? 10) * magnitude * timestamps.clockHz;
  const floor = lowest < 0 && lowest > -step / 3 ? lowest - step * 0.03 : Math.floor(lowest / step) * step;
  const ceiling = Math.max(step, Math.ceil(highest / step) * step);
  const y = (ticks: number) => plotBottom - (ticks - floor) * (plotBottom - plotTop) / (ceiling - floor);
  const firstTick = Math.ceil(floor / step);
  const lastTick = Math.round(ceiling / step);
  const yTicks = Array.from({ length: lastTick - firstTick + 1 }, (_, index) => (firstTick + index) * step);
  const divisions = width > 650 ? 5 : 3;
  const xTicks = Array.from({ length: divisions + 1 }, (_, i) => start + Math.round(i * size / divisions));

  const marks = new Map<number, { offset: number; break: boolean; label: string }>();
  const mark = (offset: number, isBreak: boolean, label: string) => {
    if (offset <= start || offset >= start + size) return;
    const column = Math.round(x(offset));
    if (isBreak || !marks.has(column)) marks.set(column, { offset, break: isBreak, label });
  };
  for (const segment of segments ?? []) {
    if (!segment.initialization && !segment.error) mark(segment.startOffset, Boolean(segment.discontinuity), segment.name);
  }
  for (const epoch of timestamps.epochs) {
    if (epoch.reason !== "initial") mark(epoch.startOffset, true, t(epoch.reason === "suspected_reset" ? "suspectedReset" : "clockDiscontinuity"));
  }
  const positions = [...marks.values()];
  const highlight = highlightedSegment && !highlightedSegment.error && highlightedSegment.length > 0
    ? { x: x(highlightedSegment.startOffset), width: x(highlightedSegment.startOffset + highlightedSegment.length) - x(highlightedSegment.startOffset) }
    : undefined;
  const focused = selected?.point.offset ?? focusOffset;
  const selectedOffset = focused !== undefined && focused >= start && focused < start + size ? focused : undefined;

  return (
    <section className="panel timestamp-panel" aria-labelledby="timestamp-title">
      <div className="panel-heading timestamp-heading">
        <div>
          <h2 id="timestamp-title">{t(startOffset === undefined ? "ptsDtsTimestamps" : "segmentPtsDts")}</h2>
          <p>{t(startOffset === undefined ? "timestampAxes" : "segmentTimestampAxes")}</p>
        </div>
        <div className="timestamp-legend" aria-label={t("trackLegend")}>
          <span><i className="timestamp-legend-pts" />PTS</span>
          <span><i className="timestamp-legend-dts" />DTS</span>
          {positions.some(mark => mark.break) && <span><i className="timestamp-legend-break" />{t("clockBreak")}</span>}
        </div>
      </div>
      <div ref={surface} className="timestamp-surface">
        {tracks.length ? <>
          {tracks.map(track => <TrackChart key={track.pid} track={track} width={width} size={size} start={start} x={x} y={y}
            scaleRight={scaleRight} yTicks={yTicks} xTicks={xTicks} positions={positions} highlight={highlight}
            clockHz={timestamps.clockHz} selected={selected} selectedOffset={selectedOffset} onSelect={onSelect} />)}
          <svg className="timestamp-axis" viewBox={"0 0 " + width + " 20"} height={20} aria-hidden="true">
            {xTicks.map(offset => <text key={offset} className="chart-label" x={x(offset)} y="14" textAnchor="middle">
              {fileSize(offset - start)}
            </text>)}
          </svg>
        </> : <div className="panel-placeholder"><Icon name="crosshair" size={22} />{t("noTimestamps")}</div>}
      </div>
      {pairs.length > 0 && <div className="timestamp-pairs">
        <div className="timestamp-pair-heading">
          <h3>{t("avStartOffset")}</h3><span>{t("avStartOffsetHelp")}</span>
        </div>
        <div className="timestamp-pair-list">
          {pairs.map(row => <div key={[row.epoch, row.audioPid, row.videoPid].join(":")} className="timestamp-pair">
            <span>{t("interval", { number: row.epoch })} · <span className="mono">{pidText(row.audioPid)} − {pidText(row.videoPid)}</span></span>
            <strong className="mono">{signedMilliseconds(row.deltaTicks, timestamps.clockHz)}</strong>
          </div>)}
        </div>
      </div>}
    </section>
  );
}

type Mark = { offset: number; break: boolean; label: string };

function TrackChart({ track, width, size, start, x, y, scaleRight, yTicks, xTicks, positions, highlight, clockHz, selected, selectedOffset, onSelect }: {
  track: TimestampTrack;
  width: number;
  size: number;
  start: number;
  x: (offset: number) => number;
  y: (ticks: number) => number;
  scaleRight: number;
  yTicks: number[];
  xTicks: number[];
  positions: Mark[];
  highlight?: { x: number; width: number };
  clockHz: number;
  selected: TimestampSelection | null;
  selectedOffset?: number;
  onSelect: (selection: TimestampSelection) => void;
}) {
  const { t, count, kindName } = useFormat();
  const [hovered, setHovered] = useState<number | null>(null);
  const current = selected?.pid === track.pid ? selected.index : null;

  const path = (field: "relativePts" | "relativeDts") => {
    let previousEpoch = -1;
    return track.points.map(point => {
      const value = point[field];
      if (value === undefined) {
        previousEpoch = -1;
        return "";
      }
      const command = previousEpoch === point.epoch ? " L " : " M ";
      previousEpoch = point.epoch;
      return command + x(point.offset).toFixed(2) + " " + y(value).toFixed(2);
    }).join("");
  };
  const choose = (index: number) => onSelect({ pid: track.pid, index, point: track.points[index] });
  const pointForPointer = (clientX: number, element: HTMLButtonElement) => {
    const coordinate = clientX - element.getBoundingClientRect().left;
    const percentage = Math.min(1, Math.max(0, (coordinate - xLeft) / Math.max(1, scaleRight - xLeft)));
    return nearestPoint(track.points, start + percentage * size);
  };
  const hoverPoint = hovered === null ? undefined : track.points[hovered];
  return (
    <div className="timestamp-track">
      <div className="timestamp-track-title">
        <strong><Icon name={track.kind === "video" ? "film" : track.kind === "audio" ? "audio" : "layers"} size={15} />
          {kindName(track.kind)} <span className="mono">{pidText(track.pid)}</span></strong>
        <span className="subtle mono">
          {count(track.ptsCount)} PTS · {count(track.dtsCount)} DTS
          {track.points.length < track.ptsCount && t("plottedSamples", { count: count(track.points.length) })}
        </span>
      </div>
      <button className="timestamp-plot" type="button" aria-label={t("selectTimestamp", { kind: kindName(track.kind), pid: pidText(track.pid) })}
        onPointerMove={event => setHovered(pointForPointer(event.clientX, event.currentTarget))}
        onPointerLeave={() => setHovered(null)}
        onClick={event => choose(event.detail > 0 ? pointForPointer(event.clientX, event.currentTarget) : current ?? 0)}
        onKeyDown={event => {
          if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
          event.preventDefault();
          const index = event.key === "Home" ? 0 : event.key === "End" ? track.points.length - 1 :
            Math.min(track.points.length - 1, Math.max(0, (current ?? (event.key === "ArrowRight" ? -1 : 1)) +
              (event.key === "ArrowRight" ? 1 : -1)));
          choose(index);
        }}>
        <svg className="timestamp-svg" height={plotHeight} viewBox={"0 0 " + width + " " + plotHeight} aria-hidden="true">
          {highlight && <rect className="timestamp-highlight" x={highlight.x} y={plotTop}
            width={Math.max(1, highlight.width)} height={plotBottom - plotTop} />}
          {yTicks.map(ticks => <g key={ticks}>
            <line className="chart-grid" x1={xLeft} x2={scaleRight} y1={y(ticks)} y2={y(ticks)} />
            <text className="chart-label" x={xLeft - 8} y={y(ticks) + 4} textAnchor="end">
              {Number((ticks / clockHz).toFixed(2))} s
            </text>
          </g>)}
          {xTicks.map(offset => <line key={offset} className="chart-grid chart-grid-vertical"
            x1={x(offset)} x2={x(offset)} y1={plotTop} y2={plotBottom} />)}
          {positions.map(mark => <line key={mark.offset} className={mark.break ? "timestamp-break" : "timestamp-segment"}
            x1={x(mark.offset)} x2={x(mark.offset)} y1={plotTop} y2={plotBottom}><title>{mark.label}</title></line>)}
          <path className="timestamp-pts" d={path("relativePts")} />
          <path className="timestamp-dts" d={path("relativeDts")} />
          {track.points.map((point, index) => {
            const before = track.points[index - 1];
            const after = track.points[index + 1];
            const isolated = before?.epoch !== point.epoch && after?.epoch !== point.epoch;
            const isolatedDTS = (before?.epoch !== point.epoch || before.relativeDts === undefined) &&
              (after?.epoch !== point.epoch || after.relativeDts === undefined);
            if (!isolated && (!isolatedDTS || point.relativeDts === undefined)) return null;
            return <g key={point.offset}>
              {isolated && <circle className="timestamp-dot" cx={x(point.offset)} cy={y(point.relativePts)} r="2.5" />}
              {isolatedDTS && point.relativeDts !== undefined &&
                <circle className="timestamp-dts-dot" cx={x(point.offset)} cy={y(point.relativeDts)} r="2.3" />}
            </g>;
          })}
          {selectedOffset !== undefined && <line className="chart-selected"
            x1={x(selectedOffset)} x2={x(selectedOffset)} y1={plotTop} y2={plotBottom} />}
          {current !== null && <circle className="timestamp-dot" cx={x(track.points[current].offset)}
            cy={y(track.points[current].relativePts)} r="4" />}
          {hoverPoint && <line className="chart-crosshair"
            x1={x(hoverPoint.offset)} x2={x(hoverPoint.offset)} y1={plotTop} y2={plotBottom} />}
        </svg>
        {hoverPoint && <span className="timestamp-tooltip mono" style={{ left: Math.min(Math.max(3, x(hoverPoint.offset) + 13), Math.max(3, width - 163)) }}>
          {hex(hoverPoint.offset)} · PTS {count(hoverPoint.pts)}
        </span>}
      </button>
    </div>
  );
}
