import { useEffect, useState, type FormEvent } from "react";
import type { Diagnostic, EvidenceView, PacketView } from "./model";
import { hex, pidText, signedMilliseconds, spacedHex, useFormat } from "./format";
import { Icon } from "./Icon";
import type { TimestampSelection } from "./TimestampTimeline";

export type PacketLookup =
  | { kind: "packet"; packetIndex: number }
  | { kind: "offset"; offset: number };

interface Props {
  hasReport: boolean;
  event?: Diagnostic;
  eventDetail: string;
  timestamp?: TimestampSelection | null;
  lookup?: PacketLookup | null;
  evidence?: EvidenceView;
  loading: boolean;
  error: string;
  onLookup: (target: PacketLookup) => void;
  onCopy: () => void;
}

const positions = { previous: "previousPacket", selected: "selectedBytes", next: "nextPacket" } as const;
type Position = keyof typeof positions;
type LookupMode = "packet" | "offset";

function parseLookupInput(raw: string, mode: LookupMode): PacketLookup | null {
  const value = raw.trim();
  if (!value) return null;
  if (value.startsWith("#")) {
    const digits = value.slice(1).trim();
    if (!/^\d+$/.test(digits)) return null;
    const packetIndex = Number(digits);
    return Number.isSafeInteger(packetIndex) ? { kind: "packet", packetIndex } : null;
  }
  if (/^0[xX][0-9a-fA-F]+$/.test(value)) {
    const offset = Number(value);
    return Number.isSafeInteger(offset) ? { kind: "offset", offset } : null;
  }
  if (/^\d+$/.test(value)) {
    const parsed = Number(value);
    if (!Number.isSafeInteger(parsed)) return null;
    return mode === "packet" ? { kind: "packet", packetIndex: parsed } : { kind: "offset", offset: parsed };
  }
  return null;
}

export function EvidencePanel({ hasReport, event, eventDetail, timestamp, lookup, evidence, loading, error, onLookup, onCopy }: Props) {
  const { t, count, titleOf, severity, language } = useFormat();
  const [position, setPosition] = useState<Position>("selected");
  const [mode, setMode] = useState<LookupMode>("packet");
  const [query, setQuery] = useState("");
  const [inputError, setInputError] = useState(false);

  useEffect(() => {
    setPosition("selected");
  }, [event, timestamp, lookup]);

  const packets = evidence?.evidence;
  const activePosition = packets?.[position] ? position : "selected";
  const packet = packets?.[activePosition];
  const selectedPacket = packets?.selected;
  const chineseProblem = language === "zh-CN" ? evidence?.chineseHeaderProblems?.[activePosition] : undefined;
  const point = timestamp?.point;
  const source = event?.source ?? point?.source ?? selectedPacket?.source;
  const subtitle = event ? titleOf(event) : point ? t("pesTimestampInterval", { interval: point.epoch })
    : lookup ? t("directPacketInspection") : t("chooseEvidence");
  const hasSelection = Boolean(event || point || lookup);

  function submitLookup(formEvent: FormEvent) {
    formEvent.preventDefault();
    const target = parseLookupInput(query, mode);
    if (!target) {
      setInputError(true);
      return;
    }
    setInputError(false);
    setMode(target.kind);
    onLookup(target);
  }

  return (
    <section className="panel evidence-panel" aria-labelledby="evidence-title">
      <div className="panel-heading evidence-heading">
        <div><h2 id="evidence-title">{t("packetEvidence")}</h2>
          <p>{subtitle}</p></div>
        {hasSelection && <button type="button" className="button small ghost" onClick={onCopy}><Icon name="copy" size={15} />{t("copyEvidence")}</button>}
      </div>
      {hasReport && <form className="packet-lookup" aria-label={t("inspectAt")} onSubmit={submitLookup}>
        <div className="segmented" role="group" aria-label={t("inspectAt")}>
          <button type="button" aria-pressed={mode === "packet"} onClick={() => { setMode("packet"); setInputError(false); }}>
            {t("lookupPacketMode")}
          </button>
          <button type="button" aria-pressed={mode === "offset"} onClick={() => { setMode("offset"); setInputError(false); }}>
            {t("lookupOffsetMode")}
          </button>
        </div>
        <input className="lookup-input mono" type="text" value={query}
          aria-label={t("inspectAt")} aria-invalid={inputError || undefined}
          placeholder={t(mode === "packet" ? "lookupPlaceholderPacket" : "lookupPlaceholderOffset")}
          onChange={change => { setQuery(change.currentTarget.value); if (inputError) setInputError(false); }} />
        <button type="submit" className="button small">{t("inspectButton")}</button>
      </form>}
      {inputError && <p className="inline-error evidence-message" role="alert">{t("invalidLookup")}</p>}
      {hasSelection ? <>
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
          {lookup && !event && !timestamp && <dl className="evidence-facts">
            {selectedPacket?.pid !== undefined && <Fact label="PID" value={pidText(selectedPacket.pid)} />}
            {(selectedPacket?.packetIndex !== undefined || lookup.kind === "packet") &&
              <Fact label={t("packetNumber")} value={"#" + count(selectedPacket?.packetIndex ?? (lookup.kind === "packet" ? lookup.packetIndex : 0))} />}
            {(selectedPacket !== undefined || lookup.kind === "offset") &&
              <Fact label={t(source ? "aggregateOffset" : "byteOffset")} value={hex(selectedPacket?.offset ?? (lookup.kind === "offset" ? lookup.offset : 0))} />}
            {selectedPacket?.headerHex && <Fact label={t("headerBytes")} value={spacedHex(selectedPacket.headerHex)} />}
          </dl>}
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
            <span className="mono subtle">
              {packet.packetIndex !== undefined && "#" + count(packet.packetIndex) + " · "}
              {hex(packet.source?.offset ?? packet.offset)} · {packet.bytesHex.length / 2} B
            </span>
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
