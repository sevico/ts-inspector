import { useEffect, useMemo, useRef, useState } from "react";
import { count, fileSize, pidText, timecode, titleOf } from "./format";
import type { EventEntry, TimeBin, Timeline as TimelineData } from "./model";
import { Icon } from "./Icon";

interface Props {
  timeline: TimelineData;
  pid: number | null;
  events: EventEntry[];
  selected: number | null;
  onEvent: (index: number) => void;
}

interface Point {
  from: number;
  to: number;
  value: number;
}

const clamp = (value: number, min: number, max: number) => Math.min(Math.max(value, min), max);

function binPoint(bin: TimeBin, pid: number | null, timeAxis: boolean): Point {
  const packets = pid === null ? bin.packets : bin.byPid[String(pid)] ?? 0;
  if (timeAxis && bin.startTime !== undefined && bin.endTime !== undefined) {
    const seconds = bin.endTime - bin.startTime;
    return { from: bin.startTime, to: bin.endTime, value: seconds > 0 ? packets * 188 * 8 / seconds / 1e6 : 0 };
  }
  return { from: bin.startByte, to: bin.endByte, value: packets };
}

function tickStep(peak: number, packets: boolean) {
  if (peak <= 0) return packets ? 1 : 0.25;
  const target = peak / 4;
  const power = 10 ** Math.floor(Math.log10(target));
  const step = ( [1, 2, 2.5, 5, 10].find(value => value * power >= target) ?? 10 ) * power;
  return packets ? Math.max(1, Math.ceil(step)) : step;
}

function axisLabel(value: number, timeAxis: boolean) {
  return timeAxis ? Number(value.toFixed(2)) + " s" : fileSize(Math.round(value));
}

