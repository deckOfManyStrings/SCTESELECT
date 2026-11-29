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

  try {
    const config = await buildConfig(agent);
    return json({ server_time: new Date().toISOString(), config_version: config.config_version });
  } catch {
    // The heartbeat itself was recorded; the version is a hint only.
    return json({ server_time: new Date().toISOString(), config_version: null });
  }
});
