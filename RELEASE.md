# 发布与验证

## v0.5.0

- 桌面版支持英文、简体中文和跟随系统。应用保存语言偏好，并在切换时保留当前分析结果。
- CLI 支持通过 `--lang`、`TS_INSPECTOR_LANG` 或系统 locale 环境变量选择输出语言。JSON 报告保持原有格式。
- 提供 Windows x64、Linux x64 和 macOS Universal 桌面包，内含 CLI、样片和双语 README。

## v0.4.1

- 新增 macOS Universal 桌面 ZIP，包含支持 Apple Silicon 和 Intel 的 `.app`、CLI 和样片。系统要求为 macOS 13 及以上。
- 标签构建将 Windows x64、Linux x64 和 macOS 桌面包合入同一份发布产物和校验清单。

## v0.4.0

- 新增 Linux x64 桌面发行包，包含桌面程序、CLI 和样片。
- 本地 HLS 报告增加逐切片 PTS/DTS、边界和缺片诊断。单片时间戳查询继承 PAT/PMT，并读取截至目标片的媒体数据。
- 所有 HLS 媒体片均不可用时，CLI 输出诊断报告并返回退出码 `1`。

## v0.3.2-rc.1

- 更新 Windows 桌面版的 Go 依赖，包含 `golang.org/x/net v0.62.0` 与 `golang.org/x/text v0.43.0`。桌面源码需要 Go 1.26 或以上。
- 补齐随源码分发的 WebView2 Loader 的微软 SDK 许可证，记录合成样片的来源。继续包含文件对话框的 WebView2 焦点修复。
- 候选包包含 Windows x64 桌面与 CLI、四个 macOS／Linux CLI 目标和源码。构建记录列出交叉编译目标，具体运行覆盖见对应候选包的验收记录。Windows 桌面使用 Microsoft WebView2 Runtime。

## 本地构建与校验

从干净的 Git 提交在 Windows x64 上运行。打包脚本固定 Go 1.27.4、Wails CLI v2.14.0 和 govulncheck v1.10.0。安装 Python 3.11 或以上以及 Node.js 24.4.1 后执行以下命令。

```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@v2.14.0
python scripts/release.py build ../ts-inspector-candidate
python scripts/release.py verify ../ts-inspector-candidate
```

脚本从当前提交的源码归档构建。完成 Go 测试、WebView2 焦点回归、npm 审计、Go 源码与产物扫描，以及解压后 CLI 验收，再写出候选包。`BUILD-INFO.json` 记录提交、工具版本与二进制哈希，`SHA256SUMS.txt` 用于校验整个归档。GitHub Actions 配置覆盖 Windows 候选构建和三个系统上的 CLI 测试。

仅构建项目时可直接解压源码包，按 README 中的 Go 或 Wails 命令操作。要在目标系统检查交叉编译的 CLI，可对解压出的程序运行以下脚本。

```sh
python3 scripts/smoke_cli.py /path/to/ts-inspector
```

在 Ubuntu 24.04 x86-64 上安装 GCC、pkg-config、GTK3 和 WebKitGTK 4.1 开发包。使用同一源码提交、Go 1.27.4、Wails CLI v2.14.0、Python 3.13 和 Node.js 24.4.1 构建 Linux 桌面包。

```sh
python3 scripts/release.py build-linux ../ts-inspector-linux
python3 scripts/release.py verify-linux ../ts-inspector-linux
```

在 macOS 13 及以上安装 Xcode Command Line Tools，使用同一源码提交、Go 1.27.4、Wails CLI v2.14.0、Python 3.13 和 Node.js 24.4.1 构建通用桌面包。

```sh
python3 scripts/release.py build-macos ../ts-inspector-macos
python3 scripts/release.py verify-macos ../ts-inspector-macos
```

脚本解压 ZIP，校验应用和 CLI 的两个架构与临时签名，并运行随包 CLI 样片验收。公开包的签名方式记录在 `BUILD-INFO.json` 中。

## GitHub Actions 构建

在 GitHub Actions 中运行 **Build release from tag**，填写与源码版本一致的 Git 标签。`TS-Inspector-<tag>-all-platforms` 产物包含三个桌面包、CLI 包、源码包、`BUILD-INFO.json` 和 `SHA256SUMS.txt`。

构建成功后运行 **Publish verified release**，填写同一个标签和构建运行 ID。工作流会校验归档、版本和源码提交，再创建 GitHub Release。发行说明来自 Git 注释标签。

从各平台构建产物手动合并时，脚本校验三端的源码提交和版本。

```sh
python3 scripts/release.py assemble ./windows-artifact ./linux-artifact ./release --macos ./macos-artifact
python3 scripts/release.py verify ./release
```

## Windows 实机验收

1. 校验候选包和桌面 EXE 的 SHA-256。解压到新目录，从只含系统目录的 PATH 启动，并确认程序和系统搜索目录中没有 FFmpeg 工具或共享库。
2. 用原生文件选择框打开 `segment_00.ts` 或同字节的中文文件名副本，核对视频、音频参数与 PTS／DTS，并点选原始包。
3. 打开 `timestamps-discontinuity.m3u8`，核对两个时钟区间。在第二个区间点选样本，核对切片名和切片内偏移。
4. 通过原生保存框导出 JSON，与同包 CLI 的报告比较。取消一次文件选择并正常退出，记录进程退出码。
5. 记录 Windows 版本、WebView2 环境和本次验证范围。缺少 Runtime 的环境可参照 [微软 WebView2 Runtime 安装说明](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution)。
