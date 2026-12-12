"""Run the packaged CLI against the real media fixtures with a restricted PATH."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory


ROOT = Path(__file__).resolve().parents[1]


def smoke(executable: Path, samples: Path, version: str) -> None:
    executable = executable.resolve()
    samples = samples.resolve()
    with TemporaryDirectory(prefix="ts-inspector-smoke-") as scratch:
        search_path = Path(os.environ["SystemRoot"]) / "System32" if os.name == "nt" else Path(scratch)
        env = dict(os.environ, PATH=str(search_path), TS_INSPECTOR_LANG="en")
        chinese_env = dict(env, TS_INSPECTOR_LANG="zh-CN")
        for tool in ("ffmpeg", "ffprobe", "ffplay"):
            if shutil.which(tool, path=str(search_path)):
                raise RuntimeError(f"{tool} is available in the smoke-test PATH")

        def run(*args):
            output = subprocess.check_output([executable, *args], env=env, cwd=scratch, timeout=60)
            return json.loads(output)

        def analyze(path):
            result = run("analyze", "--json", path)
            assert result["toolVersion"] == version
            assert result["probe"] == {"state": "ok", "source": "native"}
            video, audio = result["streams"]
            assert (video["profile"], video["width"], video["height"], video["frameRate"]) == ("High", 960, 540, "25/1")
            assert video["frameRateSource"] == "sps_vui"
            assert video["frames"] > 0 and video["keyframes"] > 0
            assert (audio["profile"], audio["sampleRate"], audio["channels"]) == ("LC", 48000, 1)
            return result

        transport = Path(scratch) / "验收 单切片.ts"
        shutil.copyfile(samples / "segment_00.ts", transport)
        single = analyze(transport)
        assert single["file"]["name"] == transport.name
        assert single["eventCount"] == 0
        assert (single["streams"][0]["frames"], single["streams"][0]["keyframes"]) == (150, 3)
        video, audio = single["timestamps"]["tracks"]
        assert (video["ptsCount"], video["dtsCount"], audio["ptsCount"]) == (150, 145, 31)
        first = video["points"][0]
        assert (first["pts"], first["dts"], first["offset"]) == (133200, 126000, 0x234)
        assert single["timestamps"]["avOffsets"][0]["deltaTicks"] == -1920

        playlist = samples / "timestamps-discontinuity.m3u8"
        report = analyze(playlist)
        assert run("--lang=zh-CN", "analyze", "--json", playlist) == report
        summary = subprocess.check_output([executable, "analyze", playlist], env=chinese_env, cwd=scratch,
                                          timeout=60, encoding="utf-8")
        assert "平均 TS 码率" in summary and "已声明断点" in summary
        chinese_help = subprocess.check_output([executable, "analyze", "--help"], env=chinese_env, cwd=scratch,
                                               timeout=60, encoding="utf-8")
        assert "analyze 用法" in chinese_help and "输出 JSON 报告" in chinese_help
        help_text = subprocess.check_output([executable, "--lang", "en", "analyze", "--help"],
                                            env=chinese_env, cwd=scratch, timeout=60, encoding="utf-8")
        assert "Usage of analyze" in help_text
        assert report["file"]["durationSource"] == "hls" and report["file"]["durationSeconds"] == 12
        assert report["eventCounts"] == {"hls_discontinuity": 1}
        assert (report["streams"][0]["frames"], report["streams"][0]["keyframes"]) == (300, 6)
        assert [epoch["reason"] for epoch in report["timestamps"]["epochs"]] == ["initial", "hls_discontinuity"]
        video, audio = report["timestamps"]["tracks"]
        assert (video["ptsCount"], video["dtsCount"], audio["ptsCount"]) == (300, 290, 62)
        last = video["points"][-1]
        assert (last["pts"], last["dts"], last["offset"]) == (666000, 662400, 0x1C8238)
        assert last["source"] == {"segment": 2, "name": "segment_00.ts", "offset": 0xE33E4}
        evidence = run("packet", "--offset", str(last["offset"]), playlist)
        assert run("--lang", "zh-CN", "packet", "--offset", str(last["offset"]), playlist) == evidence
        assert evidence["selected"]["source"] == last["source"]
        assert evidence["selected"]["pid"] == 0x100
        first_segment, second_segment = report["segments"]
        assert first_segment["mediaSequence"] == "0"
        assert second_segment["declaredDurationSeconds"] == 6
        assert second_segment["boundary"]["status"] == "declared"
        assert second_segment["tracks"]["256"]["lastDts"]["ticks"] == last["dts"]
        detail = run("timestamps", "--segment", "2", playlist)
        assert run("--lang", "zh-CN", "timestamps", "--segment", "2", playlist) == detail
        assert detail["tracks"][0]["ptsCount"] == 150
        assert detail["tracks"][0]["points"][-1]["source"] == last["source"]

        partial_path = Path(scratch) / "missing.m3u8"
        partial_path.write_text(
            "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\n"
            f"{transport.name}\n#EXTINF:6,\nmissing-segment.ts\n",
            encoding="utf-8",
        )
        partial = analyze(partial_path)
        assert partial["partial"] and partial["timestamps"]["tracks"][0]["ptsCount"] == 150
        assert partial["segments"][1]["error"] and partial["events"][0]["source"]["segment"] == 2
        first_detail = run("timestamps", "--segment", "1", partial_path)
        first_point = first_detail["tracks"][0]["points"][0]
        assert first_point["packetIndex"] == first["packetIndex"]
        assert first_point["source"] == {"segment": 1, "name": transport.name, "offset": first["offset"]}

        unavailable_path = Path(scratch) / "all-unavailable.m3u8"
        for initialization, packets in (("", 0), (f'#EXT-X-MAP:URI="{transport.name}",BYTERANGE="376@188"\n', 2)):
            unavailable_path.write_text(
                f"#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:6\n{initialization}"
                "#EXTINF:6,\nmissing-segment.ts\n",
                encoding="utf-8",
            )
            result = subprocess.run(
                [executable, "analyze", "--json", unavailable_path],
                env=env, cwd=scratch, timeout=60, capture_output=True,
            )
            unavailable = json.loads(result.stdout)
            assert unavailable["partial"] and unavailable["file"]["packetCount"] == packets
            assert unavailable["eventCounts"]["hls_segment_unavailable"] == 1
            assert result.returncode == 1 and b"no readable HLS media segments" in result.stderr

        localized_failure = subprocess.run(
            [executable, "analyze", "--json", unavailable_path],
            env=chinese_env, cwd=scratch, timeout=60, capture_output=True,
        )
        assert json.loads(localized_failure.stdout) == unavailable
        assert localized_failure.returncode == 1 and "没有可读取的 HLS 媒体切片".encode("utf-8") in localized_failure.stderr

        skipped = run("analyze", "--json", "--no-probe", playlist)
        assert skipped["probe"] == {"state": "disabled", "source": "native"}
        for key in ("file", "programs", "timeline", "timestamps", "segments", "events", "eventCounts"):
            assert report[key] == skipped[key], key

        diagnostic = samples / "segment_diagnostic.ts"
        if diagnostic.is_file():
            assert analyze(diagnostic)["eventCounts"] == {"cc_discontinuity": 1, "tei": 1}
    print(f"{executable.name}: TS, HLS, codec metadata, PTS/DTS and packet evidence passed", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("executable", type=Path)
    parser.add_argument("--samples", type=Path, default=ROOT / "samples")
    parser.add_argument("--version", default=json.loads((ROOT / "desktop/frontend/package.json").read_text(encoding="utf-8"))["version"])
    args = parser.parse_args()
    smoke(args.executable, args.samples, args.version)
