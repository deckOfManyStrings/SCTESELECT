// Feed-view logic: which break a cue belongs to, and the one line that
// answers "is this feed's ad signalling right, right now?". Pure; tested.

import { formatDuration } from "./format";
import { breakKind, type BreakRow, type CueRow } from "./timeline";

/** How close (ms) a cue's time must be to a break's start or end. */
const MATCH_MS = 5_000;

/** The break a cue opened or closed, if any. */
export function matchBreak(cue: CueRow, breaks: BreakRow[]): BreakRow | null {
  if (cue.event_id == null) return null;
  const t = new Date(cue.splice_time ?? cue.received_at).getTime();
  let best: BreakRow | null = null;
  let bestD = Infinity;
  for (const b of breaks) {
    if (b.event_id !== cue.event_id) continue;
    const edge = cue.is_out ? b.start_at : b.end_at;
    if (!edge) continue;
    const d = Math.abs(new Date(edge).getTime() - t);
    if (d <= MATCH_MS && d < bestD) {
      best = b;
      bestD = d;
    }
  }
  return best;
}

export interface Finding {
  tone: "live" | "ok" | "warn" | "quiet";
  text: string;
}

export function finding(breaks: BreakRow[], cues: CueRow[], now: Date): Finding {
  const ads = breaks.filter((b) => breakKind(b) === "ad");
  const open = ads.filter((b) => b.status === "open").sort((a, b) => b.start_at.localeCompare(a.start_at))[0];
  if (open) {
    const elapsed = (now.getTime() - new Date(open.start_at).getTime()) / 1000;
    if (elapsed < 0) {
      return { tone: "live", text: `Ad break (event ${open.event_id}) starts in ${formatDuration(-elapsed)}` };
    }
    const planned = open.planned_seconds;
    if (planned != null && elapsed > planned + 30) {
      return {
        tone: "warn",
        text: `Ad break (event ${open.event_id}) is ${formatDuration(elapsed - planned)} past its planned ${formatDuration(planned)} and no end cue has arrived`,
      };
    }
    return {
      tone: "live",
      text: planned != null
        ? `Ad break on air: event ${open.event_id}, ${formatDuration(elapsed)} of ${formatDuration(planned)}`
        : `Ad break on air: event ${open.event_id}, ${formatDuration(elapsed)} so far`,
    };
  }
  const bad = cues.filter((c) => !c.crc_ok).length;
  if (bad > 0) {
    return { tone: "warn", text: `${bad} damaged cue${bad === 1 ? "" : "s"} (checksum failed) in this window` };
  }
  const last = ads
    .filter((b) => b.status === "completed" && b.end_at)
    .sort((a, b) => b.end_at!.localeCompare(a.end_at!))[0];
  if (last) {
    const ago = (now.getTime() - new Date(last.end_at!).getTime()) / 1000;
    const lasted = last.actual_seconds != null ? formatDuration(last.actual_seconds) : "—";
    const plan = last.planned_seconds != null ? ` (planned ${formatDuration(last.planned_seconds)})` : "";
    const endedHow = last.end_reason === "cue_in" || last.end_reason === "segmentation_end"
      ? ""
      : last.end_reason === "duration_elapsed"
        ? ", ended on its timer with no end cue"
        : last.end_reason
          ? `, ended: ${last.end_reason.replaceAll("_", " ")}`
          : "";
    return {
      tone: endedHow && last.end_reason !== "duration_elapsed" ? "warn" : "ok",
      text: `Last ad break ended ${formatDuration(ago)} ago and lasted ${lasted}${plan}${endedHow}`,
    };
  }
  if (cues.length === 0) return { tone: "quiet", text: "No cues in this window yet" };
  return { tone: "ok", text: `${cues.length} cue${cues.length === 1 ? "" : "s"} in this window, no ad breaks` };
}
