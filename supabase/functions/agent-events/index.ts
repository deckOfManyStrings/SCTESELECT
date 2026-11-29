// agent-events: POST a batch of events (cues, breaks, minute stats).
//
//   { "events": [ { "uid", "feed_id", "type", ... }, ... ] }   (max 500)
//
// Returns { accepted, duplicates, rejected: [{ uid, error }] }. Rejected
// events will never succeed (wrong feed, bad shape), so the agent drops
// them; any non-2xx response means "retry the whole batch later".
// Shape: packages/schema/agent-events.schema.json.

import { authenticate, db, errorResponse, json, readJSON } from "../_shared/agent.ts";

const MAX_EVENTS = 500;
const MAX_BYTES = 4 * 1024 * 1024;
const TYPES = new Set(["cue", "break_started", "break_completed", "break_cancelled", "feed_stats"]);
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

Deno.serve(async (req) => {
  if (req.method !== "POST") return errorResponse(405, "use POST");
  const agent = await authenticate(req);
  if (agent instanceof Response) return agent;

  const body = await readJSON(req, MAX_BYTES);
  if (body instanceof Response) return body;
  const events = (body as { events?: unknown })?.events;
  if (!Array.isArray(events)) return errorResponse(400, "body must be { events: [...] }");
  if (events.length > MAX_EVENTS) return errorResponse(413, `at most ${MAX_EVENTS} events per batch`);

  // Cheap shape checks here; the database function does the rest per event.
  const valid: unknown[] = [];
  const rejected: { uid: string | null; error: string }[] = [];
  for (const e of events) {
    const ev = e as Record<string, unknown>;
    const uid = typeof ev?.uid === "string" ? ev.uid : null;
    if (!uid || uid.length < 8 || uid.length > 64) {
      rejected.push({ uid, error: "uid must be a string of 8-64 characters" });
    } else if (typeof ev.type !== "string" || !TYPES.has(ev.type)) {
      rejected.push({ uid, error: `unknown type ${String(ev.type)}` });
    } else if (typeof ev.feed_id !== "string" || !UUID.test(ev.feed_id)) {
      rejected.push({ uid, error: "feed_id must be a UUID" });
    } else {
      valid.push(ev);
    }
  }

  let result = { accepted: 0, duplicates: 0, rejected: [] as { uid: string | null; error: string }[] };
  if (valid.length > 0) {
    const { data, error } = await db().rpc("agent_ingest_events", {
      p_agent_id: agent.id,
      p_events: valid as never,
    });
    if (error) {
      console.error(JSON.stringify({ msg: "ingest failed", agent: agent.id, error: error.message }));
      return errorResponse(500, "could not store events");
    }
    result = data as typeof result;
  }
  result.rejected = [...rejected, ...result.rejected];
  if (result.rejected.length > 0) {
    console.warn(JSON.stringify({ msg: "events rejected", agent: agent.id, rejected: result.rejected.slice(0, 10) }));
  }
  return json(result);
});
