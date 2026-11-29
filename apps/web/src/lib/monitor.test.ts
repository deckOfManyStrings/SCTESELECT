import { describe, expect, it } from "vitest";
import { finding, matchBreak } from "./monitor";
import type { BreakRow, CueRow } from "./timeline";

const now = new Date("2026-01-01T12:00:00Z");
const at = (secAgo: number) => new Date(now.getTime() - secAgo * 1000).toISOString();

const brk = (p: Partial<BreakRow>): BreakRow => ({
  id: 1, break_uid: "b", kind: "splice_insert", event_id: 103, segmentation_type_id: null, segmentation_type_name: null,
  status: "completed", start_at: at(200), end_at: at(140), planned_seconds: 60, actual_seconds: 60, end_reason: "cue_in", ...p,
});
const cue = (p: Partial<CueRow>): CueRow => ({
  id: 1, event_uid: "c", received_at: at(204), splice_time: at(200), summary: "", is_out: true, crc_ok: true,
  command: "splice_insert", event_id: 103, segmentation_type_id: null, decoded: {}, raw_hex: "", ...p,
});

describe("matchBreak", () => {
  const breaks = [brk({ id: 1 }), brk({ id: 2, event_id: 104, start_at: at(100), end_at: at(40) })];
  it("matches a cue-out to the break it started", () => expect(matchBreak(cue({}), breaks)?.id).toBe(1));
  it("matches a cue-in to the break it ended", () =>
    expect(matchBreak(cue({ is_out: false, splice_time: at(141) }), breaks)?.id).toBe(1));
  it("needs the same event id", () => expect(matchBreak(cue({ event_id: 999 }), breaks)).toBeNull());
  it("needs the times to be close", () => expect(matchBreak(cue({ splice_time: at(500) }), breaks)).toBeNull());
  it("ignores cues without an event", () => expect(matchBreak(cue({ event_id: null }), breaks)).toBeNull());
});

describe("finding", () => {
  it.each([
    ["open break", [brk({ status: "open", start_at: at(42), end_at: null })], [], "live", "Ad break on air: event 103, 0:42 of 1:00"],
    ["open break overrunning", [brk({ status: "open", start_at: at(120), end_at: null })], [], "warn",
      "Ad break (event 103) is 1:00 past its planned 1:00 and no end cue has arrived"],
    ["break in pre-roll", [brk({ status: "open", start_at: new Date(now.getTime() + 3000).toISOString(), end_at: null })], [], "live",
      "Ad break (event 103) starts in 0:03"],
    ["last completed", [brk({})], [cue({})], "ok", "Last ad break ended 2 min ago and lasted 1:00 (planned 1:00)"],
    ["timer ended", [brk({ end_reason: "duration_elapsed" })], [cue({})], "ok",
      "Last ad break ended 2 min ago and lasted 1:00 (planned 1:00), ended on its timer with no end cue"],
    ["superseded", [brk({ end_reason: "superseded" })], [cue({})], "warn",
      "Last ad break ended 2 min ago and lasted 1:00 (planned 1:00), ended: superseded"],
    ["damaged cues", [brk({})], [cue({ crc_ok: false })], "warn", "1 damaged cue (checksum failed) in this window"],
    ["nothing", [], [], "quiet", "No cues in this window yet"],
    ["only program markers", [brk({ kind: "segmentation", segmentation_type_id: 0x10 })], [cue({}), cue({ id: 2 })], "ok",
      "2 cues in this window, no ad breaks"],
  ] as const)("%s", (_n, breaks, cues, tone, text) => {
    expect(finding([...breaks], [...cues], now)).toEqual({ tone, text });
  });
});
