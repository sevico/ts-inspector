package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"

	"ts-inspector/internal/analyzer"
	"ts-inspector/internal/locale"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	language, args, err := commandLanguage(os.Args[1:])
	if err == nil {
		err = run(ctx, args, os.Stdout, language)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, language.ErrorText(err))
		os.Exit(1)
	}
}

func commandLanguage(args []string) (locale.Language, []string, error) {
	language := locale.Environment()
	if language == "" {
		language = locale.English
	}
	if len(args) == 0 {
		return language, args, nil
	}
	value, assigned := strings.CutPrefix(args[0], "--lang=")
	if assigned {
		args = args[1:]
	} else if args[0] == "--lang" {
		if len(args) < 2 || strings.HasPrefix(args[1], "-") {
			return language, nil, locale.NewError("--lang requires en or zh-CN", "请为 --lang 指定 en 或 zh-CN")
		}
		value, args = args[1], args[2:]
	} else {
		return language, args, nil
	}
	if selected := locale.Parse(value); selected != "" {
		return selected, args, nil
	}
	return language, nil, locale.Errorf("unsupported language %q; use en or zh-CN", "不支持语言 %q，请使用 en 或 zh-CN", value)
}

func run(ctx context.Context, args []string, output io.Writer, language locale.Language) error {
	if len(args) == 0 {
		writeUsage(output, language)
		return nil
	}
	switch args[0] {
	case "-h", "--help", "help":
		writeUsage(output, language)
		return nil
	case "-v", "--version", "version":
		fmt.Fprintln(output, "TS Inspector", analyzer.Version)
		return nil
	case "analyze":
		return analyzeCommand(ctx, args[1:], output, language)
	case "packet":
		return packetCommand(args[1:], output, language)
	case "timestamps":
		return timestampsCommand(ctx, args[1:], output, language)
	default:
		return locale.Errorf("unknown command %q; see --help", "未知命令 %q，请查看 --help", args[0])
	}
}

func parseFlags(flags *flag.FlagSet, args []string, output io.Writer, language locale.Language) (bool, error) {
	flags.SetOutput(io.Discard)
	err := flags.Parse(args)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, flag.ErrHelp) {
		err = nil
	} else {
		if language == locale.Chinese {
			err = locale.WrapError(err, "invalid command arguments", "命令参数无效")
		}
		fmt.Fprintln(output, language.ErrorText(err))
	}
	fmt.Fprintf(output, language.Text("Usage of %s:\n", "%s 用法：\n"), flags.Name())
	flags.SetOutput(output)
	flags.PrintDefaults()
	return false, err
}

func usageError(syntax string) error {
	return locale.Errorf("usage: ts-inspector %s", "用法：ts-inspector %s", syntax)
}

func analyzeCommand(ctx context.Context, args []string, output io.Writer, language locale.Language) error {
	flags := flag.NewFlagSet("analyze", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, language.Text("write a JSON report", "输出 JSON 报告"))
	noProbe := flags.Bool("no-probe", false, language.Text("skip reading native codec parameters", "跳过编解码参数提取"))
	if ok, err := parseFlags(flags, args, output, language); !ok {
		return err
	}
	if flags.NArg() != 1 {
		return usageError("analyze [--json] [--no-probe] FILE")
	}
	analysis, err := analyzer.Analyze(ctx, flags.Arg(0), analyzer.Options{SkipProbe: *noProbe})
	if err != nil {
		return err
	}
	report := analysis.Report
	if *asJSON {
		if err := writeJSON(output, report); err != nil {
			return err
		}
	} else {
		writeSummary(output, report, language)
	}
	if report.Partial && !slices.ContainsFunc(report.Segments, func(segment analyzer.SegmentInfo) bool {
		return !segment.Initialization && segment.Error == ""
	}) {
		return locale.NewError("no readable HLS media segments", "没有可读取的 HLS 媒体切片")
	}
	return nil
}