export function Timeline({ timeline, pid, events, selected, onEvent }: Props) {
  const [width, setWidth] = useState(700);
  const [hover, setHover] = useState<Point | null>(null);
  const plot = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const element = plot.current;
    if (!element) return;
    const observer = new ResizeObserver(([entry]) => setWidth(Math.round(entry.contentRect.width)));
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  const timeAxis = timeline.axis === "time";
  useEffect(() => setHover(null), [timeline, pid]);
  const points = useMemo(() => timeline.bins.map(bin => binPoint(bin, pid, timeAxis)), [timeline, pid, timeAxis]);
  const left = 50;
  const right = Math.max(left + 10, width - 37);
  const top = 13;
  const bottom = 151;
  const height = 182;
  const maxX = points.at(-1)?.to || 1;
  const peak = Math.max(0, ...points.map(point => point.value));
  const step = tickStep(peak, !timeAxis);
  const tickCount = Math.max(2, Math.ceil(peak / step));
  const maxY = step * tickCount;
  const x = (value: number) => left + (value / maxX) * (right - left);
  const y = (value: number) => bottom - (value / maxY) * (bottom - top);
  const xTickCount = width >= 680 ? 6 : width >= 450 ? 4 : 3;
  const series = points.map((point, index) =>
    (index ? " V " + y(point.value) : "M " + x(point.from) + " " + y(point.value)) + " H " + x(point.to)
  ).join("");
  const xOfEvent = (entry: EventEntry) => timeAxis ? entry.event.timeSeconds : entry.event.offset;
  const active = events.find(entry => entry.index === selected);
  const activeValue = active ? xOfEvent(active) : undefined;
  const displayed = new Map<number, EventEntry>();
  if (active && activeValue !== undefined) displayed.set(Math.round(x(activeValue) / 18), active);
  for (const entry of events) {
    const value = xOfEvent(entry);
    if (value !== undefined) {
      const slot = Math.round(x(value) / 18);
      if (!displayed.has(slot)) displayed.set(slot, entry);
    }
  }

  const fallback = timeline.fallbackReason === "pcr_discontinuity" ? "PCR 不连续 · 文件偏移" : "文件偏移";
  return (
    <section className="panel timeline-panel" aria-labelledby="timeline-title">
      <div className="panel-heading timeline-heading">
        <div>
          <h2 id="timeline-title">{timeAxis ? "TS 包码率" : "TS 包分布"}</h2>
          <p>{timeAxis ? "Mb/s · PCR 相对时间估算" : "包数 / 窗口 · " + fallback}</p>
        </div>
        <span className="series-tag"><span />{pid === null ? "全部 PID" : pidText(pid)}</span>
      </div>
      <div ref={plot} className="plot"
        onPointerMove={event => {
          const cursor = event.clientX - event.currentTarget.getBoundingClientRect().left;
          const value = clamp((cursor - left) / (right - left), 0, 1) * maxX;
          setHover(points.find(point => value >= point.from && value < point.to) ?? points.at(-1) ?? null);
        }}
        onPointerLeave={() => setHover(null)}>
        <svg className="plot-svg" height={height} viewBox={"0 0 " + width + " " + height} role="img"
          aria-label={timeAxis ? "按 PCR 估算时间绘制的 TS 码率图" : "按文件偏移绘制的 TS 包数图"}>
          {Array.from({ length: tickCount + 1 }, (_, i) => {
            const value = step * i;
            return <g key={i}><line className="chart-grid" x1={left} y1={y(value)} x2={right} y2={y(value)} />
              <text className="chart-label" x={left - 10} y={y(value) + 4} textAnchor="end">
                {timeAxis ? Number(value.toPrecision(4)) : count(value)}
              </text></g>;
          })}
          {Array.from({ length: xTickCount + 1 }, (_, i) => {
            const value = i * maxX / xTickCount;
            return <g key={i}><line className="chart-grid chart-grid-vertical" x1={x(value)} y1={top} x2={x(value)} y2={bottom} />
              <text className="chart-label" x={x(value)} y={bottom + 23} textAnchor="middle">{axisLabel(value, timeAxis)}</text></g>;
          })}
          {points.length > 0 && <>
            <path className="chart-fill" d={series + " V " + bottom + " H " + left + " Z"} />
            <path className="chart-line" d={series} />
          </>}
          {hover && <line className="chart-crosshair" x1={x(hover.from)} x2={x(hover.from)} y1={top} y2={bottom} />}
          {activeValue !== undefined && <line className="chart-selected" x1={x(activeValue)} x2={x(activeValue)} y1={top} y2={bottom} />}
        </svg>
        {[...displayed.values()].map(entry => {
          const value = xOfEvent(entry) ?? 0;
          const point = points.find(row => value >= row.from && value < row.to) ?? points.at(-1);
          return <button key={entry.index} type="button" className="chart-pin"
            data-level={entry.event.level} aria-pressed={selected === entry.index}
            style={{ left: x(value), top: point ? clamp(y(point.value), top + 3, bottom - 3) : bottom }}
            title={titleOf(entry.event)} aria-label={titleOf(entry.event) + " " + axisLabel(value, timeAxis)}
            onClick={() => onEvent(entry.index)}><span /></button>;
        })}
        {hover && <div className="plot-tooltip mono" style={{ left: clamp(x(hover.from) + 12, 6, width - 156) }}>
          <span>{timeAxis ? timecode(hover.from) : fileSize(hover.from)}</span>
          <strong>{timeAxis ? hover.value.toFixed(3) + " Mb/s" : count(hover.value) + " 包"}</strong>
        </div>}
      </div>
      <div className="chart-foot">
        <Icon name="crosshair" size={14} />
        <span>{timeAxis ? "按文件窗口统计 TS 包字节，包含封装开销" : "切换 PID 可查看该流在文件中的分布"}</span>
        {timeline.pcrPid !== undefined && timeAxis && <span className="mono chart-clock">PCR {pidText(timeline.pcrPid)}</span>}
      </div>
    </section>
  );
}
