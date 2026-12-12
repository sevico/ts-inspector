import type { EvidenceView, Progress, ReportView, TimestampReport } from "./model";
import type { Language } from "./messages";

interface AppBridge {
  OpenFile(language: Language): Promise<string>;
  InitialPath(): Promise<string>;
  EnvironmentLanguage(): Promise<string>;
  Analyze(path: string): Promise<ReportView>;
  Cancel(): Promise<void>;
  InspectEvent(index: number): Promise<EvidenceView>;
  InspectTimestamp(pid: number, index: number): Promise<EvidenceView>;
  InspectOffset(offset: number): Promise<EvidenceView>;
  InspectPacket(packetIndex: number): Promise<EvidenceView>;
  SegmentTimestamps(index: number): Promise<TimestampReport>;
  ExportJSON(language: Language): Promise<string>;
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
  if (!app) throw new Error(JSON.stringify({
    english: "Open this interface in the TS Inspector desktop app.",
    chinese: "请从 TS Inspector 桌面程序打开此界面。",
  } satisfies Problem));
  return app;
}

export interface Problem {
  english: string;
  chinese: string;
  code?: string;
}

export function problemOf(error: unknown): Problem {
  const message = error instanceof Error ? error.message : String(error);
  if (message.startsWith("{")) {
    try {
      const problem: Partial<Problem> = JSON.parse(message);
      if (typeof problem.english === "string" && typeof problem.chinese === "string") {
        return { english: problem.english, chinese: problem.chinese, code: problem.code };
      }
    } catch {
      // Wails and operating system errors can also arrive as plain text.
    }
  }
  return { english: message, chinese: message };
}

export function problemText(problem: Problem, language: Language) {
  return language === "zh-CN" ? problem.chinese : problem.english;
}
