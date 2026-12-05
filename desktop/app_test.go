package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"ts-inspector/internal/analyzer"
)

func TestFormatAppErrorCancellation(t *testing.T) {
	var problem map[string]string
	if err := json.Unmarshal([]byte(formatAppError(context.Canceled).(string)), &problem); err != nil {
		t.Fatal(err)
	}
	if problem["code"] != "analysis_canceled" || problem["english"] != "Analysis canceled" || problem["chinese"] != "分析已取消" {
		t.Fatalf("unexpected cancellation data: %+v", problem)
	}
}

func TestSaveJSONReplacesReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "分析报告.json")
	if err := os.WriteFile(path, []byte("previous report"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := analyzer.Report{SchemaVersion: 1, File: analyzer.FileSummary{Name: "切片.ts", PacketSize: 188}}
	if err := saveJSON(path, want); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report analyzer.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != want.SchemaVersion || report.File != want.File {
		t.Fatalf("unexpected report: %+v", report)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("temporary files remain: %v %v", entries, err)
	}
}
