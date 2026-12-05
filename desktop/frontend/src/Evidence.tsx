import { useState } from "react";
import type { Diagnostic, Evidence as EvidenceData, PacketView } from "./model";
import { count, detailOf, hex, pidText, severity, signedMilliseconds, spacedHex, titleOf } from "./format";
import { Icon } from "./Icon";
import type { TimestampSelection } from "./TimestampTimeline";

interface Props {
  event?: Diagnostic;
  timestamp?: TimestampSelection | null;
  evidence?: EvidenceData;
  loading: boolean;
  error: string;
  onCopy: () => void;
}

type Position = keyof EvidenceData;
const positions: Record<Position, string> = { previous: "前一包", selected: "当前字节", next: "后一包" };

export function EvidencePanel({ event, timestamp, evidence, loading, error, onCopy }: Props) {
  const [position, setPosition] = useState<Position>("selected");
  const packet = evidence?.[position] ?? evidence?.selected;
  const point = timestamp?.point;
  const source = event?.source ?? point?.source;
  return (
    <section className="panel evidence-panel" aria-labelledby="evidence-title">
      <div className="panel-heading evidence-heading">
        <div><h2 id="evidence-title">包证据</h2>
          <p>{event ? titleOf(event) : point ? "PES 时间戳 · 区间 " + point.epoch : "从时间线或事件列表选择一项"}</p></div>
        {(event || point) && <button type="button" className="button small ghost" onClick={onCopy}><Icon name="copy" size={15} />复制证据</button>}
      </div>
      {event || point ? <>
        <div className="evidence-info">
          {event && <p><span className="event-dot" data-level={event.level} aria-label={severity(event.level)} />{detailOf(event)}</p>}
          {timestamp && point && <dl className="evidence-facts">
            <Fact label="PID" value={pidText(timestamp.pid)} />
            <Fact label="包号" value={"#" + count(point.packetIndex)} />
            <Fact label={source ? "聚合字节偏移" : "字节偏移"} value={hex(point.offset)} />
            <Fact label="PTS" value={count(point.pts) + " ticks"} />
            <Fact label="DTS" value={point.dts === undefined ? "未显式记录" : count(point.dts) + " ticks"} />
            <Fact label="相对 PTS" value={signedMilliseconds(point.relativePts)} />
            {point.relativeDts !== undefined && <Fact label="相对 DTS" value={signedMilliseconds(point.relativeDts)} />}
            {point.dtsDelta !== undefined && <Fact label="DTS 差" value={signedMilliseconds(point.dtsDelta)} />}
          </dl>}
          {event && (
          <dl className="evidence-facts">
            {event.pid !== undefined && <Fact label="PID" value={pidText(event.pid)} />}
            {event.packetIndex !== undefined && <Fact label="包号" value={"#" + count(event.packetIndex)} />}
            {event.offset !== undefined && <Fact label={source ? "聚合字节偏移" : "字节偏移"} value={hex(event.offset)} />}
            {event.expected !== undefined && <Fact label="预期" value={event.expected} />}
            {event.actual !== undefined && <Fact label="实际" value={event.actual} />}
            {event.byteCount !== undefined && <Fact label="范围" value={count(event.byteCount) + " B"} />}
            {event.headerHex && <Fact label="包起始字节" value={spacedHex(event.headerHex)} />}
            {event.timestamp && <>
              <Fact label="前一 DTS" value={count(event.timestamp.previousDts)} />
              <Fact label="当前 DTS" value={count(event.timestamp.dts)} />
              <Fact label="前一偏移" value={hex(event.timestamp.previousOffset)} />
            </>}
          </dl>
          )}
          {source && <div className="evidence-source mono" title={source.name}>切片 #{source.segment} · {source.name} · {hex(source.offset)}</div>}
        </div>
        {loading && <p className="subtle evidence-message">正在读取文件字节…</p>}
        {error && <p className="inline-error evidence-message" role="alert">{error}</p>}
        {packet && <>
          <div className="packet-toolbar">
            <div className="segmented" role="group" aria-label="选择相邻的包">
              {(["previous", "selected", "next"] as const).map(key =>
                <button key={key} type="button" disabled={!evidence?.[key]} aria-pressed={position === key}
                  onClick={() => setPosition(key)}>{positions[key]}</button>)}
            </div>
            <span className="mono subtle">{hex(packet.source?.offset ?? packet.offset)} · {packet.bytesHex.length / 2} B</span>
          </div>
          <PacketHex packet={packet} />
        </>}
      </> : <div className="panel-placeholder"><Icon name="crosshair" size={24} /><span>事件的原始字节会显示在这里</span></div>}
    </section>
  );
}

function Fact({ label, value }: { label: string; value: string }) {
  return <div><dt>{label}</dt><dd className="mono">{value}</dd></div>;
}

function PacketHex({ packet }: { packet: PacketView }) {
  const bytes = packet.bytesHex.match(/.{2}/g) ?? [];
  const rows = Array.from({ length: Math.ceil(bytes.length / 16) }, (_, index) => bytes.slice(index * 16, index * 16 + 16));
  return (
    <div className="packet-block">
      {packet.pid !== undefined && <div className="packet-fields mono">
        <span>PID {pidText(packet.pid)}</span><span>CC {packet.cc}</span><span>TEI {Number(packet.tei)}</span>
        <span>PUSI {Number(packet.payloadStart)}</span>
        <span>AFC {Number(packet.adaptation) * 2 + Number(packet.payload)}</span>
        {packet.discontinuity && <span>discontinuity 1</span>}
        {packet.scrambling !== 0 && <span>scrambling {packet.scrambling}</span>}
        {packet.pcrTicks !== undefined && <span>PCR {count(packet.pcrTicks)} ticks</span>}
      </div>}
      {packet.headerProblem && <p className="inline-error">{packet.headerProblem}</p>}
      <div className="hex-scroll" aria-label="文件十六进制字节">
        <table className="hex-table mono"><tbody>
          {rows.map((row, index) => <tr key={index}>
            <th scope="row">{((packet.source?.offset ?? packet.offset) + index * 16).toString(16).toUpperCase().padStart(8, "0")}</th>
            {Array.from({ length: 16 }, (_, column) => <td key={column} className={
              (index === 0 && column < 4 && packet.pid !== undefined ? "field-byte " : "") +
              (column === 8 ? "byte-gap" : "")
            }>{row[column] ?? "  "}</td>)}
          </tr>)}
        </tbody></table>
      </div>
    </div>
  );
}
