import { describe, expect, it } from "vitest";
import { describeCue, flattenFields, type DecodedCue } from "./cues";
import { formatAgo, formatDuration, formatLead, hexLines } from "./format";
import { feedReport, feedStatus } from "./status";
import { layoutTimeline, type BreakRow, type CueRow } from "./timeline";

// From testdata/scte-loop-skeleton.golden.json (the agent's real output).
const cueOut: DecodedCue = {
  pid: 496,
  received_at: "2026-01-01T00:00:56.199Z",
  command: "splice_insert",
  command_type: 5,
  crc_ok: true,
  pts_adjustment: 0,
  tier: 4095,
  splice_time_pts: 5532000,
  splice_time: "2026-01-01T00:01:00.765Z",
  splice_insert: {
    event_id: 101, cancel: false, out_of_network: true, program_splice: true, immediate: false,
    duration_seconds: 60, auto_return: true, unique_program_id: 1, avail_num: 1, avails_expected: 3,
  },
  raw_hex: "fc302500000000000000fff01405000000657feffe00546960fe005265c00001010300001e1310eb",
};
const programStart: DecodedCue = {
  pid: 496, received_at: "2026-01-01T00:00:01Z", command: "time_signal", command_type: 6, crc_ok: true,
  pts_adjustment: 0, tier: 4095, splice_time_pts: 582000,
  segmentations: [{ event_id: 1, cancel: false, type_id: 16, type_name: "Program Start", duration_seconds: 600,
    upid_type: 9, upid: "SCTESELECT-TEST-PROGRAM", segment_num: 1, segments_expected: 1 }],
  raw_hex: "fc30",
};

describe("describeCue", () => {
  const cases: [string, DecodedCue, Partial<ReturnType<typeof describeCue>>][] = [
    ["ad break start", cueOut, { title: "Ad break started", detail: "planned 1:00, returns by itself", eventLabel: "event 101", kind: "ad", problem: null }],
    ["ad break end", { ...cueOut, splice_insert: { ...cueOut.splice_insert!, out_of_network: false, duration_seconds: undefined } },
      { title: "Ad break ended", detail: "", kind: "ad" }],
    ["cancel", { ...cueOut, splice_insert: { ...cueOut.splice_insert!, cancel: true } }, { title: "Ad break cancelled" }],
    ["immediate cue-out", { ...cueOut, splice_insert: { ...cueOut.splice_insert!, immediate: true, duration_seconds: undefined } },
      { title: "Ad break started", detail: "right away" }],
    ["program start", programStart, { title: "Program started", detail: "10:00 · SCTESELECT-TEST-PROGRAM", kind: "program", eventLabel: "event 1" }],
    ["placement opportunity", { ...programStart, segmentations: [{ ...programStart.segmentations![0], type_id: 0x34, upid: undefined, duration_seconds: 120 }] },
      { title: "Ad slot started (provider)", detail: "2:00", kind: "ad" }],
    ["unknown segmentation type falls back to its name", { ...programStart, segmentations: [{ ...programStart.segmentations![0], type_id: 0x02, type_name: "Private" }] },
      { title: "Private", kind: "other" }],
    ["heartbeat", { ...cueOut, command: "splice_null", splice_insert: undefined }, { title: "Heartbeat", eventLabel: "" }],
    ["bad checksum is flagged", { ...cueOut, crc_ok: false }, { problem: "Checksum failed: the cue may be damaged" }],
    ["unreadable", { ...cueOut, command: "private_command", splice_insert: undefined, error: "unsupported" },
      { title: "Private command", problem: "Could not be fully read (unsupported)" }],
  ];
  it.each(cases)("%s", (_name, cue, want) => {
    expect(describeCue(cue)).toMatchObject(want);
  });
});

describe("flattenFields", () => {
  it("flattens nested fields and skips raw hex", () => {
    const rows = flattenFields(programStart);
    expect(rows).toContainEqual(["segmentations.0.upid", "SCTESELECT-TEST-PROGRAM"]);
    expect(rows).toContainEqual(["tier", "4095"]);
    expect(rows.find(([k]) => k === "raw_hex")).toBeUndefined();
  });
});

describe("format", () => {
  it.each([
    [0, "0:00"], [59.6, "1:00"], [60, "1:00"], [61.5, "1:02"], [600, "10:00"], [3725, "1:02:05"], [-3, "0:00"],
  ])("formatDuration(%s) = %s", (s, want) => expect(formatDuration(s)).toBe(want));

  const now = new Date("2026-01-01T12:00:00Z");
  it.each([
    [1, "just now"], [12, "12s ago"], [60 * 4, "4 min ago"], [3600 * 2, "2 h ago"], [86400 * 3, "3 days ago"],
  ])("formatAgo(%s s) = %s", (s, want) => expect(formatAgo(new Date(now.getTime() - s * 1000), now)).toBe(want));

  it("formatLead", () => {
    expect(formatLead(3.64)).toBe("in 3.6 s");
    expect(formatLead(-2)).toBe("2.0 s ago");
  });
  it("hexLines groups bytes", () => {
    expect(hexLines("fc3025", 2)).toEqual(["fc 30", "25"]);
  });
});

