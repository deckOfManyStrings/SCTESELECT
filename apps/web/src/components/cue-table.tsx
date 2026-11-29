"use client";

import { describeCue, type DecodedCue } from "@/lib/cues";
import { formatClock, formatDuration } from "@/lib/format";
import { matchBreak } from "@/lib/monitor";
import type { BreakRow, CueRow } from "@/lib/timeline";

/** Cues newest first, in plain language. A row is one button: click or
 *  Enter opens the detail panel. */
export function CueTable(props: {
  cues: CueRow[];
  breaks: BreakRow[];
  fresh: Set<number>;
  selectedId: number | null;
  onSelect: (id: number) => void;
  mounted: boolean;
}) {
  const { cues, breaks, fresh, selectedId, onSelect, mounted } = props;
  if (cues.length === 0) {
    return (
      <div className="flex h-[168px] flex-col items-start justify-center gap-1 border-t border-rule px-1 text-[13px]">
        <p className="text-ink">No cues in this window yet.</p>
        <p className="text-muted">They appear here the moment the agent decodes one, without refreshing.</p>
      </div>
    );
  }
  return (
    <table className="w-full table-fixed border-collapse text-[13px]">
      <caption className="sr-only">Cues, newest first</caption>
      <thead>
        <tr className="text-left text-[12px] text-muted">
          <th scope="col" className="w-[92px] pb-2 font-normal">Time</th>
          <th scope="col" className="pb-2 font-normal">What happened</th>
          <th scope="col" className="hidden w-[140px] pb-2 font-normal md:table-cell">Length</th>
          <th scope="col" className="hidden w-[96px] pb-2 text-right font-normal sm:table-cell">Event</th>
        </tr>
      </thead>
      <tbody>
        {cues.map((c) => {
          const d = describeCue(c.decoded as DecodedCue);
          const b = matchBreak(c, breaks);
          const length = lengthText(d.title, c, b);
          const when = new Date(c.splice_time ?? c.received_at);
          const selected = c.id === selectedId;
          return (
            <tr
              key={c.id}
              data-cue-uid={c.event_uid}
              className={`h-[42px] border-t border-rule ${fresh.has(c.id) ? "row-arrive" : ""} ${selected ? "bg-raised" : "hover:bg-raised/60"}`}
            >
              <td className="text-muted">{mounted ? formatClock(when) : " "}</td>
              <td className="truncate pr-3">
                <button
                  type="button"
                  onClick={() => onSelect(c.id)}
                  aria-expanded={selected}
                  className={`max-w-full truncate text-left ${selected ? "selected-line" : ""}`}
                >
                  <span className={d.kind === "ad" ? "font-semibold text-ink" : "text-ink"}>{d.title}</span>
                  {d.detail && <span className="text-muted"> · {d.detail}</span>}
                  {d.problem && (
                    <span className="ml-2 rounded-full bg-[var(--pill-negative-bg)] px-2 py-0.5 text-[11px] font-medium text-[var(--pill-negative-ink)]">
                      {d.problem.startsWith("Checksum") ? "Damaged" : "Unreadable"}
                    </span>
                  )}
                </button>
              </td>
              <td className="hidden text-muted md:table-cell">{length}</td>
              <td className="hidden text-right text-muted sm:table-cell">{c.event_id ?? "—"}</td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

function lengthText(title: string, c: CueRow, b: BreakRow | null): string {
  if (!b) return "—";
  if (!c.is_out) {
    return b.actual_seconds != null ? `lasted ${formatDuration(b.actual_seconds)}` : "—";
  }
  if (b.status === "open") return "on air";
  if (b.status === "cancelled") return "cancelled";
  if (title.endsWith("started") && b.actual_seconds != null) return `lasted ${formatDuration(b.actual_seconds)}`;
  return "—";
}
