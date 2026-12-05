import { useState } from "react";
import type { Diagnostic, EvidenceView, PacketView } from "./model";
import { hex, pidText, signedMilliseconds, spacedHex, useFormat } from "./format";
import { Icon } from "./Icon";
import type { TimestampSelection } from "./TimestampTimeline";

interface Props {
  event?: Diagnostic;
  eventDetail: string;
  timestamp?: TimestampSelection | null;
  evidence?: EvidenceView;
  loading: boolean;
  error: string;
  onCopy: () => void;
}

const positions = { previous: "previousPacket", selected: "selectedBytes", next: "nextPacket" } as const;
type Position = keyof typeof positions;

export function EvidencePanel({ event, eventDetail, timestamp, evidence, loading, error, onCopy }: Props) {
  const { t, count, titleOf, severity, language } = useFormat();
  const [position, setPosition] = useState<Position>("selected");
  const packets = evidence?.evidence;
  const activePosition = packets?.[position] ? position : "selected";
  const packet = packets?.[activePosition];
  const chineseProblem = language === "zh-CN" ? evidence?.chineseHeaderProblems?.[activePosition] : undefined;
  const point = timestamp?.point;
  const source = event?.source ?? point?.source;
  return (
    <section className="panel evidence-panel" aria-labelledby="evidence-title">
      <div className="panel-heading evidence-heading">
        <div><h2 id="evidence-title">{t("packetEvidence")}</h2>
          <p>{event ? titleOf(event) : point ? t("pesTimestampInterval", { interval: point.epoch }) : t("chooseEvidence")}</p></div>
        {(event || point) && <button type="button" className="button small ghost" onClick={onCopy}><Icon name="copy" size={15} />{t("copyEvidence")}</button>}
      </div>
      {event || point ? <>
        <div className="evidence-info">
          {event && <p><span className="event-dot" data-level={event.level} aria-label={severity(event.level)} />{eventDetail}</p>}
          {timestamp && point && <dl className="evidence-facts">
            <Fact label="PID" value={pidText(timestamp.pid)} />
            <Fact label={t("packetNumber")} value={"#" + count(point.packetIndex)} />
            <Fact label={t(source ? "aggregateOffset" : "byteOffset")} value={hex(point.offset)} />
            <Fact label="PTS" value={count(point.pts) + " ticks"} />
            <Fact label="DTS" value={point.dts === undefined ? t("missingDTS") : count(point.dts) + " ticks"} />
            <Fact label={t("relativePTS")} value={signedMilliseconds(point.relativePts)} />
            {point.relativeDts !== undefined && <Fact label={t("relativeDTS")} value={signedMilliseconds(point.relativeDts)} />}
            {point.dtsDelta !== undefined && <Fact label={t("dtsDelta")} value={signedMilliseconds(point.dtsDelta)} />}
          </dl>}
          {event && (
          <dl className="evidence-facts">
            {event.pid !== undefined && <Fact label="PID" value={pidText(event.pid)} />}
            {event.packetIndex !== undefined && <Fact label={t("packetNumber")} value={"#" + count(event.packetIndex)} />}
            {event.offset !== undefined && <Fact label={t(source ? "aggregateOffset" : "byteOffset")} value={hex(event.offset)} />}
            {event.expected !== undefined && <Fact label={t("expected")} value={event.expected} />}
            {event.actual !== undefined && <Fact label={t("actual")} value={event.actual} />}
            {event.byteCount !== undefined && <Fact label={t("range")} value={count(event.byteCount) + " B"} />}
            {event.headerHex && <Fact label={t("headerBytes")} value={spacedHex(event.headerHex)} />}
            {event.timestamp && <>
              <Fact label={t("previousDTS")} value={count(event.timestamp.previousDts)} />
              <Fact label={t("currentDTS")} value={count(event.timestamp.dts)} />
              <Fact label={t("previousOffset")} value={hex(event.timestamp.previousOffset)} />
            </>}
          </dl>
          )}
          {source && <div className="evidence-source mono" title={source.name}>{t("segmentNumber", { number: source.segment })} · {source.name} · {hex(source.offset)}</div>}
        </div>
        {loading && <p className="subtle evidence-message">{t("readingBytes")}</p>}
        {error && <p className="inline-error evidence-message" role="alert">{error}</p>}
        {packet && <>
          <div className="packet-toolbar">
            <div className="segmented" role="group" aria-label={t("neighborPackets")}>
              {(["previous", "selected", "next"] as const).map(key =>
                <button key={key} type="button" disabled={!packets?.[key]} aria-pressed={activePosition === key}
                  onClick={() => setPosition(key)}>{t(positions[key])}</button>)}
            </div>
            <span className="mono subtle">{hex(packet.source?.offset ?? packet.offset)} · {packet.bytesHex.length / 2} B</span>
          </div>
          <PacketHex packet={packet} headerProblem={chineseProblem ?? packet.headerProblem} />
        </>}
      </> : <div className="panel-placeholder"><Icon name="crosshair" size={24} /><span>{t("noEvidence")}</span></div>}
    </section>
  );
}

function Fact({ label, value }: { label: string; value: string }) {
  return <div><dt>{label}</dt><dd className="mono">{value}</dd></div>;
}

function PacketHex({ packet, headerProblem }: { packet: PacketView; headerProblem?: string }) {
  const { t, count } = useFormat();
  const bytes = packet.bytesHex.match(/.{2}/g) ?? [];
  const rows = Array.from({ length: Math.ceil(bytes.length / 16) }, (_, index) => bytes.slice(index * 16, index * 16 + 16));
  return (
    <div className="packet-block">
      {packet.pid !== undefined && <div className="packet-fields mono">
        <span>PID {pidText(packet.pid)}</span><span>CC {packet.cc}</span><span>TEI {Number(packet.tei)}</span>
        <span>PUSI {Number(packet.payloadStart)}</span>
        <span>AFC {Number(packet.adaptation) * 2 + Number(packet.payload)}</span>
        {packet.discontinuity && <span>{t("discontinuity")} 1</span>}
        {packet.scrambling !== 0 && <span>{t("scrambling")} {packet.scrambling}</span>}
        {packet.pcrTicks !== undefined && <span>PCR {count(packet.pcrTicks)} ticks</span>}
      </div>}
      {headerProblem && <p className="inline-error">{headerProblem}</p>}
      <div className="hex-scroll" aria-label={t("hexBytes")}>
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
