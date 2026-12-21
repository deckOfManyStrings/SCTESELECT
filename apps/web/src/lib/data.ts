// Server-side reads. Everything goes through the user's session, so RLS
// decides what comes back.

import { redirect } from "next/navigation";
import { createClient } from "./supabase/server";
import type { BreakRow, CueRow } from "./timeline";

export interface Session {
  userId: string;
  email: string;
  orgs: { id: string; name: string; role: string }[];
}

/** The signed-in user and their organizations. Redirects to /login when
 *  signed out and to /welcome when the user has no organization yet. */
export async function requireSession(opts: { allowNoOrg?: boolean } = {}): Promise<Session> {
  const supabase = await createClient();
  const { data: auth } = await supabase.auth.getUser();
  if (!auth.user) redirect("/login");
  const { data: rows } = await supabase
    .from("members")
    .select("role, organizations(id, name)")
    .eq("user_id", auth.user.id)
    .order("created_at");
  const orgs = (rows ?? [])
    .filter((r) => r.organizations)
    .map((r) => ({ id: r.organizations!.id, name: r.organizations!.name, role: r.role }));
  if (orgs.length === 0 && !opts.allowNoOrg) redirect("/welcome");
  return { userId: auth.user.id, email: auth.user.email ?? "", orgs };
}

export type FeedOverview = {
  feed_id: string;
  org_id: string;
  name: string;
  enabled: boolean;
  agent_id: string | null;
  agent_name: string | null;
  agent_last_heartbeat: string | null;
  agent_status: unknown;
  last_cue_at: string | null;
  last_cue_summary: string | null;
  cues_last_hour: number;
};

export async function feedOverview(): Promise<FeedOverview[]> {
  const supabase = await createClient();
  const { data, error } = await supabase.rpc("feed_overview");
  if (error) throw new Error(`feed_overview: ${error.message}`);
  return (data ?? []) as FeedOverview[];
}

export const CUE_COLUMNS =
  "id, event_uid, received_at, splice_time, summary, is_out, crc_ok, command, event_id, segmentation_type_id, decoded, raw_hex";
export const BREAK_COLUMNS =
  "id, break_uid, kind, event_id, segmentation_type_id, segmentation_type_name, status, start_at, end_at, planned_seconds, actual_seconds, end_reason";

/** How far back the feed view loads (the longest timeline window). */
export const HISTORY_HOURS = 2;

export interface FeedDetail {
  feed: FeedOverview;
  cues: CueRow[];
  breaks: BreakRow[];
  since: string;
}

export async function feedDetail(feedId: string): Promise<FeedDetail | null> {
  const supabase = await createClient();
  const overview = (await feedOverview()).find((f) => f.feed_id === feedId);
  if (!overview) return null;
  const since = new Date(Date.now() - HISTORY_HOURS * 3600_000).toISOString();
  const [cues, breaks] = await Promise.all([
    supabase
      .from("cue_events")
      .select(CUE_COLUMNS)
      .eq("feed_id", feedId)
      .gte("received_at", since)
      .order("received_at", { ascending: false })
      .limit(1000),
    // Breaks still open, or that ended inside the window.
    supabase
      .from("breaks")
      .select(BREAK_COLUMNS)
      .eq("feed_id", feedId)
      .or(`end_at.gte.${since},status.eq.open`)
      .order("start_at", { ascending: false })
      .limit(500),
  ]);
  if (cues.error) throw new Error(`cue_events: ${cues.error.message}`);
  if (breaks.error) throw new Error(`breaks: ${breaks.error.message}`);
  return { feed: overview, cues: cues.data as CueRow[], breaks: breaks.data as BreakRow[], since };
}
