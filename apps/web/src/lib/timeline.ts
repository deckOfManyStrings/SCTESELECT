// Timeline layout: turns breaks and cues into x positions for a time
// window. Pure; unit-tested. Drawing lives in components/timeline.tsx.

import { segmentationKind, type CueKind } from "./cues";

export interface BreakRow {
  id: number;
  break_uid: string;
  kind: string; // splice_insert | segmentation
  event_id: number;
  segmentation_type_id: number | null;
  segmentation_type_name: string | null;
  status: string; // open | completed | cancelled
  start_at: string;
  end_at: string | null;
  planned_seconds: number | null;
  actual_seconds: number | null;
  end_reason: string | null;
}

export interface CueRow {
  id: number;
  event_uid: string;
  received_at: string;
  splice_time: string | null;
  summary: string;
  is_out: boolean;
  crc_ok: boolean;
  command: string;
  event_id: number | null;
  segmentation_type_id: number | null;
  decoded: unknown;
  raw_hex: string;
}

export function breakKind(b: Pick<BreakRow, "kind" | "segmentation_type_id">): CueKind {
  return b.kind === "splice_insert" ? "ad" : segmentationKind(b.segmentation_type_id);
}

export interface Bar {
  id: number;
  lane: CueKind;
  x: number;
  width: number;
  open: boolean;
  cancelled: boolean;
  /** Bar started before the window (left edge is clipped). */
  clippedStart: boolean;
}

export interface Tick {
  id: number;
  x: number;
  problem: boolean;
}

export interface AxisMark {
  x: number;
  label: string;
}

export interface Layout {
  bars: Bar[];
  ticks: Tick[];
  axis: AxisMark[];
  nowX: number;
}

/** A break shorter than this many pixels is still drawn this wide. */
export const MIN_BAR_PX = 3;

export function layoutTimeline(args: {
  breaks: BreakRow[];
  cues: CueRow[];
  start: Date;
  end: Date;
  width: number;
  /** axis step in minutes (widened when labels would collide) */
  stepMinutes: number;
  /** minimum pixels between axis labels */
  minLabelGap?: number;
  formatTime: (d: Date) => string;
}): Layout {
  const { breaks, cues, start, end, width, formatTime } = args;
  const minGap = args.minLabelGap ?? 56;
  const t0 = start.getTime();
  const span = end.getTime() - t0;
  const x = (t: number) => ((t - t0) / span) * width;

  const bars: Bar[] = [];
  for (const b of breaks) {
    const s = new Date(b.start_at).getTime();
    const open = b.status === "open";
    const e = b.end_at ? new Date(b.end_at).getTime() : end.getTime();
    if (e < t0 || s > end.getTime()) continue;
    const xs = Math.max(0, x(s));
    const xe = Math.min(width, x(open ? end.getTime() : e));
    bars.push({
      id: b.id,
      lane: breakKind(b),
      x: xs,
      width: Math.max(MIN_BAR_PX, xe - xs),
      open,
      cancelled: b.status === "cancelled",
      clippedStart: s < t0,
    });
  }

  const ticks: Tick[] = [];
  for (const c of cues) {
    const t = new Date(c.splice_time ?? c.received_at).getTime();
    if (t < t0 || t > end.getTime()) continue;
    ticks.push({ id: c.id, x: x(t), problem: !c.crc_ok });
  }

  const axis: AxisMark[] = [];
  // Widen the step through 5, 10, 15, 30, 60 min until labels fit.
  const steps = [args.stepMinutes, 10, 15, 30, 60, 120].filter((s) => s >= args.stepMinutes);
  const pxPerMin = (width / span) * 60_000;
  const stepMinutes = steps.find((s) => s * pxPerMin >= minGap) ?? steps[steps.length - 1];
  const step = stepMinutes * 60_000;
  for (let t = Math.ceil(t0 / step) * step; t <= end.getTime(); t += step) {
    axis.push({ x: x(t), label: formatTime(new Date(t)) });
  }

  return { bars, ticks, axis, nowX: width };
}
