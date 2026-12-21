// agent-heartbeat: POST the agent's version and live status every ~10 s.
//
//   { "version", "hostname", "started_at", "feeds": [ { "feed_id", "input_connected", ... } ] }
//
// Updates agents.last_heartbeat / version / hostname / status and returns
// { server_time, config_version } so the agent knows when to refetch config.

import { authenticate, buildConfig, db, errorResponse, json, readJSON } from "../_shared/agent.ts";
import type { Json } from "../_shared/database.types.ts";

const MAX_BYTES = 64 * 1024;

Deno.serve(async (req) => {
  if (req.method !== "POST") return errorResponse(405, "use POST");
  const agent = await authenticate(req);
  if (agent instanceof Response) return agent;

  const body = await readJSON(req, MAX_BYTES);
  if (body instanceof Response) return body;
  if (typeof body !== "object" || body === null || Array.isArray(body)) {
    return errorResponse(400, "body must be a JSON object");
  }
  const b = body as Record<string, unknown>;
  const str = (v: unknown, max: number) => (typeof v === "string" ? v.slice(0, max) : null);

  const { error } = await db()
    .from("agents")
    .update({
      last_heartbeat: new Date().toISOString(),
      version: str(b.version, 100),
      hostname: str(b.hostname, 255),
      status: b as Json,
    })
    .eq("id", agent.id);
  if (error) {
    console.error(JSON.stringify({ msg: "heartbeat update failed", agent: agent.id, error: error.message }));
    return errorResponse(500, "could not record heartbeat");
  }

  let configVersion: string | null = null;
  try {
    const config = await buildConfig(agent);
    configVersion = config.config_version;
    await broadcastLiveStats(config.feeds.map((f) => f.id), b.feeds);
  } catch (e) {
    // The heartbeat itself was recorded; the rest is best effort.
    console.warn(JSON.stringify({ msg: "heartbeat extras failed", agent: agent.id, error: String(e) }));
  }
  return json({ server_time: new Date().toISOString(), config_version: configVersion });
});

// Sends each feed's live status (SRT stats etc.) to the private Realtime
// channel feed:<id>. Only members of the feed's organization can receive it
// (policy on realtime.messages). Only this agent's own feeds are sent.
async function broadcastLiveStats(ownFeeds: string[], reported: unknown): Promise<void> {
  if (!Array.isArray(reported)) return;
  const own = new Set(ownFeeds);
  const at = new Date().toISOString();
  const messages = reported
    .filter((f): f is Record<string, unknown> => typeof f === "object" && f !== null && own.has(String(f.feed_id)))
    .map((f) => ({ topic: `feed:${f.feed_id}`, event: "stats", payload: { ...f, at }, private: true }));
  if (messages.length === 0) return;
  const url = Deno.env.get("SUPABASE_URL")!;
  const key = Deno.env.get("SUPABASE_SERVICE_ROLE_KEY")!;
  const res = await fetch(`${url}/realtime/v1/api/broadcast`, {
    method: "POST",
    headers: { "content-type": "application/json", apikey: key, authorization: `Bearer ${key}` },
    body: JSON.stringify({ messages }),
    signal: AbortSignal.timeout(3000),
  });
  if (!res.ok) throw new Error(`broadcast returned ${res.status}: ${await res.text()}`);
}
