// Shared code for the agent-facing Edge Functions.
//
// Agents authenticate with `Authorization: Bearer <agent token>`. Only the
// SHA-256 of the token is stored (agents.token_hash). These functions use
// the service role key, which the Edge runtime provides in its own
// environment; it is never given to agents or browsers (CLAUDE.md rule 6).

import { createClient, type SupabaseClient } from "npm:@supabase/supabase-js@2.119.2";
import type { Database } from "./database.types.ts";

export type DB = SupabaseClient<Database>;

export interface Agent {
  id: string;
  org_id: string;
  name: string;
}

let client: DB | undefined;

export function db(): DB {
  if (!client) {
    const url = Deno.env.get("SUPABASE_URL");
    const key = Deno.env.get("SUPABASE_SERVICE_ROLE_KEY");
    if (!url || !key) throw new Error("SUPABASE_URL / SUPABASE_SERVICE_ROLE_KEY not set");
    client = createClient<Database>(url, key, { auth: { persistSession: false, autoRefreshToken: false } });
  }
  return client;
}

export function json(body: unknown, status = 200, headers: HeadersInit = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json", "cache-control": "no-store", ...headers },
  });
}

export function errorResponse(status: number, message: string): Response {
  return json({ error: message }, status);
}

export async function sha256Hex(s: string): Promise<string> {
  const buf = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(s));
  return Array.from(new Uint8Array(buf), (b) => b.toString(16).padStart(2, "0")).join("");
}

/** Returns the calling agent, or a 401 Response. */
export async function authenticate(req: Request): Promise<Agent | Response> {
  const m = /^Bearer\s+(\S+)$/i.exec(req.headers.get("authorization") ?? "");
  if (!m || m[1].length < 20 || m[1].length > 200) {
    return errorResponse(401, "missing or malformed agent token");
  }
  const hash = await sha256Hex(m[1]);
  const { data, error } = await db()
    .from("agents")
    .select("id, org_id, name")
    .eq("token_hash", hash)
    .is("revoked_at", null)
    .maybeSingle();
  if (error) {
    console.error(JSON.stringify({ msg: "agent lookup failed", error: error.message }));
    return errorResponse(500, "agent lookup failed");
  }
  if (!data) return errorResponse(401, "unknown or revoked agent token");
  return data;
}

// --- Config -----------------------------------------------------------------

export interface AgentConfig {
  config_version: string;
  agent: Agent;
  feeds: FeedConfig[];
}

export interface SRTConfig {
  latency_ms: number;
  passphrase: string;
}

export interface FeedConfig {
  id: string;
  name: string;
  enabled: boolean;
  input: SRTConfig & {
    mode: "caller" | "listener";
    address: string;
    stream_id: string;
    read_timeout_ms: number;
  };
  outputs: OutputConfig[];
}

export interface OutputConfig extends SRTConfig {
  id: string;
  name: string;
  enabled: boolean;
  address: string;
  max_receivers: number;
  safe_mode: "pass" | "strip";
  rule_set: { id: string; name: string; version: number; rules: unknown } | null;
}

/** Builds the agent's config. config_version changes whenever any part does. */
export async function buildConfig(agent: Agent): Promise<AgentConfig> {
  const { data, error } = await db()
    .from("feeds")
    .select(
      `id, name, enabled, input_mode, input_address, input_latency_ms, input_stream_id,
       input_passphrase, read_timeout_ms,
       outputs ( id, name, enabled, address, latency_ms, passphrase, max_receivers, safe_mode,
                 rule_sets ( id, name, version, rules ) )`,
    )
    .eq("agent_id", agent.id)
    .order("name")
    .order("id")
    .order("name", { referencedTable: "outputs" });
  if (error) throw new Error(`config query failed: ${error.message}`);

  const feeds: FeedConfig[] = (data ?? []).map((f) => ({
    id: f.id,
    name: f.name,
    enabled: f.enabled,
    input: {
      mode: f.input_mode,
      address: f.input_address,
      latency_ms: f.input_latency_ms,
      passphrase: f.input_passphrase ?? "",
      stream_id: f.input_stream_id,
      read_timeout_ms: f.read_timeout_ms,
    },
    outputs: (f.outputs ?? []).map((o) => ({
      id: o.id,
      name: o.name,
      enabled: o.enabled,
      address: o.address,
      latency_ms: o.latency_ms,
      passphrase: o.passphrase ?? "",
      max_receivers: o.max_receivers,
      safe_mode: o.safe_mode,
      rule_set: o.rule_sets
        ? { id: o.rule_sets.id, name: o.rule_sets.name, version: o.rule_sets.version, rules: o.rule_sets.rules }
        : null,
    })),
  }));
  const body = { agent: { id: agent.id, org_id: agent.org_id, name: agent.name }, feeds };
  const version = (await sha256Hex(JSON.stringify(body))).slice(0, 16);
  return { config_version: version, ...body };
}

/** Reads a JSON body with a size cap. Returns a Response on failure. */
export async function readJSON(req: Request, maxBytes: number): Promise<unknown | Response> {
  const len = Number(req.headers.get("content-length") ?? "0");
  if (len > maxBytes) return errorResponse(413, `body larger than ${maxBytes} bytes`);
  const text = await req.text();
  if (text.length > maxBytes) return errorResponse(413, `body larger than ${maxBytes} bytes`);
  try {
    return JSON.parse(text);
  } catch {
    return errorResponse(400, "body is not valid JSON");
  }
}
