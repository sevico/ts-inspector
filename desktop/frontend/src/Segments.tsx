import { useEffect, useState } from "react";
import { pidText, signedMilliseconds, useFormat } from "./format";
import { Icon } from "./Icon";
import type { Translate } from "./messages";
import type { SegmentInfo, SegmentTrack } from "./model";

const pageSize = 8;

function boundaryLabel(segment: SegmentInfo, t: Translate) {
  if (segment.error) return t("unavailable");
  switch (segment.boundary?.status) {
    case "continuous": return t("continuousDTS");
    case "declared": return t("declaredDiscontinuity");
    case "suspected":
      return t(segment.boundary.dts?.some(clock => clock.issue === "dts_regression") ? "dtsRegression" : "dtsGap");
    case "unavailable": return t("previousUnavailable");
    case "unknown": return t("unconfirmed");
    default: return segment.discontinuity ? t("declaredDiscontinuity") : "—";
  }
}

export function Segments({ segments, selected, selectedError, pid, onSelect }: {
  segments: SegmentInfo[];
  selected?: SegmentInfo;
  selectedError?: string;
  pid: number | null;
  onSelect: (index: number | null) => void;
}) {
  const { t, count, kindName } = useFormat();
  const displaySequence = (segment: SegmentInfo) => segment.initialization ? t("initialization") : "#" + (segment.mediaSequence ?? segment.index);
  const ptsRange = (track?: SegmentTrack) => track ? count(track.firstPts.ticks) + " → " + count(track.lastPts.ticks) : "—";
  const dtsRange = (track?: SegmentTrack) => track?.firstDts && track.lastDts
    ? count(track.firstDts.ticks) + " → " + count(track.lastDts.ticks)
    : "—";
  const [page, setPage] = useState(0);
  const selectedPosition = selected ? segments.indexOf(selected) : -1;
  const maxPage = Math.max(0, Math.ceil(segments.length / pageSize) - 1);
  const currentPage = Math.min(page, maxPage);
  const start = currentPage * pageSize;
  const visible = segments.slice(start, start + pageSize);
  const unavailable = segments.filter(segment => segment.error).length;

  useEffect(() => {
    if (selectedPosition >= 0) setPage(Math.floor(selectedPosition / pageSize));
  }, [selectedPosition]);

  return <section className="panel segment-panel" aria-labelledby="segments-title">
    <div className="panel-heading">
      <div><h2 id="segments-title">{t("hlsSegments")}</h2>
        <p>{t("segmentDescription")}</p>
      </div>
      {unavailable > 0 && <span className="segment-warning" role="status">{t("partialSegments", { count: count(unavailable) })}</span>}
    </div>
    <div className="segment-scroll">
      <table className="segment-table">
        <thead><tr><th scope="col">{t("segment")}</th><th scope="col">EXTINF</th><th scope="col">{t("firstLastPTS")}</th>
          <th scope="col">{t("firstLastDTS")}</th><th scope="col">CC / TEI</th><th scope="col">{t("previousBoundary")}</th></tr></thead>
        <tbody>{visible.map(segment => {
          const tracks = Object.entries(segment.tracks ?? {});
          const preferred = pid === null ? tracks.find(([, value]) => value.kind === "video") ?? tracks[0] :
            tracks.find(([key]) => Number(key) === pid);
          const active = segment.index === selected?.index;
          return <tr key={segment.index} data-selected={active} onClick={() => onSelect(segment.index)}>
            <td><button className="segment-select" type="button" aria-pressed={active} title={segment.name}>
              <strong className="mono">{displaySequence(segment)}</strong><span>{segment.name}</span>
            </button></td>
            <td className="mono">{segment.declaredDurationSeconds === undefined ? "—" : segment.declaredDurationSeconds.toFixed(3) + " s"}</td>
            <td className="mono">{ptsRange(preferred?.[1])}{preferred && <small>{pidText(Number(preferred[0]))}</small>}</td>
            <td className="mono">{dtsRange(preferred?.[1])}</td>
            <td className="mono">{count(segment.continuityErrors ?? 0)} / {count(segment.transportErrors ?? 0)}</td>
            <td><span className={segment.error || segment.boundary?.status === "suspected" ? "segment-warning" : ""}>{boundaryLabel(segment, t)}</span></td>
          </tr>;
        })}</tbody>
      </table>
    </div>
    {maxPage > 0 && <div className="event-pages">
      <span>{count(start + 1)}–{count(start + visible.length)} / {count(segments.length)}</span>
      <button type="button" className="icon-button" disabled={currentPage === 0} aria-label={t("previousSegmentPage")} onClick={() => setPage(currentPage - 1)}>
        <Icon name="back" size={16} />
      </button>
      <button type="button" className="icon-button" disabled={currentPage === maxPage} aria-label={t("nextSegmentPage")} onClick={() => setPage(currentPage + 1)}>
        <Icon name="chevron" size={16} />
      </button>
    </div>}
    {selected && <div className="segment-details">
      <div className="segment-detail-heading">
        <h3>{displaySequence(selected)} · {selected.name}</h3>
        <button className="button small" type="button" onClick={() => onSelect(null)}>{t("allEvents")}</button>
      </div>
      {selected.error && <p className="segment-warning">{selectedError ?? selected.error}</p>}
      {selected.boundary?.dts?.filter(clock => pid === null || clock.pid === pid).map(clock =>
        <p className="segment-delta" key={clock.pid}>{t("adjacentDTS")} <span className="mono">{pidText(clock.pid)} · {signedMilliseconds(clock.deltaTicks)}</span></p>)}
      {Object.entries(selected.tracks ?? {}).filter(([key]) => pid === null || Number(key) === pid).map(([key, track]) =>
        <div className="segment-clock" key={key}>
          <strong>{kindName(track.kind)} <span className="mono">{pidText(Number(key))}</span></strong>
          <span className="mono">PTS {ptsRange(track)}</span>
          <span className="mono">DTS {dtsRange(track)}</span>
        </div>)}
    </div>}
  </section>;
}
