"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { CuePanel } from "@/components/cue-panel";
import { CueTable } from "@/components/cue-table";
import { StatusLight } from "@/components/status-light";
import { Timeline } from "@/components/timeline";
import type { FeedDetail } from "@/lib/data";
import { formatAgo, formatMbps } from "@/lib/format";
import { finding } from "@/lib/monitor";
import { feedReport, feedStatus, type AgentFeedReport } from "@/lib/status";
import { getBrowserClient } from "@/lib/supabase/client";
import type { BreakRow, CueRow } from "@/lib/timeline";
import { useNow } from "@/lib/use-now";

type Conn = "connecting" | "live" | "down";
const WINDOWS = [30, 120] as const;

export function FeedMonitor({ initial }: { initial: FeedDetail }) {
  const feedId = initial.feed.feed_id;
  const now = useNow();
  const [cues, setCues] = useState<CueRow[]>(initial.cues);
  const [breaks, setBreaks] = useState<BreakRow[]>(initial.breaks);
  const [fresh, setFresh] = useState<Set<number>>(new Set());
  const [selected, setSelected] = useState<number | null>(null);
  const [windowMin, setWindowMin] = useState<(typeof WINDOWS)[number]>(120);
  const [conn, setConn] = useState<Conn>("connecting");
  const [report, setReport] = useState<AgentFeedReport | null>(
    feedReport(initial.feed.agent_status, feedId),
  );
  const [heartbeat, setHeartbeat] = useState<string | null>(initial.feed.agent_last_heartbeat);
  const freshTimers = useRef(new Map<number, ReturnType<typeof setTimeout>>());

  const markFresh = useCallback((id: number) => {
    setFresh((s) => new Set(s).add(id));
    const t = setTimeout(() => {
      setFresh((s) => {
        const n = new Set(s);
        n.delete(id);
        return n;
      });
      freshTimers.current.delete(id);
    }, 2500);
    freshTimers.current.set(id, t);
  }, []);

  // Live data: new cues and break changes (RLS-filtered), and the agent's
  // live input stats on the private feed channel.
  useEffect(() => {
    const supabase = getBrowserClient();
    let cancelled = false;
    const db = supabase
      .channel(`feed-db:${feedId}`)
      .on(
        "postgres_changes",
        { event: "INSERT", schema: "public", table: "cue_events", filter: `feed_id=eq.${feedId}` },
        (p) => {
          const row = p.new as CueRow;
          setCues((cs) => (cs.some((c) => c.id === row.id) ? cs : [row, ...cs]));
          markFresh(row.id);
        },
      )
      .on(
        "postgres_changes",
        { event: "*", schema: "public", table: "breaks", filter: `feed_id=eq.${feedId}` },
        (p) => {
          const row = p.new as BreakRow;
          if (!row?.id) return;
          setBreaks((bs) => [row, ...bs.filter((b) => b.id !== row.id)]);
        },
      )
      .subscribe((status) => {
        if (cancelled) return;
        setConn(status === "SUBSCRIBED" ? "live" : status === "CHANNEL_ERROR" || status === "TIMED_OUT" || status === "CLOSED" ? "down" : "connecting");
      });

    let stats: ReturnType<typeof supabase.channel> | undefined;
    supabase.realtime.setAuth().then(() => {
      if (cancelled) return;
      stats = supabase
        .channel(`feed:${feedId}`, { config: { private: true } })
        .on("broadcast", { event: "stats" }, ({ payload }) => {
          const p = payload as AgentFeedReport & { at?: string };
          setReport(p);
          if (p.at) setHeartbeat(p.at);
        })
        .subscribe();
    });

    const timers = freshTimers.current;
    return () => {
      cancelled = true;
      supabase.removeChannel(db);
      if (stats) supabase.removeChannel(stats);
      for (const t of timers.values()) clearTimeout(t);
    };
  }, [feedId, markFresh]);

  // Keep only the loaded window (2 h) in memory.
  const windowStart = now ? now.getTime() - 120 * 60_000 : 0;
  const visibleCues = useMemo(
    () => cues.filter((c) => !now || new Date(c.splice_time ?? c.received_at).getTime() >= windowStart),
    [cues, now, windowStart],
  );

  const status = now
    ? feedStatus({ enabled: initial.feed.enabled, agentName: initial.feed.agent_name, lastHeartbeat: heartbeat, report, now })
    : null;
  const shownCues = useMemo(() => {
    if (!now) return visibleCues;
    const from = now.getTime() - windowMin * 60_000;
    return visibleCues.filter((c) => new Date(c.splice_time ?? c.received_at).getTime() >= from);
  }, [visibleCues, windowMin, now]);
  const shownBreaks = useMemo(() => {
    if (!now) return breaks;
    const from = now.getTime() - windowMin * 60_000;
    return breaks.filter((b) => b.status === "open" || (b.end_at && new Date(b.end_at).getTime() >= from));
  }, [breaks, windowMin, now]);
  const find = now ? finding(shownBreaks, shownCues, now) : null;
  const selectedCue = cues.find((c) => c.id === selected) ?? null;
  const srt = report?.srt;

  return (
    <div className="px-6 pb-16 pt-6 sm:px-8">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <Link href="/feeds" className="text-muted hover:text-ink">
          ← Feeds
        </Link>
        <h1 className="text-[26px] font-semibold leading-tight tracking-[-0.01em]">{initial.feed.name}</h1>
        {status ? <StatusLight status={status.key} label={status.label} /> : <StatusLight status={null} label="Checking…" />}
      </div>

      <dl className="mt-4 flex flex-wrap gap-x-8 gap-y-2 text-[13px]" aria-label="Live input">
        <Stat label="Input" value={srt ? `${formatMbps(srt.mbps_recv)} Mb/s` : "—"} />
        <Stat label="Lost packets" value={srt?.packets_lost != null ? String(srt.packets_lost) : "—"} warn={!!srt?.packets_lost} />
        <Stat label="Retransmitted" value={srt?.packets_retransmitted != null ? String(srt.packets_retransmitted) : "—"} />
        <Stat label="Dropped" value={srt?.packets_dropped != null ? String(srt.packets_dropped) : "—"} warn={!!srt?.packets_dropped} />
        <Stat label="Round trip" value={srt?.rtt_ms != null ? `${srt.rtt_ms.toFixed(0)} ms` : "—"} />
        <Stat label="Receivers" value={report?.receivers != null ? String(report.receivers) : "—"} />
        <div className="text-muted">
          {heartbeat && now ? `Agent ${initial.feed.agent_name ?? ""} reported ${formatAgo(new Date(heartbeat), now)}, every 10 s` : status?.detail}
        </div>
      </dl>

      <section aria-labelledby="tl-h" className="mt-8 rounded-[6px] bg-surface px-5 pb-4 pt-4">
        <div className="mb-3 flex flex-wrap items-baseline justify-between gap-3">
          <div className="min-w-0">
            <h2 id="tl-h" className="text-[16px] font-semibold">
              {windowMin === 120 ? "Last 2 hours" : "Last 30 minutes"}
            </h2>
            <p
              data-testid="finding"
              className={`mt-0.5 text-[13px] ${find?.tone === "warn" ? "text-[var(--warning)]" : find?.tone === "live" ? "text-ink" : "text-muted"}`}
            >
              {find?.text ?? " "}
            </p>
          </div>
          <div role="group" aria-label="Time window" className="flex gap-4">
            {WINDOWS.map((w) => (
              <button
                key={w}
                type="button"
                aria-pressed={windowMin === w}
                onClick={() => setWindowMin(w)}
                className={`pb-1 text-[13px] ${windowMin === w ? "selected-line text-ink" : "text-muted hover:text-ink"}`}
              >
                {w === 30 ? "30 min" : "2 h"}
              </button>
            ))}
          </div>
        </div>
        <Timeline
          breaks={shownBreaks}
          cues={shownCues}
          windowMinutes={windowMin}
          now={now}
          selectedCueId={selected}
          onSelectCue={setSelected}
          onSelectBreak={(b) => {
            const c = shownCues.find((c) => c.event_id === b.event_id && c.is_out);
            if (c) setSelected(c.id);
          }}
        />
      </section>

      <section aria-labelledby="cues-h" className="mt-8">
        <div className="mb-3 flex items-baseline justify-between gap-4">
          <h2 id="cues-h" className="text-[16px] font-semibold">
            Cues <span className="font-normal text-muted">{shownCues.length}</span>
          </h2>
          <p className="text-[12px] text-muted" aria-live="polite">
            {conn === "live" ? "Updating live" : conn === "connecting" ? "Connecting…" : "Live updates paused, reconnecting"}
          </p>
        </div>
        <CueTable cues={shownCues} breaks={breaks} fresh={fresh} selectedId={selected} onSelect={(id) => setSelected((s) => (s === id ? null : id))} mounted={now !== null} />
      </section>

      {selectedCue && <CuePanel cue={selectedCue} breaks={breaks} now={now} onClose={() => setSelected(null)} />}
    </div>
  );
}

function Stat({ label, value, warn }: { label: string; value: string; warn?: boolean }) {
  return (
    <div className="flex items-baseline gap-2">
      <dt className="text-muted">{label}</dt>
      <dd className={`font-semibold ${warn ? "text-[var(--warning)]" : "text-ink"}`}>{value}</dd>
    </div>
  );
}
