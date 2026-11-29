// agent-config: GET the calling agent's feeds, outputs and rule sets.
//
// Supports ETag / If-None-Match: when nothing changed the agent gets a 304
// and keeps its cached copy.

import { authenticate, buildConfig, errorResponse, json } from "../_shared/agent.ts";

Deno.serve(async (req) => {
  if (req.method !== "GET") return errorResponse(405, "use GET");
  const agent = await authenticate(req);
  if (agent instanceof Response) return agent;

  try {
    const config = await buildConfig(agent);
    const etag = `"${config.config_version}"`;
    if (req.headers.get("if-none-match") === etag) {
      return new Response(null, { status: 304, headers: { etag } });
    }
    return json(config, 200, { etag });
  } catch (e) {
    console.error(JSON.stringify({ msg: "agent-config failed", agent: agent.id, error: String(e) }));
    return errorResponse(500, "could not build config");
  }
});
