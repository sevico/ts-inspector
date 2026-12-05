# TS Inspector

[English](README.md) · 简体中文

TS Inspector 是面向多媒体工程师的本地 MPEG-TS 分析工具。用它检查 HLS 的单个 TS 切片、合并 TS 或本地 M3U8 的音视频参数，查看 PTS/DTS 曲线，并将异常定位到具体的 PID、包号和字节偏移。

桌面版和命令行共用 Go 解析器。文件解析和报告生成在本机完成，运行无需 FFmpeg 或 ffprobe。

## 下载

当前版本为 `v0.5.0`。下表的发行包可直接从 GitHub 下载。[v0.5.0 发布说明](https://github.com/sevico/ts-inspector/releases/tag/v0.5.0) · [GitHub Releases](https://github.com/sevico/ts-inspector/releases)

| 平台 | 发行包内容 | 下载 |
| --- | --- | --- |
| Windows x64 | 便携桌面应用、CLI 和测试样片 | [下载 Windows ZIP](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/TS-Inspector-v0.5.0-windows-x64.zip) |
| Linux x64 | 桌面应用、CLI 和测试样片 | [下载 Linux 桌面 TAR.GZ](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/TS-Inspector-v0.5.0-linux-x64.tar.gz) |
| macOS Universal | Apple Silicon 与 Intel 通用桌面应用、CLI 和测试样片 | [下载 macOS 桌面 ZIP](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/TS-Inspector-v0.5.0-macOS-universal.zip) |
| macOS 和 Linux | 命令行工具，两个系统均提供 amd64 和 arm64 | [下载 CLI TAR.GZ](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/TS-Inspector-v0.5.0-macOS-Linux-CLI.tar.gz) |
| 源码 | Go 解析器、桌面应用源码、样片和分发许可证 | [下载源码 ZIP](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/TS-Inspector-v0.5.0-source.zip) |

校验清单包含发行包的 SHA-256，构建记录包含源码提交、工具版本和检查结果。[下载 SHA256SUMS.txt](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/SHA256SUMS.txt) · [下载 BUILD-INFO.json](https://github.com/sevico/ts-inspector/releases/download/v0.5.0/BUILD-INFO.json)

## Windows 桌面版快速上手

1. 解压 Windows 便携包，双击 `TS Inspector.exe`。如果启动提示缺少 WebView2 Runtime，请先[安装运行时](#安装-webview2-runtime)。
2. 点「打开文件」或拖入 `.ts`、`.m3u8`。第一次可以试用随包提供的 `samples/timestamps-discontinuity.m3u8`，查看带声明断点的 HLS 时间轴。
3. 在总览查看流参数。切换到「PTS / DTS」或「码率与包」，按 PID 筛选，点选曲线样本或异常事件以检查原始包。「导出 JSON」可保存分析结果。

![TS Inspector 桌面版显示 HLS 样片的音视频参数和跨切片断点的 PTS/DTS 曲线](docs/images/hls-timestamps.jpg)

### 安装 WebView2 Runtime

Windows 桌面版需要 Microsoft Edge WebView2 Evergreen Runtime。如果启动提示缺少运行时或版本过低，可以用下面任一种方式安装。

- **联网安装**。下载并运行 `MicrosoftEdgeWebview2Setup.exe`。安装程序会联网下载并安装运行时。[微软联网安装程序](https://go.microsoft.com/fwlink/p/?LinkId=2124703)
- **离线安装**。在联网电脑下载 x64 版 Evergreen Standalone Installer，将 `MicrosoftEdgeWebView2RuntimeInstallerX64.exe` 复制到目标 Windows x64 电脑，再双击运行。[微软 x64 离线安装程序](https://go.microsoft.com/fwlink/p/?LinkId=2124701)

安装完成后，重新打开 `TS Inspector.exe`。[Microsoft WebView2 下载页](https://developer.microsoft.com/en-us/microsoft-edge/webview2/#download-section)

## Linux x64 桌面版快速上手

发行包以 Ubuntu 24.04 x86-64 为构建基线，桌面程序依赖 GTK3 和 WebKitGTK 4.1。在 Ubuntu 24.04 上，运行库为 `libgtk-3-0t64` 和 `libwebkit2gtk-4.1-0`。解压后可直接打开随包提供的样片。

```sh
tar -xzf TS-Inspector-v0.5.0-linux-x64.tar.gz
cd TS-Inspector-v0.5.0-linux-x64
"./TS Inspector" samples/timestamps-discontinuity.m3u8
```

## macOS 桌面版快速上手

发行包适用于 macOS 13 及以上的 Apple Silicon 和 Intel Mac。解压桌面 ZIP，双击 `TS Inspector.app`，然后打开随包提供的 `samples/timestamps-discontinuity.m3u8`。

此发行包使用临时签名，尚未经过 Apple 公证。如果 macOS 提示无法验证开发者，请先核对 ZIP 的 SHA-256。确认来自本项目的 GitHub Releases 后，可按 Apple 的说明在「系统设置」→「隐私与安全性」中为本应用选择「仍要打开」。 [Apple 打开应用说明](https://support.apple.com/102445)

## 桌面版语言

在工具栏中可选 **English**、**简体中文**或**跟随系统**。应用会保存语言偏好，切换时会保留当前分析结果。跟随系统模式依次检查 `TS_INSPECTOR_LANG`、`LC_ALL`、`LC_MESSAGES` 和 `LANG`，读取不到支持的语言时使用 WebView 的语言偏好。

## 可以分析什么

- **文件和节目概览。** 查看文件大小、估算时长、码率、PAT/PMT 节目结构、各 PID 的流类型与包计数。
- **音视频参数。** 从有效的参数头读取 H.264/H.265 的 Profile、分辨率、像素格式和可用的标称帧率，以及 AAC-ADTS 的 Profile、采样率和声道配置。参数可追溯到对应的 TS 包。
- **时间戳与音画起始差。** 按 PID 查看 PTS、DTS 及 HLS 时钟区间，定位 DTS 回退或异常间隔。时间戳页也会列出同一时钟区间内音视频的起始 PTS 差。
- **传输异常与原始证据。** 检查连续计数器（CC）、传输错误标志（TEI）、失同步、尾部残包、节目表和 PCR 异常。详情可查看包号、字节偏移及十六进制内容，HLS 报告还给出切片名和切片内偏移。

适用输入为明文、188 字节包长的 MPEG-TS，以及引用本地 MPEG-TS 切片的 HLS 媒体清单。移动清单时请保留与切片的相对路径。支持 `EXT-X-DISCONTINUITY`、`EXT-X-BYTERANGE` 和本地 TS `EXT-X-MAP`。

### 本地 HLS 切片诊断

打开本地 M3U8 后使用「HLS 切片」查看媒体序号、清单时长、各 PID 的首末 PTS/DTS 与 CC、TEI 计数。点选切片可查看它的事件和独立重扫的时间戳图。图中点选时间戳可定位同一份报告里的聚合偏移和源切片包。

相邻切片的 DTS 差以同一 PID 的观测值计算，沿用时钟回绕和异常间隔的判断。清单声明的断点单独显示。缺片或不可解析的切片会标记为不可用，报告继续保留其余切片，并用 `partial` 标记覆盖不全。缺失范围后的可用片使用新的时钟比较区间。

CLI 用 `analyze --json local.m3u8` 导出相同的切片摘要。所有媒体片均不可用时，`analyze` 会输出报告并以状态码 `1` 退出。

`timestamps --segment 2 local.m3u8` 读取单片的详细时间戳，参数是报告里的 `segments[].index`，从 1 起算。查询读取目标片及其前序切片的媒体数据，以恢复节目表和原始包号。媒体序号取自清单，以字符串保存完整精度。初始化段占用报告索引。

<details>
<summary>分析口径与长文件处理</summary>

- 包号从 0 起算。发生重新同步后，单个 TS 报告中的字节偏移仍使用源文件坐标。识别到 192 或 204 字节包时会提示具体包长。
- CC 检查考虑回绕、仅有 adaptation field 的包、合法重复包和显式 discontinuity。节目结构采用扫描到的最新完整有效 PAT 及各节目的最新有效 PMT。缺失节目表时，可从有效 SPS 或连续的 ADTS 帧识别 PID。
- 有足够且连续的 PCR 时，按文件位置在 PCR 样点之间估算时间，再按窗口内 TS 包字节计算码率。PCR 覆盖不足或不连续时按文件偏移统计包数。处理回绕后，同一 PID 的 PCR 逆跳或超过 2 秒的相邻间隔标为待确认。
- 从 PES 包头提取 PTS 及显式写入的 DTS，保留原始 90 kHz 值，并按节目和时钟区间展开 33 位回绕。连续性提示以实测 DTS 为主，视频帧重排序也会改变 PTS 顺序。DTS 间隔的初始参考值为 2 秒，累积四个连续正间隔后，参考值为近期中位间隔的六倍，最低 500 ms。
- 清单声明的 `EXT-X-DISCONTINUITY` 开启新时钟区间。直接分析合并 TS 时，DTS 回退标为疑似重置。音画起始 PTS 差采用同一节目同一时钟区间内各轨的首个有效 PTS，正值表示音频起始时间戳较晚。
- 参数取自每条流首个有效 SPS 或 ADTS 头，可来自播放列表中的后续切片。标称帧率使用 SPS VUI 的声明。缺少有效参数、加扰或 ADTS 声道配置为 0 时，对应字段显示未知。
- 大文件按块读取，桌面扫描可取消。图表最多展示 240 个码率窗口和每个 PID 的 512 个时间戳样本，时间戳采样保留首末点。报告最多保存 4,096 个时钟区间起点、2,048 条音画起始差和 10,000 条事件证据，并保留区间与事件的总数。

</details>

## 命令行

在子命令前加 `--lang en` 或 `--lang zh-CN` 可指定 CLI 输出语言。CLI 也会依次读取 `TS_INSPECTOR_LANG`、`LC_ALL`、`LC_MESSAGES` 和 `LANG`，默认使用英文。两种语言使用相同的 JSON 报告格式。

在 macOS 或 Linux 上，解压 CLI 包后进入对应系统和架构的目录。例如 Apple Silicon 使用 `darwin-arm64`，常见的 x64 Linux 使用 `linux-amd64`。将示例中的文件路径和字节偏移替换为自己的分析对象。

```sh
./ts-inspector analyze capture.ts
./ts-inspector analyze --json local.m3u8 > local.ts-report.json
./ts-inspector packet --offset 0x234 capture.ts
./ts-inspector timestamps --segment 2 local.m3u8
```

Windows CLI 随便携包提供。可以在解压目录里用 PowerShell 分析随附样片。

```powershell
.\TS-Inspector-cli.exe analyze .\samples\segment_00.ts
```

`--no-probe` 跳过编解码参数读取，保留 TS 结构和时间戳诊断。`packet --offset` 支持十进制和 `0x` 十六进制偏移。JSON 报告包含 `schemaVersion`、工具版本、PID 统计和诊断证据。`probe.source` 为 `native`，`probe.state` 用 `ok`、`empty` 或 `disabled` 标记参数读取结果。

## 从源码构建

CLI 需要 Go 1.23 或以上。

```sh
go test ./...
go build -trimpath ./cmd/ts-inspector
```

构建桌面应用需要 Go 1.26 或以上、Node.js 22.18 或以上，以及 Wails CLI `v2.14.0`。产物位于 `desktop/build/bin/`。

```sh
go install github.com/wailsapp/wails/v2/cmd/wails@v2.14.0
cd desktop
wails build -trimpath
```

| 桌面目标 | 构建与运行说明 |
| --- | --- |
| Windows | 运行时需要 WebView2 Runtime。可用 `wails build -trimpath -webview2 error` 在缺少运行时时显示提示。 |
| macOS | 安装 Xcode Command Line Tools。使用 `wails build -trimpath -platform darwin/universal` 可生成包含两个架构的 `.app`。 |
| Linux | 安装 GCC、pkg-config、GTK3 和 WebKitGTK 开发包。使用 WebKitGTK 4.1 的发行版可用 `wails build -trimpath -tags webkit2_41`。 |

编译环境安装说明见 [Wails v2 文档](https://v2.wails.io/docs/gettingstarted/installation/)。候选包的构建、校验和实机验收步骤见 [RELEASE.md](RELEASE.md)。

## 反馈与贡献

欢迎报告解析异常、平台兼容问题或提出改进建议。提交时请注明工具版本、操作系统、输入类型和复现步骤，可附上适合公开分享的最小样片或 JSON 报告。[GitHub Issues](https://github.com/sevico/ts-inspector/issues)

TS Inspector 采用 [MIT 许可证](LICENSE)。测试样片和生成来源见 [样片说明](samples/README.md)。