func packetCommand(args []string, output io.Writer, language locale.Language) error {
	flags := flag.NewFlagSet("packet", flag.ContinueOnError)
	at := flags.String("offset", "", language.Text("decimal or 0x-prefixed byte offset", "十进制或带 0x 前缀的字节偏移"))
	if ok, err := parseFlags(flags, args, output, language); !ok {
		return err
	}
	if flags.NArg() != 1 || *at == "" {
		return usageError("packet --offset N FILE")
	}
	base := 10
	if len(*at) >= 2 && ((*at)[:2] == "0x" || (*at)[:2] == "0X") {
		base = 0
	}
	offset, err := strconv.ParseInt(*at, base, 64)
	if err != nil || offset < 0 {
		return locale.Errorf("invalid byte offset %q", "无效的字节偏移 %q", *at)
	}
	data, err := analyzer.InspectFile(flags.Arg(0), offset)
	if err != nil {
		return err
	}
	return writeJSON(output, data)
}

func timestampsCommand(ctx context.Context, args []string, output io.Writer, language locale.Language) error {
	flags := flag.NewFlagSet("timestamps", flag.ContinueOnError)
	segment := flags.Int("segment", 0, language.Text("one-based segment index from the JSON analysis", "JSON 报告中从 1 开始的切片索引"))
	if ok, err := parseFlags(flags, args, output, language); !ok {
		return err
	}
	if flags.NArg() != 1 || *segment < 1 {
		return usageError("timestamps --segment N FILE.m3u8")
	}
	timestamps, err := analyzer.AnalyzeSegmentTimestamps(ctx, flags.Arg(0), *segment)
	if err != nil {
		return err
	}
	return writeJSON(output, timestamps)
}

