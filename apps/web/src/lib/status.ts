// Feed status light rules. Pure; unit-tested.

/** An agent counts as online when its last heartbeat is younger than this. */
export const ONLINE_WINDOW_MS = 30_000;

export type StatusKey = "live" | "no-input" | "offline" | "no-agent" | "disabled";

export interface FeedStatus {
  key: StatusKey;
  /** Short label next to the light: "Live" */
  label: string;
  /** One line of explanation: "Agent online, no signal" */
  detail: string;
}

export interface AgentFeedReport {
  feed_id: string;
  input_connected?: boolean;
  receivers?: number;
  srt?: {
    mbps_recv?: number;
    packets_received?: number;
    packets_lost?: number;
    packets_retransmitted?: number;
    packets_dropped?: number;
    rtt_ms?: number;
    latency_ms?: number;
  };
}

/** Finds this feed's entry in the agent's last heartbeat status. */
export function feedReport(agentStatus: unknown, feedId: string): AgentFeedReport | null {
  const feeds = (agentStatus as { feeds?: unknown } | null)?.feeds;
  if (!Array.isArray(feeds)) return null;
  const f = feeds.find((x) => (x as AgentFeedReport)?.feed_id === feedId);
  return (f as AgentFeedReport) ?? null;
}

export function feedStatus(args: {
  enabled: boolean;
  agentName: string | null;
  lastHeartbeat: string | null;
  report: AgentFeedReport | null;
  now: Date;
}): FeedStatus {
  const { enabled, agentName, lastHeartbeat, report, now } = args;
  if (!enabled) return { key: "disabled", label: "Off", detail: "This feed is turned off" };
  if (!agentName) return { key: "no-agent", label: "No agent", detail: "No agent is assigned to this feed" };
  const hb = lastHeartbeat ? new Date(lastHeartbeat) : null;
  if (!hb || now.getTime() - hb.getTime() > ONLINE_WINDOW_MS) {
    return {
      key: "offline",
      label: "Agent offline",
      detail: hb ? `"${agentName}" not heard from since ${hb.toLocaleString()}` : `"${agentName}" has never connected`,
    };
  }
  if (!report?.input_connected) {
    return { key: "no-input", label: "No input", detail: `"${agentName}" is online but receives no signal` };
  }
  return { key: "live", label: "Live", detail: `Receiving on "${agentName}"` };
}