describe("feedStatus", () => {
  const now = new Date("2026-01-01T12:00:00Z");
  const fresh = new Date(now.getTime() - 5000).toISOString();
  const stale = new Date(now.getTime() - 120_000).toISOString();
  const report = (connected: boolean) => ({ feed_id: "f", input_connected: connected });
  it.each([
    ["disabled", { enabled: false, agentName: "A", lastHeartbeat: fresh, report: report(true) }, "disabled"],
    ["no agent", { enabled: true, agentName: null, lastHeartbeat: null, report: null }, "no-agent"],
    ["never connected", { enabled: true, agentName: "A", lastHeartbeat: null, report: null }, "offline"],
    ["stale heartbeat", { enabled: true, agentName: "A", lastHeartbeat: stale, report: report(true) }, "offline"],
    ["online, no input", { enabled: true, agentName: "A", lastHeartbeat: fresh, report: report(false) }, "no-input"],
    ["online, feed missing from report", { enabled: true, agentName: "A", lastHeartbeat: fresh, report: null }, "no-input"],
    ["live", { enabled: true, agentName: "A", lastHeartbeat: fresh, report: report(true) }, "live"],
  ] as const)("%s", (_n, args, key) => {
    expect(feedStatus({ ...args, now }).key).toBe(key);
  });

  it("feedReport finds the feed in the heartbeat status", () => {
    const status = { feeds: [{ feed_id: "a", input_connected: false }, { feed_id: "b", input_connected: true }] };
    expect(feedReport(status, "b")?.input_connected).toBe(true);
    expect(feedReport(status, "c")).toBeNull();
    expect(feedReport(null, "a")).toBeNull();
    expect(feedReport({ feeds: "nope" }, "a")).toBeNull();
  });
});

describe("layoutTimeline", () => {
  const start = new Date("2026-01-01T10:00:00Z");
  const end = new Date("2026-01-01T12:00:00Z");
  const brk = (id: number, s: string, e: string | null, extra: Partial<BreakRow> = {}): BreakRow => ({
    id, break_uid: `b${id}`, kind: "splice_insert", event_id: id, segmentation_type_id: null, segmentation_type_name: null,
    status: e ? "completed" : "open", start_at: s, end_at: e, planned_seconds: 60, actual_seconds: null, end_reason: null, ...extra,
  });
  const cue = (id: number, t: string, crc = true): CueRow => ({
    id, event_uid: `c${id}`, received_at: t, splice_time: t, summary: "", is_out: true, crc_ok: crc, command: "splice_insert",
    event_id: 1, segmentation_type_id: null, decoded: {}, raw_hex: "",
  });

  const layout = layoutTimeline({
    start, end, width: 1200, stepMinutes: 30, formatTime: (d) => d.toISOString().slice(11, 16),
    breaks: [
      brk(1, "2026-01-01T11:00:00Z", "2026-01-01T11:01:00Z"),
      brk(2, "2026-01-01T11:59:00Z", null),
      brk(3, "2026-01-01T09:00:00Z", "2026-01-01T09:30:00Z"), // entirely before: dropped
      brk(4, "2026-01-01T09:50:00Z", "2026-01-01T10:10:00Z", { kind: "segmentation", segmentation_type_id: 0x10 }),
      brk(5, "2026-01-01T11:30:00Z", "2026-01-01T11:30:00.5Z", { status: "cancelled" }),
    ],
    cues: [cue(10, "2026-01-01T11:00:00Z"), cue(11, "2026-01-01T09:00:00Z"), cue(12, "2026-01-01T11:30:00Z", false)],
  });

  it("places a completed break at its times", () => {
    const b = layout.bars.find((b) => b.id === 1)!;
    expect(b.x).toBeCloseTo(600);
    expect(b.width).toBeCloseTo(10);
    expect(b.lane).toBe("ad");
  });
  it("runs an open break to now", () => {
    const b = layout.bars.find((b) => b.id === 2)!;
    expect(b.open).toBe(true);
    expect(b.x + b.width).toBeCloseTo(1200);
  });
  it("drops breaks outside the window and clips ones that started before it", () => {
    expect(layout.bars.find((b) => b.id === 3)).toBeUndefined();
    const b = layout.bars.find((b) => b.id === 4)!;
    expect(b).toMatchObject({ x: 0, clippedStart: true, lane: "program" });
  });
  it("keeps very short breaks visible", () => {
    expect(layout.bars.find((b) => b.id === 5)!.width).toBe(3);
  });
  it("places cue ticks and flags bad checksums", () => {
    expect(layout.ticks.map((t) => t.id)).toEqual([10, 12]);
    expect(layout.ticks.find((t) => t.id === 12)!.problem).toBe(true);
  });
  it("labels the axis on the step", () => {
    expect(layout.axis.map((a) => a.label)).toEqual(["10:00", "10:30", "11:00", "11:30", "12:00"]);
  });
  it("widens the axis step when labels would collide", () => {
    // 240 px for 2 h: 5-minute labels would be 10 px apart; 30 min gives 60 px.
    const narrow = layoutTimeline({ start, end, width: 240, stepMinutes: 5, formatTime: (d) => d.toISOString().slice(11, 16), breaks: [], cues: [] });
    const gaps = narrow.axis.slice(1).map((a, i) => a.x - narrow.axis[i].x);
    expect(Math.min(...gaps)).toBeGreaterThanOrEqual(56);
    expect(narrow.axis.map((a) => a.label)).toEqual(["10:00", "10:30", "11:00", "11:30", "12:00"]);
  });
});
