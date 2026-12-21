"use client";

import { useEffect, useRef, useState } from "react";
import { describeCue, flattenFields, type DecodedCue } from "@/lib/cues";
import { formatClock, formatDuration, hexLines } from "@/lib/format";
import { matchBreak } from "@/lib/monitor";
import type { BreakRow, CueRow } from "@/lib/timeline";

const ADVANCED_KEY = "scte.advanced";

/** Detail of one cue: plain facts first; every decoded field and the raw
 *  bytes behind the Advanced toggle (remembered in this browser). */
export function CuePanel(props: { cue: CueRow; breaks: BreakRow[]; now: Date | null; onClose: () => void }) {
  const { cue, breaks, now, onClose } = props;
  const decoded = cue.decoded as DecodedCue;
  const d = describeCue(decoded);
  const b = matchBreak(cue, breaks);
  // Only ever rendered in the browser (after a click), so storage is safe here.
  const [advanced, setAdvanced] = useState(() => {
    try {
      return localStorage.getItem(ADVANCED_KEY) === "1";
    } catch {
      return false; // storage blocked: default off
    }
  });
  const [copied, setCopied] = useState(false);
  const closeRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    closeRef.current?.focus();
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [cue.id, onClose]);

  const toggle = (v: boolean) => {
    setAdvanced(v);
    try {
      localStorage.setItem(ADVANCED_KEY, v ? "1" : "0");
    } catch {
      /* ignore */
    }
  };

  const received = new Date(decoded.received_at ?? cue.received_at);
  const splice = cue.splice_time ? new Date(cue.splice_time) : null;
  const si = decoded.splice_insert;
  const seg = decoded.segmentations?.[0];

  const facts: [string, string][] = [];
  if (now) {
    const lead = splice ? (splice.getTime() - received.getTime()) / 1000 : 0;
    facts.push([
      "Takes effect",
      splice
        ? `${formatClock(splice)} (${Math.abs(lead).toFixed(1)} s ${lead >= 0 ? "after it arrived" : "before it arrived"})`
        : `${formatClock(received)}, right away`,
    ]);
    facts.push(["Arrived", formatClock(received)]);
  }
  if (si && !si.cancel) {
    if (si.duration_seconds != null) facts.push(["Planned length", `${formatDuration(si.duration_seconds)}${si.auto_return ? ", returns to the program by itself" : ", waits for an end cue"}`]);
    if (si.avails_expected > 0) facts.push(["Ad slot", `${si.avail_num} of ${si.avails_expected}`]);
  }
  if (seg) {
    facts.push(["Marker", seg.type_name]);
    if (seg.duration_seconds != null) facts.push(["Planned length", formatDuration(seg.duration_seconds)]);
    if (seg.upid) facts.push(["Content ID", seg.upid]);
    if (seg.segments_expected > 1) facts.push(["Segment", `${seg.segment_num} of ${seg.segments_expected}`]);
  }
  if (d.eventLabel) facts.push(["Event", d.eventLabel.replace("event ", "")]);
  if (b) {
    const state =
      b.status === "open" && now
        ? `still open, ${formatDuration((now.getTime() - new Date(b.start_at).getTime()) / 1000)} so far`
        : b.status === "cancelled"
          ? "cancelled"
          : `lasted ${b.actual_seconds != null ? formatDuration(b.actual_seconds) : "—"}${b.end_reason === "duration_elapsed" ? ", ended on its timer (no end cue)" : ""}`;
    facts.push(["This break", state]);
  }
  facts.push(["Check", d.problem ?? "Checksum OK"]);

  const rows = flattenFields(decoded);

  return (
    <aside
      aria-label="Cue details"
      className="fixed inset-x-0 bottom-0 z-30 max-h-[80vh] overflow-y-auto border-t border-border bg-surface shadow-[var(--shadow)] sm:inset-x-auto sm:right-0 sm:top-0 sm:max-h-none sm:w-[400px] sm:border-l sm:border-t-0"
    >
      <div className="sticky top-0 flex items-start justify-between gap-4 bg-surface px-6 pb-3 pt-5">
        <div>
          <h2 className="text-[16px] font-semibold">{d.title}</h2>
          {d.detail && <p className="mt-0.5 text-muted">{d.detail}</p>}
        </div>
        <button ref={closeRef} type="button" onClick={onClose} aria-label="Close details" className="-mr-2 h-8 w-8 rounded-full text-muted hover:bg-raised hover:text-ink">
          ✕
        </button>
      </div>

      <dl className="grid grid-cols-[112px_1fr] gap-x-4 gap-y-2.5 px-6 pb-5">
        {facts.map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-muted">{k}</dt>
            <dd className={k === "Check" && d.problem ? "text-negative" : "text-ink"}>{v}</dd>
          </div>
        ))}
      </dl>

      <div className="border-t border-rule px-6 py-4">
        <label className="inline-flex cursor-pointer items-center gap-2 text-[13px]">
          <input type="checkbox" checked={advanced} onChange={(e) => toggle(e.target.checked)} className="h-4 w-4 accent-[var(--accent)]" />
          Advanced
        </label>
      </div>

      {advanced && (
        <div className="px-6 pb-8">
          <h3 className="mb-2 text-[12px] text-muted">Every decoded field</h3>
          <table className="w-full text-[12px]">
            <tbody>
              {rows.map(([k, v]) => (
                <tr key={k} className="border-t border-rule">
                  <th scope="row" className="py-1.5 pr-3 text-left align-top font-normal text-muted">{k}</th>
                  <td className="break-all py-1.5 text-right text-ink">{v}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <div className="mt-5 flex items-center justify-between">
            <h3 className="text-[12px] text-muted">Raw section ({cue.raw_hex.length / 2} bytes)</h3>
            <button
              type="button"
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(cue.raw_hex);
                  setCopied(true);
                  setTimeout(() => setCopied(false), 1500);
                } catch {
                  /* clipboard blocked */
                }
              }}
              className="h-7 rounded-full border border-control px-3 text-[12px] hover:bg-raised"
            >
              {copied ? "Copied" : "Copy hex"}
            </button>
          </div>
          <pre data-testid="raw-hex" className="mt-2 overflow-x-auto rounded-[6px] bg-raised p-3 font-mono text-[12px] leading-relaxed text-ink">
            <code>{hexLines(cue.raw_hex).join("\n")}</code>
          </pre>
        </div>
      )}
    </aside>
  );
}
