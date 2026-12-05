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

	"ts-inspector/internal/analyzer"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, output io.Writer) error {
	if len(args) == 0 {
		writeUsage(output)
		return nil
	}
	switch args[0] {
	case "-h", "--help", "help":
		writeUsage(output)
		return nil
	case "-v", "--version", "version":
		fmt.Fprintln(output, "TS Inspector", analyzer.Version)
		return nil
	case "analyze":
		return analyzeCommand(ctx, args[1:], output)
	case "packet":
		return packetCommand(args[1:], output)
	case "timestamps":
		return timestampsCommand(ctx, args[1:], output)
	default:
		return fmt.Errorf("unknown command %q; see --help", args[0])
	}
}

func analyzeCommand(ctx context.Context, args []string, output io.Writer) error {
	flags := flag.NewFlagSet("analyze", flag.ContinueOnError)
	flags.SetOutput(output)
	asJSON := flags.Bool("json", false, "write a JSON report")
	noProbe := flags.Bool("no-probe", false, "skip reading native codec parameters")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: ts-inspector analyze [--json] [--no-probe] FILE")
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
		writeSummary(output, report)
	}
	if report.Partial && !slices.ContainsFunc(report.Segments, func(segment analyzer.SegmentInfo) bool {
		return !segment.Initialization && segment.Error == ""
	}) {
		return errors.New("no readable HLS media segments")
	}
	return nil
}

func packetCommand(args []string, output io.Writer) error {
	flags := flag.NewFlagSet("packet", flag.ContinueOnError)
	flags.SetOutput(output)
	at := flags.String("offset", "", "decimal or 0x-prefixed byte offset")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 1 || *at == "" {
		return errors.New("usage: ts-inspector packet --offset N FILE")
	}
	base := 10
	if len(*at) >= 2 && ((*at)[:2] == "0x" || (*at)[:2] == "0X") {
		base = 0
	}
	offset, err := strconv.ParseInt(*at, base, 64)
	if err != nil || offset < 0 {
		return fmt.Errorf("invalid byte offset %q", *at)
	}
	data, err := analyzer.InspectFile(flags.Arg(0), offset)
	if err != nil {
		return err
	}
	return writeJSON(output, data)
}

func timestampsCommand(ctx context.Context, args []string, output io.Writer) error {
	flags := flag.NewFlagSet("timestamps", flag.ContinueOnError)
	flags.SetOutput(output)
	segment := flags.Int("segment", 0, "one-based segment index from the JSON analysis")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 1 || *segment < 1 {
		return errors.New("usage: ts-inspector timestamps --segment N FILE.m3u8")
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

func writeSummary(output io.Writer, report analyzer.Report) {
	file := report.File
	fmt.Fprintf(output, "%s | MPEG-TS | %d bytes | %d packets (%d bytes each)\n",
		file.Name, file.SizeBytes, file.PacketCount, file.PacketSize)
	if file.DurationSeconds != nil && file.AverageBitrate != nil {
		fmt.Fprintf(output, "Duration %.3f s (%s estimate), average TS bitrate %.3f Mb/s\n",
			*file.DurationSeconds, file.DurationSource, *file.AverageBitrate/1e6)
	} else if file.DurationSeconds != nil {
		fmt.Fprintf(output, "Duration %.3f s (%s estimate)\n", *file.DurationSeconds, file.DurationSource)
	}
	if report.Partial {
		fmt.Fprintln(output, "Partial HLS analysis. See unavailable segments in the report.")
	}
	for _, segment := range report.Segments[:min(12, len(report.Segments))] {
		label := "init"
		if !segment.Initialization {
			label = "media " + segment.MediaSequence
		}
		fmt.Fprintf(output, "  Segment %d (%s) %s  CC %d / TEI %d", segment.Index, label, segment.Name,
			segment.ContinuityErrors, segment.TransportErrors)
		if segment.Boundary != nil {
			fmt.Fprintf(output, "  boundary %s", segment.Boundary.Status)
		}
		if segment.Error != "" {
			fmt.Fprintf(output, "  %s", segment.Error)
		}
		fmt.Fprintln(output)
	}
	if len(report.Segments) > 12 {
		fmt.Fprintln(output, "Use --json for the complete HLS segment list.")
	}
	fmt.Fprintf(output, "%d programs, %d streams, %d observed PIDs, %d events | native codec parameters %s\n",
		len(report.Programs), len(report.Streams), len(report.PIDs), report.EventCount, report.Probe.State)
	if len(report.Timestamps.Tracks) > 0 {
		fmt.Fprintf(output, "%d timestamp tracks, %d clock intervals\n",
			len(report.Timestamps.Tracks), report.Timestamps.EpochCount)
		for _, track := range report.Timestamps.Tracks {
			fmt.Fprintf(output, "  PID 0x%04X  %d PTS / %d explicit DTS\n", track.PID, track.PTSCount, track.DTSCount)
		}
	}
	for _, stream := range report.Streams {
		fmt.Fprintf(output, "  PID 0x%04X  %-8s %s", stream.PID, stream.Kind, stream.Codec)
		if stream.Profile != "" {
			fmt.Fprintf(output, "  %s", stream.Profile)
		}
		if stream.Width > 0 && stream.Height > 0 {
			fmt.Fprintf(output, "  %dx%d", stream.Width, stream.Height)
		}
		if stream.FrameRate != "" {
			fmt.Fprintf(output, "  %s fps (SPS VUI)", stream.FrameRate)
		}
		if stream.SampleRate > 0 {
			fmt.Fprintf(output, "  %d Hz", stream.SampleRate)
		}
		if stream.Channels > 0 {
			fmt.Fprintf(output, " / %d channel(s)", stream.Channels)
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
		fmt.Fprintf(output, "  %s\n", event.Detail)
	}
	if report.EventCount > 12 {
		fmt.Fprintln(output, "Use --json to view the recorded events and complete event counts.")
	}
}

func writeUsage(output io.Writer) {
	fmt.Fprintln(output, "TS Inspector "+analyzer.Version+" — local MPEG-TS diagnostics")
	fmt.Fprintln(output, "  ts-inspector analyze [--json] [--no-probe] FILE")
	fmt.Fprintln(output, "  ts-inspector packet --offset N FILE")
	fmt.Fprintln(output, "  ts-inspector timestamps --segment N FILE.m3u8")
}
