# SCTE Monitor & Fixer

## What this is
A product that receives live SRT video feeds, finds and displays every SCTE-35 cue,
lets users choose which cues to keep (per output, using rules), and forwards the feed
to one or more SRT destinations. Later it will grow into ad insertion, so the
pipeline is built as pluggable stages.

## Architecture
- Media agent (Go, Docker): one process per server, one goroutine group per feed.
  Pipeline: SRT ingest (main + backup) -> TS demux -> cue parser (decode, pair
  cue-out/cue-in into breaks, PTS -> wall clock) -> stages (v1: rules stage) ->
  per-output mux -> SRT outputs.
- Control plane: Next.js app on Vercel + Supabase (Postgres, Auth, Realtime,
  Edge Functions, pg_cron).
- The agent only connects OUTWARD to Supabase. It authenticates with an agent
  token through Edge Functions (agent-config, agent-events, agent-heartbeat).
  It caches config on local disk and keeps running if Supabase is unreachable.
- Rules are JSON (schema in packages/schema). The Go rules engine is the only
  implementation; it is compiled to WebAssembly for the browser preview.

## Non-negotiable rules
1. Packet level only in v1. Never decode or re-encode video or audio. Only
   packets on the SCTE-35 PID may be dropped or rewritten.
2. When dropping or rewriting cue packets: fix continuity counters on that PID,
   recompute CRC32 on rewritten sections, keep the PMT valid.
3. Rules act on paired events: never drop a cue-out but keep its cue-in.
4. Fail safe: if the rules stage errors, the output follows its safe mode
   (default: pass everything unchanged). A bad cue never crashes a feed.
5. One feed or output failing must never affect another.
6. Never put the Supabase service role key in the agent or the browser.
   Users access data through RLS; agents through Edge Functions.
7. All database changes go through migrations in supabase/migrations.
8. Single-program transport streams (SPTS) only in v1.

## Repo layout
- apps/web: Next.js (App Router, TypeScript strict, Tailwind)
- agent: Go module (cmd/agent, internal/...), Dockerfile
- packages/schema: JSON Schemas for rules and cue events; generated TS and Go types
- supabase: migrations, Edge Functions, seed.sql
- testdata: sample .ts files and expected decoded output (golden files)
- dev: docker-compose and scripts for local test streams (TSDuck)
- docs: ROADMAP.md and design notes

## Stack and conventions
- Go 1.23+. Libraries: haivision/srtgo (SRT), asticode/go-astits (TS),
  Comcast/gots scte35 package (cue parsing). Check each is maintained before
  relying on it; if one is not, propose an alternative before switching.
- Go: standard library first, table-driven tests, golden-file tests for the parser,
  structured logging with log/slog, context cancellation everywhere.
- TypeScript: pnpm, strict mode, generated Supabase types, no any.
- UI: plain language first; SCTE-35 jargon and raw hex behind an Advanced toggle.

## How to work
- Start each task by showing a short plan and wait for approval.
- Work only on the current phase in docs/ROADMAP.md. Do not start later phases.
- Ask before adding a new dependency.
- Write or update tests with every change and run them before saying you're done.
- Keep commits small, with clear messages.
- When a key or secret is needed, tell me which .env file and variable to fill in.
  Never ask me to paste secrets into chat.
- At the end of each phase, update README.md with how to run what was built.
- If something fails twice the same way, stop and explain the problem and options.

## Commands (keep this list up to date)
- Local Supabase: supabase start / supabase db reset (seed login
  demo@example.com / demo-password); supabase test db (pgTAP);
  dev/integration.sh (agent <-> Edge Functions); pnpm gen:types after migrations
- Test stream: docker compose -f dev/docker-compose.yml up --build -d
  (srt://127.0.0.1:9000, one receiver at a time); check with dev/verify.sh and
  dev/verify.sh cues. Details and cue schedule in dev/README.md.
- Agent: cd agent && go test ./... ; then cp .env.example .env.local (once),
  set -a && . ./.env.local && set +a && go run ./cmd/agent
  (config comes from local Supabase; output on srt://127.0.0.1:9100,
  check with SRT_PORT=9100 dev/verify.sh [cues]). Needs Go 1.26+ and the
  one-time CGO_CFLAGS/CGO_LDFLAGS setup in README.md.
- Golden files: cd agent && go test ./internal/cue -update
- Web: pnpm --filter web dev (apps/web/.env.local from .env.example; log in as
  demo@example.com). Tests: pnpm --filter web test (Vitest), pnpm --filter web
  test:e2e (Playwright, local Supabase). dev/join-demo.sh adds a local account
  to Demo Org.
- Deploy: README.md "Deploy". supabase db push / supabase functions deploy;
  cloud agent token via dev/new-agent-token.sh (token stays on the Mac).