func writeJSON(output io.Writer, value any) error {
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

var chineseSummaryLabels = map[string]string{
	"video": "视频", "audio": "音频", "subtitle": "字幕", "data": "数据",
	"ok": "已读取", "empty": "未读到", "disabled": "已跳过",
	"unknown": "无法判断", "continuous": "连续", "declared": "已声明断点", "suspected": "疑似间断", "unavailable": "不可用",
	"pcr": "PCR", "hls": "HLS",
}

func writeSummary(output io.Writer, report analyzer.Report, language locale.Language) {
	text := language.Text
	label := func(value string) string { return text(value, chineseSummaryLabels[value]) }
	file := report.File
	fmt.Fprintf(output, text("%s | MPEG-TS | %d bytes | %d packets (%d bytes each)\n", "%s | MPEG-TS | %d 字节 | %d 个包（每包 %d 字节）\n"),
		file.Name, file.SizeBytes, file.PacketCount, file.PacketSize)
	if file.DurationSeconds != nil && file.AverageBitrate != nil {
		fmt.Fprintf(output, text("Duration %.3f s (%s estimate), average TS bitrate %.3f Mb/s\n",
			"时长 %.3f 秒（%s 估算），平均 TS 码率 %.3f Mb/s\n"), *file.DurationSeconds, label(file.DurationSource), *file.AverageBitrate/1e6)
	} else if file.DurationSeconds != nil {
		fmt.Fprintf(output, text("Duration %.3f s (%s estimate)\n", "时长 %.3f 秒（%s 估算）\n"), *file.DurationSeconds, label(file.DurationSource))
	}
	if report.Partial {
		fmt.Fprintln(output, text("Partial HLS analysis. See unavailable segments in the report.", "HLS 分析结果不完整，请查看报告中的不可用切片。"))
	}
	for _, segment := range report.Segments[:min(12, len(report.Segments))] {
		kind := text("init", "初始化段")
		if !segment.Initialization {
			kind = text("media ", "媒体 ") + segment.MediaSequence
		}
		fmt.Fprintf(output, text("  Segment %d (%s) %s  CC %d / TEI %d", "  切片 %d（%s）%s  CC %d / TEI %d"), segment.Index, kind, segment.Name,
			segment.ContinuityErrors, segment.TransportErrors)
		if segment.Boundary != nil {
			fmt.Fprintf(output, text("  boundary %s", "  与上一片：%s"), label(segment.Boundary.Status))
		}
		if segment.Error != "" {
			fmt.Fprintf(output, "  %s", segment.ErrorText(language))
		}
		fmt.Fprintln(output)
	}
	if len(report.Segments) > 12 {
		fmt.Fprintln(output, text("Use --json for the complete HLS segment list.", "使用 --json 查看完整 HLS 切片列表。"))
	}
	fmt.Fprintf(output, text("%d programs, %d streams, %d observed PIDs, %d events | native codec parameters %s\n",
		"%d 个节目、%d 条流、%d 个 PID、%d 个事件 | 编解码参数：%s\n"),
		len(report.Programs), len(report.Streams), len(report.PIDs), report.EventCount, label(report.Probe.State))
	if len(report.Timestamps.Tracks) > 0 {
		fmt.Fprintf(output, text("%d timestamp tracks, %d clock intervals\n", "%d 条时间戳轨道，%d 个时钟区间\n"),
			len(report.Timestamps.Tracks), report.Timestamps.EpochCount)
		for _, track := range report.Timestamps.Tracks {
			fmt.Fprintf(output, text("  PID 0x%04X  %d PTS / %d explicit DTS\n", "  PID 0x%04X  %d 个 PTS / %d 个显式 DTS\n"),
				track.PID, track.PTSCount, track.DTSCount)
		}
	}
	for _, stream := range report.Streams {
		fmt.Fprintf(output, "  PID 0x%04X  %-8s %s", stream.PID, label(stream.Kind), stream.Codec)
		if stream.Profile != "" {
			fmt.Fprintf(output, "  %s", stream.Profile)
		}
		if stream.Width > 0 && stream.Height > 0 {
			fmt.Fprintf(output, "  %dx%d", stream.Width, stream.Height)
		}
		if stream.FrameRate != "" {
			fmt.Fprintf(output, "  %s fps (SPS VUI)", stream.FrameRate)
		}
		if stream.Frames > 0 {
			fmt.Fprintf(output, text("  %d keyframes / %d frames", "  %d 关键帧 / %d 帧"), stream.Keyframes, stream.Frames)
		}
		if stream.SampleRate > 0 {
			fmt.Fprintf(output, "  %d Hz", stream.SampleRate)
		}
		if stream.Channels > 0 {
			fmt.Fprintf(output, text(" / %d channel(s)", " / %d 声道"), stream.Channels)
		}
		if metadata := stream.Metadata; metadata != nil {
			fmt.Fprintf(output, "  [%s @ 0x%X]", metadata.Header, metadata.Offset)
		}
		fmt.Fprintln(output)
	}
	for _, event := range report.Events[:min(12, len(report.Events))] {
		fmt.Fprintf(output, "  %-18s", event.Code)
		if event.Offset != nil {
			fmt.Fprintf(output, " @ 0x%X", *event.Offset)
		}
		if event.PID != nil {
			fmt.Fprintf(output, "  PID 0x%04X", *event.PID)
		}
		if event.Source != nil {
			fmt.Fprintf(output, "  %s:0x%X", event.Source.Name, event.Source.Offset)
		}
		fmt.Fprintf(output, "  %s\n", event.DetailText(language))
	}
	if report.EventCount > 12 {
		fmt.Fprintln(output, text("Use --json to view the recorded events and complete event counts.", "使用 --json 查看已记录的事件和完整计数。"))
	}
}

func writeUsage(output io.Writer, language locale.Language) {
	fmt.Fprintln(output, "TS Inspector "+analyzer.Version+language.Text(" — local MPEG-TS diagnostics", " — 本地 MPEG-TS 诊断"))
	fmt.Fprintln(output, "  ts-inspector [--lang en|zh-CN] analyze [--json] [--no-probe] FILE")
	fmt.Fprintln(output, "  ts-inspector [--lang en|zh-CN] packet --offset N FILE")
	fmt.Fprintln(output, "  ts-inspector [--lang en|zh-CN] timestamps --segment N FILE.m3u8")
}
