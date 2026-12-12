package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"ts-inspector/internal/analyzer"
	"ts-inspector/internal/locale"

	wails "github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx         context.Context
	initialPath string
	mu          sync.Mutex
	cancel      context.CancelFunc
	current     *analyzer.Analysis
	detail      context.CancelFunc
	detailID    uint64
}

type reportView struct {
	Report               analyzer.Report `json:"report"`
	ChineseEventDetails  []string        `json:"chineseEventDetails,omitempty"`
	ChineseSegmentErrors map[int]string  `json:"chineseSegmentErrors,omitempty"`
}

type evidenceView struct {
	Evidence              analyzer.Evidence `json:"evidence"`
	ChineseHeaderProblems map[string]string `json:"chineseHeaderProblems,omitempty"`
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) shutdown(_ context.Context) {
	a.Cancel()
}

func (a *App) InitialPath() string {
	return a.initialPath
}

func (a *App) EnvironmentLanguage() string {
	return string(locale.Environment())
}

func (a *App) OpenFile(language string) (string, error) {
	text := locale.Parse(language).Text
	return wails.OpenFileDialog(a.ctx, wails.OpenDialogOptions{
		Title: text("Open MPEG-TS or local HLS playlist", "打开 MPEG-TS 或本地 HLS 播放列表"),
		Filters: []wails.FileFilter{
			{DisplayName: text("MPEG-TS and HLS (*.ts, *.m3u8)", "MPEG-TS 与 HLS (*.ts, *.m3u8)"), Pattern: "*.ts;*.m3u8"},
			{DisplayName: text("All files", "所有文件"), Pattern: "*"},
		},
	})
}

func (a *App) Analyze(path string) (*reportView, error) {
	a.mu.Lock()
	if a.cancel != nil {
		a.mu.Unlock()
		return nil, locale.NewError("A file is already being analyzed", "已有文件正在分析")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	if a.detail != nil {
		a.detail()
	}
	a.cancel = cancel
	a.mu.Unlock()
	defer cancel()

	result, err := analyzer.Analyze(ctx, path, analyzer.Options{
		OnProgress: func(progress analyzer.Progress) {
			wails.EventsEmit(a.ctx, "scan:progress", progress)
		},
	})

	a.mu.Lock()
	defer a.mu.Unlock()
	a.cancel = nil
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	a.current = result
	view := &reportView{
		Report:               result.Report,
		ChineseEventDetails:  make([]string, len(result.Report.Events)),
		ChineseSegmentErrors: make(map[int]string),
	}
	for index, event := range result.Report.Events {
		view.ChineseEventDetails[index] = event.DetailText(locale.Chinese)
	}
	for _, segment := range result.Report.Segments {
		if segment.Error != "" {
			view.ChineseSegmentErrors[segment.Index] = segment.ErrorText(locale.Chinese)
		}
	}
	return view, nil
}

func (a *App) Cancel() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
	if a.detail != nil {
		a.detail()
	}
}

func (a *App) InspectEvent(index int) (evidenceView, error) {
	analysis := a.activeAnalysis()
	if analysis == nil {
		return evidenceView{}, noAnalysisError()
	}
	return viewEvidence(analysis.InspectEvent(index))
}

func (a *App) InspectTimestamp(pid uint16, index int) (evidenceView, error) {
	analysis := a.activeAnalysis()
	if analysis == nil {
		return evidenceView{}, noAnalysisError()
	}
	return viewEvidence(analysis.InspectTimestamp(pid, index))
}

func (a *App) InspectOffset(offset int64) (evidenceView, error) {
	analysis := a.activeAnalysis()
	if analysis == nil {
		return evidenceView{}, noAnalysisError()
	}
	return viewEvidence(analysis.InspectOffset(offset))
}

func (a *App) InspectPacket(packetIndex int64) (evidenceView, error) {
	analysis := a.activeAnalysis()
	if analysis == nil {
		return evidenceView{}, noAnalysisError()
	}
	return viewEvidence(analysis.InspectPacket(packetIndex))
}

func viewEvidence(evidence analyzer.Evidence, err error) (evidenceView, error) {
	view := evidenceView{Evidence: evidence, ChineseHeaderProblems: make(map[string]string)}
	for position, packet := range map[string]*analyzer.PacketView{
		"selected": &evidence.Selected, "previous": evidence.Previous, "next": evidence.Next,
	} {
		if packet != nil && packet.HeaderProblem != "" {
			view.ChineseHeaderProblems[position] = packet.HeaderProblemText(locale.Chinese)
		}
	}
	return view, err
}

func (a *App) SegmentTimestamps(index int) (analyzer.TimestampReport, error) {
	a.mu.Lock()
	analysis := a.current
	if analysis == nil || a.cancel != nil {
		a.mu.Unlock()
		return analyzer.TimestampReport{}, locale.NewError("Wait for the analysis to finish", "请等待文件分析完成")
	}
	if a.detail != nil {
		a.detail()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.detail = cancel
	a.detailID++
	id := a.detailID
	a.mu.Unlock()
	defer func() {
		cancel()
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.detailID == id {
			a.detail = nil
		}
	}()
	return analysis.SegmentTimestamps(ctx, index)
}

func (a *App) ExportJSON(language string) (string, error) {
	analysis := a.activeAnalysis()
	if analysis == nil {
		return "", noAnalysisError()
	}
	base := analysis.Report.File.Name
	name := strings.TrimSuffix(base, filepath.Ext(base)) + ".ts-report.json"
	text := locale.Parse(language).Text
	path, err := wails.SaveFileDialog(a.ctx, wails.SaveDialogOptions{
		Title: text("Export TS analysis report", "导出 TS 分析报告"), DefaultFilename: name,
		Filters: []wails.FileFilter{{DisplayName: text("JSON report", "JSON 报告"), Pattern: "*.json"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if filepath.Ext(path) == "" {
		path += ".json"
	}
	if analysis.IsSource(path) {
		return "", locale.NewError("Choose a separate JSON file for the report", "请选择独立的 JSON 文件保存报告")
	}
	return path, saveJSON(path, analysis.Report)
}

func (a *App) CopyText(text string) error {
	return wails.ClipboardSetText(a.ctx, text)
}

func (a *App) activeAnalysis() *analyzer.Analysis {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.current
}

func noAnalysisError() error {
	return locale.NewError("Open a TS file or local HLS playlist first", "请先打开 TS 文件或本地 HLS 清单")
}

func formatAppError(err error) any {
	problem := struct {
		English string `json:"english"`
		Chinese string `json:"chinese"`
		Code    string `json:"code,omitempty"`
	}{English: err.Error(), Chinese: locale.Chinese.ErrorText(err)}
	if errors.Is(err, context.Canceled) {
		problem.English = "Analysis canceled"
		problem.Code = "analysis_canceled"
	}
	// Wails wraps the payload in a JavaScript Error, so send the data as text.
	data, _ := json.Marshal(problem)
	return string(data)
}

func saveJSON(path string, report analyzer.Report) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".ts-report-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(report)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
