import type { ReactNode } from "react";

const icons: Record<string, ReactNode> = {
  brand: <><path d="M4 8V5a1 1 0 0 1 1-1h3m8 0h3a1 1 0 0 1 1 1v3m0 8v3a1 1 0 0 1-1 1h-3m-8 0H5a1 1 0 0 1-1-1v-3"/><path d="M7 12h3l2-3 2 6 2-3h1"/></>,
  folder: <path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>,
  export: <><path d="M12 3v12m-4-4 4 4 4-4"/><path d="M5 16v4h14v-4"/></>,
  film: <><rect x="3" y="5" width="18" height="14" rx="2"/><path d="M7 5v14M17 5v14m-14-7h4m10 0h4"/></>,
  audio: <path d="M3 10v4m4-7v10m5-13v16m5-13v10m4-7v4"/>,
  layers: <><path d="m12 4 9 5-9 5-9-5 9-5Z"/><path d="m4 13 8 5 8-5m-16 4 8 5 8-5"/></>,
  grid: <><rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/></>,
  chevron: <path d="m9 6 6 6-6 6"/>,
  back: <path d="m15 6-6 6 6 6"/>,
  first: <><path d="m17 6-6 6 6 6"/><path d="M7 6v12"/></>,
  last: <><path d="m7 6 6 6-6 6"/><path d="M17 6v12"/></>,
  copy: <><rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/></>,
  file: <><path d="M6 3h8l4 4v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Z"/><path d="M14 3v5h5m-10 4h5m-5 4h5"/></>,
  check: <path d="m5 12 4 4L19 6"/>,
  crosshair: <><circle cx="12" cy="12" r="8"/><path d="M12 2v5m0 10v5M2 12h5m10 0h5"/></>,
  x: <path d="m6 6 12 12M18 6 6 18"/>,
};

export function Icon({ name, size = 18 }: { name: string; size?: number }) {
  return <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6"
    strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{icons[name] ?? icons.layers}</svg>;
}
