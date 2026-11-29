"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { formatClock, formatDuration } from "@/lib/format";
import { breakKind, layoutTimeline, type BreakRow, type CueRow } from "@/lib/timeline";

const LANES = [
  { key: "ad", label: "Ad breaks" },
  { key: "program", label: "Program" },
  { key: "other", label: "Other markers" },
] as const;

const LABEL_W_WIDE = 108;
const LABEL_W_NARROW = 76;
const LANE_H = 36;
const BAR_H = 20;
const CUE_H = 28;
const AXIS_H = 22;

/** The break strip: every ad break and program segment in the window as a
 *  bar, every cue as a tick, and now at the right edge. */
export function Timeline(props: {
  breaks: BreakRow[];
  cues: CueRow[];
  windowMinutes: number;
  now: Date | null;
  selectedCueId: number | null;
  onSelectCue: (id: number) => void;
  onSelectBreak: (b: BreakRow) => void;
}) {
  const { breaks, cues, windowMinutes, now, selectedCueId } = props;
  const box = useRef<HTMLDivElement>(null);
  const [boxWidth, setBoxWidth] = useState(0);
  const LABEL_W = boxWidth < 520 ? LABEL_W_NARROW : LABEL_W_WIDE;
  const width = Math.max(0, boxWidth - LABEL_W - 4);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setBoxWidth(Math.floor(e.contentRect.width)));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const lanesInUse = useMemo(() => {
    const used = new Set(breaks.map((b) => breakKind(b)));
    return LANES.filter((l) => l.key !== "other" || used.has("other"));
  }, [breaks]);

  const layout = useMemo(() => {
    if (!now || width <= 0) return null;
    const end = now;
    const start = new Date(end.getTime() - windowMinutes * 60_000);
    return layoutTimeline({
      breaks, cues, start, end, width,
      stepMinutes: windowMinutes <= 30 ? 5 : 15,
      formatTime: (d) => formatClock(d, { seconds: false }),
    });
  }, [breaks, cues, now, width, windowMinutes]);

  const byId = useMemo(() => new Map(breaks.map((b) => [b.id, b])), [breaks]);
  const height = lanesInUse.length * LANE_H + CUE_H + AXIS_H;

  return (
    <div ref={box} className="w-full select-none">
      <svg width="100%" height={height} role="img" aria-label={`Timeline of the last ${windowMinutes} minutes: ${breaks.length} breaks, ${cues.length} cues`}>
        <defs>
          <pattern id="hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
            <rect width="6" height="6" fill="var(--ad)" opacity="0.18" />
            <line x1="0" y1="0" x2="0" y2="6" stroke="var(--ad)" strokeWidth="2" />
          </pattern>
        </defs>

        {lanesInUse.map((l, i) => (
          <text key={l.key} x={0} y={i * LANE_H + LANE_H / 2 + 4} fontSize="12" fill="var(--muted)">
            {LABEL_W === LABEL_W_NARROW && l.key === "other" ? "Other" : l.label}
          </text>
        ))}
        <text x={0} y={lanesInUse.length * LANE_H + CUE_H / 2 + 4} fontSize="12" fill="var(--muted)">
          Cues
        </text>

        <g transform={`translate(${LABEL_W},0)`}>
          {/* Faint time lines. */}
          {layout?.axis.map((a) => (
            <g key={a.x}>
              <rect x={a.x} y={0} width={1} height={height - AXIS_H} fill="var(--rule)" />
              <text x={a.x} y={height - 6} fontSize="11" fill="var(--muted)" textAnchor="middle">
                {a.label}
              </text>
            </g>
          ))}

          {layout?.bars.map((bar) => {
            const lane = lanesInUse.findIndex((l) => l.key === bar.lane);
            if (lane < 0) return null;
            const b = byId.get(bar.id)!;
            const y = lane * LANE_H + (LANE_H - BAR_H) / 2;
            const isAd = bar.lane === "ad";
            const fill = bar.cancelled ? "none" : bar.open ? "url(#hatch)" : isAd ? "var(--ad)" : "var(--program)";
            const label = bar.open ? "on air" : b.actual_seconds != null ? formatDuration(b.actual_seconds) : "";
            const title = `${isAd ? "Ad break" : b.segmentation_type_name ?? "Segment"}, event ${b.event_id}: ${
              bar.open ? "still open" : bar.cancelled ? "cancelled" : `lasted ${label}`
            }${b.planned_seconds != null ? `, planned ${formatDuration(b.planned_seconds)}` : ""}`;
            return (
              <g
                key={bar.id}
                role="button"
                tabIndex={0}
                aria-label={title}
                className="cursor-pointer outline-none [&:focus-visible>rect]:stroke-[var(--accent)]"
                onClick={() => props.onSelectBreak(b)}
                onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && props.onSelectBreak(b)}
              >
                <title>{title}</title>
                <rect
                  x={bar.x}
                  y={y}
                  width={bar.width}
                  height={BAR_H}
                  rx={4}
                  fill={fill}
                  stroke={bar.cancelled || bar.open ? "var(--ad)" : "transparent"}
                  strokeDasharray={bar.cancelled ? "3 3" : undefined}
                  strokeWidth={1}
                  opacity={isAd ? 1 : 0.55}
                />
                {bar.width > 44 && label && (
                  <text x={bar.x + 6} y={y + 14} fontSize="11" fontWeight={600} fill={bar.open || bar.cancelled ? "var(--text)" : "var(--ground)"}>
                    {label}
                  </text>
                )}
              </g>
            );
          })}

          {/* Cue ticks. */}
          {layout?.ticks.map((t) => {
            const y = lanesInUse.length * LANE_H + 6;
            const sel = t.id === selectedCueId;
            return (
              <rect
                key={t.id}
                x={t.x - (sel ? 1 : 0.5)}
                y={y}
                width={sel ? 2 : 1}
                height={CUE_H - 12}
                fill={sel ? "var(--accent)" : t.problem ? "var(--negative)" : "var(--text)"}
                className="cursor-pointer"
                onClick={() => props.onSelectCue(t.id)}
              />
            );
          })}

          {/* Now. */}
          {layout && (
            <rect x={layout.nowX - 1} y={0} width={1} height={height - AXIS_H} fill="var(--accent)" />
          )}
        </g>
      </svg>
    </div>
  );
}
