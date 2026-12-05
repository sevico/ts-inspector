# TS Inspector

English · [简体中文](https://github.com/sevico/ts-inspector/blob/main/README.zh-CN.md)

TS Inspector is a local MPEG-TS diagnostic tool for media engineers. Inspect individual HLS segments, concatenated TS files, or local M3U8 playlists. View audio and video parameters, plot PTS and DTS, and trace events to a specific PID, packet number, and byte offset.

The desktop app and command-line tool share a Go parser. Analysis and report generation run locally without FFmpeg or ffprobe.

## Download

The current release is `v0.5.0`. [Release notes](https://github.com/sevico/ts-inspector/releases/tag/v0.5.0) · [All releases](https://github.com/sevico/ts-inspector/releases)

| Platform | Package contents | Download |
| --- | --- | --- |
| Windows x64 | Portable desktop app, CLI, and sample media | [Windows ZIP](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/TS-Inspector-v0.5.0-windows-x64.zip) |
| Linux x64 | Desktop app, CLI, and sample media | [Linux desktop TAR.GZ](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/TS-Inspector-v0.5.0-linux-x64.tar.gz) |
| macOS Universal | Desktop app and CLI for Apple Silicon and Intel, plus sample media | [macOS desktop ZIP](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/TS-Inspector-v0.5.0-macOS-universal.zip) |
| macOS and Linux | CLI for amd64 and arm64 on both systems | [CLI TAR.GZ](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/TS-Inspector-v0.5.0-macOS-Linux-CLI.tar.gz) |
| Source | Go parser, desktop source, sample media, and distribution licenses | [Source ZIP](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/TS-Inspector-v0.5.0-source.zip) |

The checksum file lists SHA-256 hashes for the release packages. The build record includes the source commit, tool versions, and check results. [SHA256SUMS.txt](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/SHA256SUMS.txt) · [BUILD-INFO.json](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/BUILD-INFO.json)

## Windows x64 desktop quick start

1. Extract the portable package and double-click `TS Inspector.exe`. If Windows reports a missing WebView2 Runtime, follow the [installation instructions](#install-webview2-runtime).
2. Click **Open file** or drag in a `.ts` or `.m3u8` file. Try the bundled `samples/timestamps-discontinuity.m3u8` to see an HLS timeline with a declared discontinuity.
3. Review stream parameters in the overview. Select **PTS / DTS** or **Bitrate and packets**, filter by PID, and click a plotted sample or event to inspect the underlying packet. Use **Export JSON** to save the report.

![TS Inspector showing stream parameters and PTS/DTS across a discontinuity in the bundled HLS sample](docs/images/hls-timestamps.jpg)

### Install WebView2 Runtime

The Windows desktop app requires Microsoft Edge WebView2 Evergreen Runtime. If the runtime is missing or out of date, use one of these installers.

- **Online.** Run `MicrosoftEdgeWebview2Setup.exe` to download and install the runtime. [Microsoft online installer](https://go.microsoft.com/fwlink/p/?LinkId=2124703)
- **Offline.** Download the x64 Evergreen Standalone Installer on a connected computer. Copy `MicrosoftEdgeWebView2RuntimeInstallerX64.exe` to the target Windows x64 computer and run it. [Microsoft x64 offline installer](https://go.microsoft.com/fwlink/p/?LinkId=2124701)

Open `TS Inspector.exe` again after installation. [Microsoft WebView2 downloads](https://developer.microsoft.com/en-us/microsoft-edge/webview2/#download-section)

## Linux x64 desktop quick start

The desktop package is built on Ubuntu 24.04 x86-64 and uses GTK3 and WebKitGTK 4.1. On Ubuntu 24.04, the runtime packages are `libgtk-3-0t64` and `libwebkit2gtk-4.1-0`. Extract the archive and open the bundled sample.

```sh
tar -xzf TS-Inspector-v0.5.0-linux-x64.tar.gz
cd TS-Inspector-v0.5.0-linux-x64
"./TS Inspector" samples/timestamps-discontinuity.m3u8
```

## macOS desktop quick start

The universal package supports Apple Silicon and Intel Macs running macOS 13 or later. Extract the ZIP, double-click `TS Inspector.app`, and open the bundled `samples/timestamps-discontinuity.m3u8`.

This release uses an ad hoc signature and has no Apple notarization. If macOS reports that it cannot verify the developer, check the ZIP's SHA-256 against the release checksum. Once you have verified the download, follow Apple's instructions to select **Open Anyway** for this app in **System Settings → Privacy & Security**. [Apple's instructions for opening apps](https://support.apple.com/102445)

## Desktop language

Choose **English**, **简体中文**, or **Follow system** from the toolbar. The app remembers your choice and keeps the current analysis when you switch. Follow system checks `TS_INSPECTOR_LANG`, `LC_ALL`, `LC_MESSAGES`, and `LANG`, then uses the WebView's language preference if it finds no supported language.

## What you can inspect

- **Files and programs.** View file size, estimated duration and bitrate, PAT and PMT program tables, stream types, and packet counts by PID.
- **Audio and video parameters.** Read H.264 and H.265 profiles, dimensions, pixel formats, and nominal frame rates when available. Read AAC-ADTS profiles, sample rates, and channel configurations. Trace extracted parameters to the TS packet where they were found.
- **Timestamps and A/V start offsets.** Plot PTS and DTS by PID and clock interval. Locate DTS regressions and unusually large gaps, and compare the first valid audio and video PTS within the same clock interval.
- **Transport diagnostics and packet evidence.** Check continuity counters (CC), transport error indicators (TEI), sync loss, trailing bytes, program tables, and PCR anomalies. Inspect packet numbers, byte offsets, and hex bytes. HLS reports also include the segment name and offset within that segment.

Supported inputs are unencrypted MPEG-TS with 188-byte packets and HLS media playlists that reference local MPEG-TS segments. Keep the relative paths intact when moving a playlist. The parser supports `EXT-X-DISCONTINUITY`, `EXT-X-BYTERANGE`, and `EXT-X-MAP` for local TS initialization sections.

### Local HLS segment diagnostics

Open a local M3U8 and select **HLS 切片** (HLS Segments) to see media sequence numbers, declared durations, first and last PTS and DTS by PID, and CC and TEI counts. Select a segment to see its events and a timestamp plot from a fresh scan of that segment. Select a plotted point to find the aggregate offset and the original packet within the segment.

The boundary check compares DTS observations for the same PID across adjacent segments and accounts for clock wraparound and unusual gaps. Discontinuities declared in the playlist appear as their own markers. Missing or unreadable segments are marked unavailable. The report preserves the readable segments and sets `partial` when coverage is incomplete. The first readable segment after an unavailable one starts a new clock interval for comparisons.

`analyze --json local.m3u8` exports the same segment summaries. If all media segments are unavailable, `analyze` writes the report and exits with status `1`.

`timestamps --segment 2 local.m3u8` reads detailed timestamps for a single segment. Use the one-based `segments[].index` from the report, which includes initialization sections. The CLI reads the selected segment and its predecessors to reconstruct program tables and aggregate packet numbers. Media sequence numbers come from the playlist and are stored as strings to retain their full precision.

<details>
<summary>How analysis works and how large inputs are handled</summary>

- Packet numbering starts at zero. After resynchronization, offsets in a standalone TS report still refer to the original file. The analyzer reports the detected packet size when it finds 192- or 204-byte packets.
- CC checks account for wraparound, adaptation-only packets, valid duplicates, and explicit discontinuities. The report uses the latest complete, valid PAT and the latest valid PMT for each program. When program tables are missing, valid SPS data or consecutive ADTS frames can identify streams by PID.
- Given enough continuous PCR samples, the analyzer interpolates time by file position and calculates bitrate from the TS packet bytes in each window. If PCR coverage or continuity is insufficient, it buckets packet counts by byte offset. After accounting for wraparound, it flags backward PCR jumps and intervals greater than two seconds on the same PID.
- The analyzer reads PTS and explicit DTS from PES headers. It preserves the raw 90 kHz values and unwraps 33-bit timestamps by program and clock interval. Continuity checks use observed DTS because video frame reordering can affect PTS order. The initial DTS gap threshold is two seconds. After four consecutive positive intervals, the threshold is six times the recent median interval, with a minimum of 500 ms.
- A declared `EXT-X-DISCONTINUITY` starts a new clock interval. For concatenated TS input, backward DTS jumps are flagged as suspected resets. A/V start offsets compare the first valid PTS of the two tracks within the same program and clock interval. A positive offset means the audio start timestamp is later.
- Codec parameters come from the first valid SPS or ADTS header for each stream, which can occur in a later playlist segment. The nominal frame rate comes from the SPS VUI. Fields remain unknown when headers are unavailable or scrambled, or when ADTS uses channel configuration zero.
- The analyzer reads large inputs in chunks and supports cancellation in the desktop app. Charts show up to 240 bitrate windows and 512 timestamp samples per PID, preserving the first and last samples. Reports keep up to 4,096 clock interval starts, 2,048 A/V start offsets, and 10,000 event records, along with the total interval and event counts.

</details>

## Command line

Use `--lang en` or `--lang zh-CN` before a command to choose the display language. The CLI otherwise checks `TS_INSPECTOR_LANG`, then `LC_ALL`, `LC_MESSAGES`, and `LANG`, and defaults to English. JSON reports use the same format in either language.

On macOS or Linux, extract the CLI archive and enter the directory for your OS and architecture. For example, use `darwin-arm64` on Apple Silicon or `linux-amd64` on x64 Linux. Substitute your own file paths and packet offset in these examples.

```sh
./ts-inspector analyze capture.ts
./ts-inspector analyze --json local.m3u8 > local.ts-report.json
./ts-inspector packet --offset 0x234 capture.ts
./ts-inspector timestamps --segment 2 local.m3u8
```

On Windows, run the bundled CLI in PowerShell from the extracted portable package.

```powershell
.\TS-Inspector-cli.exe analyze .\samples\segment_00.ts
```

`--no-probe` skips codec parameter extraction while keeping TS structure and timestamp diagnostics. `packet --offset` accepts decimal and `0x`-prefixed hexadecimal offsets. The JSON report includes `schemaVersion`, the tool version, PID statistics, and diagnostic evidence. `probe.source` is `native`, and `probe.state` is `ok`, `empty`, or `disabled`.

## Build from source

The CLI requires Go 1.23 or later.

```sh
go test ./...
go build -trimpath ./cmd/ts-inspector
```

The desktop app requires Go 1.26 or later, Node.js 22.18 or later, and Wails CLI `v2.14.0`. The application is built into `desktop/build/bin/`.

```sh
go install github.com/wailsapp/wails/v2/cmd/wails@v2.14.0
cd desktop
wails build -trimpath
```

| Desktop target | Build and runtime requirements |
| --- | --- |
| Windows | Requires WebView2 Runtime. Run `wails build -trimpath -webview2 error` to show a prompt if the runtime is missing. |
| macOS | Install Xcode Command Line Tools. Run `wails build -trimpath -platform darwin/universal` to build a dual-architecture `.app`. |
| Linux | Install GCC, pkg-config, GTK3, and the WebKitGTK development packages. On distributions with WebKitGTK 4.1, run `wails build -trimpath -tags webkit2_41`. |

See the Wails v2 installation guide for toolchain setup and the release guide for packaging and verification. [Wails v2 installation](https://v2.wails.io/docs/gettingstarted/installation/) · [Release guide in Chinese](RELEASE.md)

## Feedback and contributions

When reporting a parsing or compatibility issue, include the tool version, operating system, input type, and steps to reproduce it. A minimal sample or JSON report that you can share publicly helps with diagnosis. [GitHub Issues](https://github.com/sevico/ts-inspector/issues)

TS Inspector is released under the MIT license. The sample notes describe how the bundled media was generated. [MIT license](LICENSE) · [Sample notes in Chinese](samples/README.md)
