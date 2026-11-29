// Plain-language descriptions of SCTE-35 cues, from the decoded JSON the
// agent stores in cue_events.decoded (agent/internal/cue.Cue). Jargon stays
// behind the Advanced toggle; these strings are what operators read.

import { formatDuration } from "./format";

export interface SpliceInsert {
  event_id: number;
  cancel: boolean;
  out_of_network: boolean;
  program_splice: boolean;
  immediate: boolean;
  duration_seconds?: number;
  auto_return: boolean;
  unique_program_id: number;
  avail_num: number;
  avails_expected: number;
}

export interface Segmentation {
  event_id: number;
  cancel: boolean;
  type_id: number;
  type_name: string;
  duration_seconds?: number;
  upid_type: number;
  upid?: string;
  upid_hex?: string;
  segment_num: number;
  segments_expected: number;
}

export interface DecodedCue {
  pid: number;
  received_at: string;
  command: string;
  command_type: number;
  crc_ok: boolean;
  error?: string;
  pts_adjustment: number;
  tier: number;
  splice_time_pts?: number;
  splice_time?: string;
  splice_insert?: SpliceInsert;
  segmentations?: Segmentation[];
  raw_hex: string;
}

/** What kind of thing a cue or break is about, for the timeline lanes. */
export type CueKind = "ad" | "program" | "other";

// Segmentation types that are about ads (breaks, placement opportunities,
// ad blocks) and about the programme itself.
const AD_SEG = new Set([0x22, 0x23, 0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x44, 0x45, 0x46, 0x47]);
const PROGRAM_SEG = new Set([0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x19]);

export function segmentationKind(typeId: number | null | undefined): CueKind {
  if (typeId == null) return "other";
  if (AD_SEG.has(typeId)) return "ad";
  if (PROGRAM_SEG.has(typeId)) return "program";
  return "other";
}

export function cueKind(c: DecodedCue): CueKind {
  if (c.splice_insert) return "ad";
  const seg = c.segmentations?.[0];
  return seg ? segmentationKind(seg.type_id) : "other";
}

// Plain names for segmentation types; the official name stays in Advanced.
const SEG_PLAIN: Record<number, [start: string, end?: string]> = {
  0x10: ["Program started"],
  0x11: ["Program ended"],
  0x12: ["Program ended early"],
  0x13: ["Program broke away"],
  0x14: ["Program resumed"],
  0x17: ["Next program started (overlapping)"],
  0x19: ["Program already in progress"],
  0x20: ["Chapter started"],
  0x21: ["Chapter ended"],
  0x22: ["Break started"],
  0x23: ["Break ended"],
  0x30: ["Provider ad started"],
  0x31: ["Provider ad ended"],
  0x32: ["Distributor ad started"],
  0x33: ["Distributor ad ended"],
  0x34: ["Ad slot started (provider)"],
  0x35: ["Ad slot ended (provider)"],
  0x36: ["Ad slot started (distributor)"],
  0x37: ["Ad slot ended (distributor)"],
  0x40: ["Unscheduled event started"],
  0x41: ["Unscheduled event ended"],
  0x44: ["Ad block started (provider)"],
  0x45: ["Ad block ended (provider)"],
  0x46: ["Ad block started (distributor)"],
  0x47: ["Ad block ended (distributor)"],
  0x50: ["Network started"],
  0x51: ["Network ended"],
};

export interface CueDescription {
  /** "Ad break started" */
  title: string;
  /** "planned 1:00, returns by itself" — may be empty */
  detail: string;
  /** "event 103" etc. */
  eventLabel: string;
  kind: CueKind;
  /** true for anything worth a warning mark: bad checksum, unreadable */
  problem: string | null;
}

export function describeCue(c: DecodedCue): CueDescription {
  const problem = !c.crc_ok
    ? "Checksum failed: the cue may be damaged"
    : c.error
      ? `Could not be fully read (${c.error})`
      : null;

  const si = c.splice_insert;
  if (si) {
    const eventLabel = `event ${si.event_id}`;
    if (si.cancel) return { title: "Ad break cancelled", detail: "", eventLabel, kind: "ad", problem };
    if (si.out_of_network) {
      const bits: string[] = [];
      if (si.duration_seconds != null) bits.push(`planned ${formatDuration(si.duration_seconds)}`);
      if (si.duration_seconds != null && si.auto_return) bits.push("returns by itself");
      if (si.immediate) bits.push("right away");
      return { title: "Ad break started", detail: bits.join(", "), eventLabel, kind: "ad", problem };
    }
    return {
      title: "Ad break ended",
      detail: si.immediate ? "right away" : "",
      eventLabel,
      kind: "ad",
      problem,
    };
  }

  const segs = c.segmentations ?? [];
  if (segs.length > 0) {
    const s = segs[0];
    const eventLabel = `event ${s.event_id}`;
    if (s.cancel) return { title: "Marker cancelled", detail: "", eventLabel, kind: "other", problem };
    const title = SEG_PLAIN[s.type_id]?.[0] ?? s.type_name;
    const bits: string[] = [];
    if (s.duration_seconds != null) bits.push(formatDuration(s.duration_seconds));
    if (s.upid) bits.push(s.upid);
    if (segs.length > 1) bits.push(`+${segs.length - 1} more`);
    return { title, detail: bits.join(" · "), eventLabel, kind: segmentationKind(s.type_id), problem };
  }

  switch (c.command) {
    case "splice_null":
      return { title: "Heartbeat", detail: "no action", eventLabel: "", kind: "other", problem };
    case "time_signal":
      return { title: "Time signal", detail: "no marker attached", eventLabel: "", kind: "other", problem };
    case "bandwidth_reservation":
      return { title: "Bandwidth reservation", detail: "no action", eventLabel: "", kind: "other", problem };
    case "private_command":
      return { title: "Private command", detail: "vendor-specific", eventLabel: "", kind: "other", problem };
  }
  return { title: "Unknown cue", detail: c.command, eventLabel: "", kind: "other", problem };
}

/** Flattens decoded JSON into [path, value] rows for the Advanced table. */
export function flattenFields(obj: unknown, prefix = ""): [string, string][] {
  if (obj === null || typeof obj !== "object") return [[prefix || "value", String(obj)]];
  const out: [string, string][] = [];
  const entries = Array.isArray(obj) ? obj.map((v, i) => [String(i), v] as const) : Object.entries(obj);
  for (const [k, v] of entries) {
    const path = prefix ? `${prefix}.${k}` : k;
    if (k === "raw_hex") continue; // shown on its own
    if (v !== null && typeof v === "object") out.push(...flattenFields(v, path));
    else out.push([path, v === undefined ? "" : String(v)]);
  }
  return out;
}
