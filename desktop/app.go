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

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) shutdown(_ context.Context) {
	a.Cancel()
}

func (a *App) InitialPath() string {
	return a.initialPath
}

func (a *App) OpenFile() (string, error) {
	return wails.OpenFileDialog(a.ctx, wails.OpenDialogOptions{
		Title: "打开 MPEG-TS 或本地 HLS 播放列表",
		Filters: []wails.FileFilter{
			{DisplayName: "MPEG-TS 与 HLS (*.ts, *.m3u8)", Pattern: "*.ts;*.m3u8"},
			{DisplayName: "所有文件", Pattern: "*"},
		},
	})
}

func (a *App) Analyze(path string) (*analyzer.Report, error) {
	a.mu.Lock()
	if a.cancel != nil {
		a.mu.Unlock()
		return nil, errors.New("已有文件正在分析")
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
		return nil, errors.New("分析已取消")
	}
	if err != nil {
		return nil, err
	}
	a.current = result
	return &result.Report, nil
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

func (a *App) InspectEvent(index int) (analyzer.Evidence, error) {
	analysis := a.activeAnalysis()
	if analysis == nil {
		return analyzer.Evidence{}, errors.New("请先打开 TS 文件")
	}
	return analysis.InspectEvent(index)
}

func (a *App) InspectTimestamp(pid uint16, index int) (analyzer.Evidence, error) {
	analysis := a.activeAnalysis()
	if analysis == nil {
		return analyzer.Evidence{}, errors.New("请先打开 TS 文件")
	}
	return analysis.InspectTimestamp(pid, index)
}

func (a *App) InspectOffset(offset int64) (analyzer.Evidence, error) {
	analysis := a.activeAnalysis()
	if analysis == nil {
		return analyzer.Evidence{}, errors.New("请先打开 TS 文件")
	}
	return analysis.InspectOffset(offset)
}

func (a *App) SegmentTimestamps(index int) (analyzer.TimestampReport, error) {
	a.mu.Lock()
	analysis := a.current
	if analysis == nil || a.cancel != nil {
		a.mu.Unlock()
		return analyzer.TimestampReport{}, errors.New("请等待文件分析完成")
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

func (a *App) ExportJSON() (string, error) {
	analysis := a.activeAnalysis()
	if analysis == nil {
		return "", errors.New("请先打开 TS 文件")
	}
	base := analysis.Report.File.Name
	name := strings.TrimSuffix(base, filepath.Ext(base)) + ".ts-report.json"
	path, err := wails.SaveFileDialog(a.ctx, wails.SaveDialogOptions{
		Title: "导出 TS 分析报告", DefaultFilename: name,
		Filters: []wails.FileFilter{{DisplayName: "JSON 报告", Pattern: "*.json"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if filepath.Ext(path) == "" {
		path += ".json"
	}
	if analysis.IsSource(path) {
		return "", errors.New("请选择独立的 JSON 文件保存报告")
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
