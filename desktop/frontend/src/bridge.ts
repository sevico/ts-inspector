import type { Evidence, Progress, Report, TimestampReport } from "./model";

interface AppBridge {
  OpenFile(): Promise<string>;
  InitialPath(): Promise<string>;
  Analyze(path: string): Promise<Report>;
  Cancel(): Promise<void>;
  InspectEvent(index: number): Promise<Evidence>;
  InspectTimestamp(pid: number, index: number): Promise<Evidence>;
  InspectOffset(offset: number): Promise<Evidence>;
  SegmentTimestamps(index: number): Promise<TimestampReport>;
  ExportJSON(): Promise<string>;
  CopyText(text: string): Promise<void>;
}

interface RuntimeBridge {
  EventsOn(name: string, listener: (data: Progress) => void): () => void;
  OnFileDrop(listener: (x: number, y: number, paths: string[]) => void, useDropTarget: boolean): void;
  OnFileDropOff(): void;
}

declare global {
  interface Window {
    go?: { main?: { App?: AppBridge } };
    runtime?: RuntimeBridge;
  }
}

export function desktop() {
  const app = window.go?.main?.App;
  if (!app) throw new Error("请从 TS Inspector 桌面程序打开此界面。");
  return app;
}

export function messageOf(error: unknown) {
  return error instanceof Error ? error.message : String(error);
}
