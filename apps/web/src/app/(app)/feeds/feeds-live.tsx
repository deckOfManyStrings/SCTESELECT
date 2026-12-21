"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { StatusLight } from "@/components/status-light";
import type { FeedOverview } from "@/lib/data";
import { formatAgo } from "@/lib/format";
import { feedReport, feedStatus } from "@/lib/status";
import { getBrowserClient } from "@/lib/supabase/client";
import { useNow } from "@/lib/use-now";

const REFRESH_MS = 10_000;

/** The feeds list. Re-reads the overview every 10 s (status lights follow
 *  the agent's 10 s heartbeat) and immediately when a new cue lands. */
export function FeedsLive({ initial }: { initial: FeedOverview[] }) {
  const [feeds, setFeeds] = useState(initial);
  const now = useNow();

  useEffect(() => {
    const supabase = getBrowserClient();
    let stopped = false;
    const reload = async () => {
      const { data } = await supabase.rpc("feed_overview");
      if (!stopped && data) setFeeds(data as FeedOverview[]);
    };
    const timer = setInterval(reload, REFRESH_MS);
    const ch = supabase
      .channel("feeds-list")
      .on("postgres_changes", { event: "INSERT", schema: "public", table: "cue_events" }, () => void reload())
      .subscribe();
    return () => {
      stopped = true;
      clearInterval(timer);
      supabase.removeChannel(ch);
    };
  }, []);

  if (feeds.length === 0) {
    return (
      <div className="mt-8 max-w-[560px] rounded-[6px] bg-surface p-6">
        <h2 className="text-[16px] font-semibold">No feeds yet</h2>
        <p className="mt-2 text-muted">
          A feed appears here once an agent is set up for this workspace and a feed is assigned to it. Adding
          agents and feeds from this screen is coming soon; for now an admin sets them up in Supabase (see the
          README, “Deploy”).
        </p>
      </div>
    );
  }

  return (
    <ul className="mt-6 flex flex-col" aria-label="Feeds">
      {feeds.map((f) => {
        const report = feedReport(f.agent_status, f.feed_id);
        const st = now
          ? feedStatus({ enabled: f.enabled, agentName: f.agent_name, lastHeartbeat: f.agent_last_heartbeat, report, now })
          : null;
        return (
          <li key={f.feed_id} className="border-t border-rule first:border-t-0">
            <Link
              href={`/feeds/${f.feed_id}`}
              className="grid grid-cols-[132px_1fr] items-start gap-x-6 gap-y-1 px-2 py-4 hover:bg-raised/60 sm:grid-cols-[148px_minmax(0,1fr)_200px]"
            >
              <span className="pt-0.5">
                <StatusLight status={st?.key ?? null} label={st?.label ?? "Checking…"} />
              </span>
              <span className="min-w-0">
                <span className="block text-[16px] font-semibold text-ink">{f.name}</span>
                <span className="mt-1 block truncate text-muted">
                  {f.last_cue_at && now ? (
                    <>
                      Last cue {formatAgo(new Date(f.last_cue_at), now)}:{" "}
                      <span className="text-ink">{f.last_cue_summary || "—"}</span>
                    </>
                  ) : (
                    "No cues received yet"
                  )}
                </span>
                <span className="mt-0.5 block text-[12px] text-muted">{st?.detail ?? " "}</span>
              </span>
              <span className="col-start-2 text-muted sm:col-start-auto sm:text-right">
                <span className="text-[20px] font-semibold text-ink">{f.cues_last_hour}</span>{" "}
                cue{f.cues_last_hour === 1 ? "" : "s"} in the last hour
              </span>
            </Link>
          </li>
        );
      })}
    </ul>
  );
}
