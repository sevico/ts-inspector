# TS Inspector

TS Inspector 是一个本地 MPEG-TS 分析工具，支持 HLS 单切片、合并后的 TS 文件以及引用本地 TS 切片的 `.m3u8` 媒体播放列表。桌面界面与命令行共用 Go 扫描器。项目采用 MIT 许可证。

## 使用 Windows 便携版

1. 解压 Windows x64 便携包，双击 `TS Inspector.exe`。
2. 打开或拖入 `.ts` 或本地 `.m3u8`。便携包里的 `samples/segments_clock_reset.ts` 和 `samples/timestamps-discontinuity.m3u8` 包含相同的两个切片，可以比较疑似 DTS 回退和清单声明的断点。
3. 切换到「PTS / DTS」查看音视频轨迹，点击曲线或用方向键选择样本。左侧支持按 PID 筛选，证据栏显示时间戳、包号、偏移和包 Hex。右上角可导出 JSON。

音视频参数、时间戳和 TS 诊断均由 Go 在本地读取。安装与运行无需 FFmpeg 或 ffprobe。Windows 桌面需要 Microsoft WebView2 Runtime。出现缺少运行时的提示时，可从微软下载 Evergreen Runtime。[微软 WebView2 下载页](https://developer.microsoft.com/microsoft-edge/webview2/#download-section)

v0.3.1 修复 Windows 文件对话框切换焦点时可能退出的问题。桌面构建使用源码包内带焦点修复的 WebView2 Go 绑定。补丁来源和回归测试见 [WebView2 变更说明](desktop/third_party/go-webview2/TS-INSPECTOR.md)。

## 命令行

`ts-inspector` 是 Linux 和 macOS 二进制的文件名，Windows 便携包中对应 `TS-Inspector-cli.exe`。

```sh
ts-inspector analyze segment.ts
ts-inspector analyze --json segment.ts > segment.ts-report.json
ts-inspector analyze --json local.m3u8 > local.ts-report.json
ts-inspector analyze --no-probe segment.ts
ts-inspector packet --offset 0x5514 segment.ts
```

`packet` 读取指定的原始字节偏移，支持十进制和 `0x`。`--no-probe` 跳过编解码参数读取。报告包含 `schemaVersion`、工具版本、各 PID 的包计数和诊断结果。`probe.source` 为 `native`，`probe.state` 记录已读到参数、未读到参数或主动跳过（`ok`、`empty`、`disabled`）。

## 分析口径

- 扫描明文的 188 字节 MPEG-TS。程序按内容识别包长，识别到 192 或 204 字节包时给出具体提示。包号从 0 起算，单个 TS 的字节偏移是源文件坐标，发生重新同步后仍可用。
- CC 检查考虑回绕、仅有 adaptation field 的包、合法重复包和显式 discontinuity。TEI、失同步、末尾残包、无有效 PAT/PMT 和节目表 CRC 校验结果各有定位或全文件记录。缺失的节目表可能在 HLS 初始化段中。
- 有足够且连续的 PCR 时，按文件位置在 PCR 样点之间估算相对时间，并以窗口内 TS 包字节计算码率。PCR 不连续或覆盖不足时，界面显示按文件偏移统计的包数。时长来源标在总览里。
- 处理正常回绕后，同一 PID 上的 PCR 逆跳或超过 2 秒的相邻间隔标为待确认。节目结构取自扫描到的最近一份完整有效 PAT 和各节目的最近一份有效 PMT。
- 从 PES 包头提取 PTS 和已显式记录的 DTS，保留原始 90 kHz 数值。按同一节目、同一时钟区间展开 33 位回绕。视频 PTS 可因重排序而变化，连续性提示以实测 DTS 为主。DTS 间隔初始参考 2 秒，累积四个连续正间隔后，按近期中位间隔的六倍计算，最低 500 ms。
- 本地媒体清单支持明文 MPEG-TS、`EXT-X-DISCONTINUITY`、`EXT-X-BYTERANGE` 和本地 TS `EXT-X-MAP`。清单声明的断点开启新时钟区间。单独分析合并 TS 时，DTS 回退作为疑似重置。播放列表的 JSON 同时提供聚合字节偏移、切片名和源文件内偏移。
- 从每条流首个有效 SPS 读取 H.264／H.265 的 Profile、裁切后分辨率和像素格式。从可换算为帧率的 SPS VUI 读取标称帧率，并在界面及 JSON 标出来源。AAC-ADTS 提供头部声明的 AAC Profile、核心采样率和声道配置。ADTS 的声道配置为 0 时，声道数显示未知。
- 参数在 TS 扫描期间提取，可来自播放列表中后续切片。总览和 JSON 标记参数所在的 TS 包和字节偏移。缺失节目表时，可从有效 SPS 或连续的 ADTS 帧识别 PID。其他编码的详细参数、缺失 VUI 声明的帧率，以及加扰或缺少有效参数头的字段显示未知。
- 音画起始 PTS 差取同一节目同一时钟区间中各轨第一个带 PTS 的 PES。正值表示音频起始时间戳较晚，可以用它定位时间轴的偏移。
- 大文件按块读取，码率图最多 240 个窗口，时间戳图最多保留每个 PID 的 512 个采样点并保留首末点。报告记录最多 4,096 个时钟区间的起点、2,048 个音画起始差和 10,000 条事件证据。区间和事件总数保留在 JSON 中。桌面扫描可以取消。

## 从源码构建

命令行使用 Go 1.23 或以上，桌面使用 Go 1.26 或以上、Node.js 22.18 或以上，以及 Wails CLI `v2.14.0`。

```sh
go test ./...
go build -trimpath -o ts-inspector ./cmd/ts-inspector
go install github.com/wailsapp/wails/v2/cmd/wails@v2.14.0
cd desktop
wails build -trimpath
```

桌面产物位于 `desktop/build/bin/`。应用内的网页资源随程序打包，分析在本机进行。

| 桌面目标 | 构建依赖与命令 |
| --- | --- |
| Windows | 需要 WebView2 Runtime。构建时可用 `wails build -trimpath -webview2 error`。 |
| macOS | 安装 Xcode Command Line Tools 后运行 `wails build -trimpath`。对外分发时可按目标要求签名与公证。 |
| Linux | 安装 GCC、pkg-config、GTK3 和 WebKitGTK 开发包。Ubuntu 24.04 等使用 `libgtk-3-dev libwebkit2gtk-4.1-dev`，并运行 `wails build -trimpath -tags webkit2_41`。 |

平台依赖见 [Wails v2 构建文档](https://v2.wails.io/docs/gettingstarted/installation/)。`internal/analyzer` 为扫描、参数解析和证据读取代码，`cmd/ts-inspector` 为 CLI，`desktop` 为 Wails 与 React/TypeScript 界面。视频参数集使用 [mediacommon](https://github.com/bluenviron/mediacommon/tree/v2.3.0) 的 MIT 许可 Go 解析器。

候选包的构建、校验和实机验收流程见 [RELEASE.md](RELEASE.md)。
