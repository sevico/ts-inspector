import { useEffect, useState } from "react";
import { count, kindName, pidText, signedMilliseconds } from "./format";
import { Icon } from "./Icon";
import type { SegmentInfo, SegmentTrack } from "./model";

const pageSize = 8;

function boundaryLabel(segment: SegmentInfo) {
  if (segment.error) return "不可用";
  switch (segment.boundary?.status) {
    case "continuous": return "DTS 连续";
    case "declared": return "声明断点";
    case "suspected":
      return segment.boundary.dts?.some(clock => clock.issue === "dts_regression") ? "DTS 回退" : "DTS 间隔过大";
    case "unavailable": return "前序缺失";
    case "unknown": return "待确认";
    default: return segment.discontinuity ? "声明断点" : "—";
  }
}

const displaySequence = (segment: SegmentInfo) => segment.initialization ? "初始化段" : "#" + (segment.mediaSequence ?? segment.index);
const ptsRange = (track?: SegmentTrack) => track ? count(track.firstPts.ticks) + " → " + count(track.lastPts.ticks) : "—";
const dtsRange = (track?: SegmentTrack) => track?.firstDts && track.lastDts
  ? count(track.firstDts.ticks) + " → " + count(track.lastDts.ticks)
  : "—";

export function Segments({ segments, selected, pid, onSelect }: {
  segments: SegmentInfo[];
  selected?: SegmentInfo;
  pid: number | null;
  onSelect: (index: number | null) => void;
}) {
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
      <div><h2 id="segments-title">HLS 切片</h2>
        <p>按媒体序号查看时钟与异常 · PTS / DTS 单位为 90 kHz ticks</p>
      </div>
      {unavailable > 0 && <span className="segment-warning" role="status">部分分析 · {count(unavailable)} 项不可用</span>}
    </div>
    <div className="segment-scroll">
      <table className="segment-table">
        <thead><tr><th scope="col">切片</th><th scope="col">EXTINF</th><th scope="col">首末 PTS</th>
          <th scope="col">首末 DTS</th><th scope="col">CC / TEI</th><th scope="col">与上一片</th></tr></thead>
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
            <td><span className={segment.error || segment.boundary?.status === "suspected" ? "segment-warning" : ""}>{boundaryLabel(segment)}</span></td>
          </tr>;
        })}</tbody>
      </table>
    </div>
    {maxPage > 0 && <div className="event-pages">
      <span>{count(start + 1)}–{count(start + visible.length)} / {count(segments.length)}</span>
      <button type="button" className="icon-button" disabled={currentPage === 0} aria-label="上一页切片" onClick={() => setPage(currentPage - 1)}>
        <Icon name="back" size={16} />
      </button>
      <button type="button" className="icon-button" disabled={currentPage === maxPage} aria-label="下一页切片" onClick={() => setPage(currentPage + 1)}>
        <Icon name="chevron" size={16} />
      </button>
    </div>}
    {selected && <div className="segment-details">
      <div className="segment-detail-heading">
        <h3>{displaySequence(selected)} · {selected.name}</h3>
        <button className="button small" type="button" onClick={() => onSelect(null)}>查看全部事件</button>
      </div>
      {selected.error && <p className="segment-warning">{selected.error}</p>}
      {selected.boundary?.dts?.filter(clock => pid === null || clock.pid === pid).map(clock =>
        <p className="segment-delta" key={clock.pid}>相邻 DTS 差 <span className="mono">{pidText(clock.pid)} · {signedMilliseconds(clock.deltaTicks)}</span></p>)}
      {Object.entries(selected.tracks ?? {}).filter(([key]) => pid === null || Number(key) === pid).map(([key, track]) =>
        <div className="segment-clock" key={key}>
          <strong>{kindName(track.kind)} <span className="mono">{pidText(Number(key))}</span></strong>
          <span className="mono">PTS {ptsRange(track)}</span>
          <span className="mono">DTS {dtsRange(track)}</span>
        </div>)}
    </div>}
  </section>;
}
