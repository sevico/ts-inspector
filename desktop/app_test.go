package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"ts-inspector/internal/analyzer"
)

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
