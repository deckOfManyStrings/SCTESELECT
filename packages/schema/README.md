# packages/schema

Contracts shared by the agent (Go), the Edge Functions and the web app
(TypeScript).

- `agent-events.schema.json`: the body of `POST agent-events` (cues, breaks,
  minute stats). The Go agent's output is validated against it in
  `agent/internal/cloud` tests; `public.agent_ingest_events` consumes it.
- `database.types.ts`: generated Supabase types. Regenerate after a
  migration with `pnpm gen:types` (also copies them to
  `supabase/functions/_shared/`).
- Rule sets (keep/drop rules per output): Phase 4.
