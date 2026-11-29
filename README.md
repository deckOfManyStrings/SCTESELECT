# SCTE Monitor & Fixer

Receives live SRT video feeds, shows every SCTE-35 cue, lets users choose which
cues to keep per output, and forwards the feed to one or more SRT destinations.

- Project brief and rules: [`CLAUDE.md`](CLAUDE.md)
- Build plan: [`docs/ROADMAP.md`](docs/ROADMAP.md)

**Status: Phase 2 (database and agent reporting) is complete.**

## Repo layout

| Path              | What it is                                                         |
| ----------------- | ------------------------------------------------------------------ |
| `apps/web`        | Control-plane web app: Next.js (App Router), strict TypeScript, Tailwind |
| `agent`           | Media agent: Go module (`cmd/agent`, `internal/...`)              |
| `packages/schema` | Agent event JSON Schema and generated database types              |
| `supabase`        | Migrations, Edge Functions, seed, pgTAP tests                     |
| `testdata`        | Sample `.ts` clips and golden files                               |
| `dev`             | Local test stream (Docker + ffmpeg + TSDuck)                      |
| `docs`            | Roadmap and design notes                                          |

## Setup

You need: Docker Desktop (running), Go 1.23+, Node 20+, pnpm, the Supabase
CLI, and `srt` (for `srt-live-transmit`). On a Mac:

```sh
brew install git go node pnpm srt pkg-config ffmpeg
brew install supabase/tap/supabase
```

Then, from the repo root:

```sh
pnpm install
```

One-time Go setup: the SRT bindings (srtgo) use cgo and need to find
Homebrew's libsrt headers. Tell Go where Homebrew lives:

```sh
go env -w CGO_CFLAGS="-O2 -g -I$(brew --prefix)/include" CGO_LDFLAGS="-L$(brew --prefix)/lib"
```

Without this, `go build` / `go test` in `agent/` fail with
`fatal error: 'srt/srt.h' file not found`.

## Commands

### Test stream

A looping 10-minute test pattern with SCTE-35 cues (an ad break every 3
minutes, plus a program-start marker), served on `srt://127.0.0.1:9000`.
Details, cue schedule and troubleshooting: [`dev/README.md`](dev/README.md).

```sh
docker compose -f dev/docker-compose.yml up --build -d   # start (first run ~1 min)
dev/verify.sh                                            # check video, audio, SCTE-35
dev/verify.sh cues                                       # decode cues live (Ctrl-C to stop)
docker compose -f dev/docker-compose.yml down            # stop
```

### Agent

The agent gets its feeds from Supabase, receives each feed over SRT, logs
every SCTE-35 cue and paired ad break as JSON lines on stdout, serves the
stream unchanged as an SRT listener (port 9100 for the seed feed), and
reports cues, breaks, per-minute stats and a heartbeat every 10 s back to
Supabase.

Run it against local Supabase and the test stream:

```sh
supabase start && supabase db reset          # repo root; loads the seed
docker compose -f dev/docker-compose.yml up -d
cd agent
cp .env.example .env.local                    # once; dev values, git-ignored
set -a && . ./.env.local && set +a
go run ./cmd/agent
go test ./...
```

Requires Go 1.26+ (the gots SCTE-35 library needs it).

Environment (see `agent/.env.example`):

| Variable         | Meaning                                                      |
| ---------------- | ------------------------------------------------------------ |
| `AGENT_TOKEN`    | Agent token. The seed creates a dev agent with a fixed token. |
| `SCTE_API_URL`   | Functions endpoint, `http://127.0.0.1:54321/functions/v1` locally |
| `SCTE_STATE_DIR` | Config cache and event queue (default `./state`)             |
| `SCTE_LOG_LEVEL` | `debug`, `info`, `warn` or `error`                           |

What to expect:

- Rows appear in `cue_events` and `breaks` (Studio: http://127.0.0.1:54323,
  Table Editor). `agents.last_heartbeat` updates every ~10 s.
  `feed_stats_minutely` gets a row per feed per minute.
- If Supabase is unreachable, feeds keep running, events wait in
  `state/queue/` (on disk, survives agent restarts) and are sent when it is
  back. The agent starts from `state/config.json` if it cannot fetch config.
- Config changes made in Supabase are noticed within ~30 s and logged as
  `config_changed`; restart the agent to apply them (live reload is Phase 5).
- A feed whose row is invalid (bad address, short passphrase) is skipped
  with a `feed_invalid` log line; other feeds still start.

Log `event` values: `cue`, `break_started`, `break_completed`,
`break_cancelled`, `orphan_cue_in`, `pmt`, `pcr_discontinuity`,
`input_connected`, `input_lost`, `receiver_connected`, `feed_stats`,
`config_loaded`, `config_from_cache`, `config_changed`,
`control_plane_unreachable`, `events_resumed`, `event_rejected`.
Filter with e.g. `go run ./cmd/agent | grep '"event":"break_completed"'`.

Check the agent's output (port 9100, up to 4 receivers at once):

```sh
SRT_PORT=9100 dev/verify.sh          # video, audio and SCTE-35 present
SRT_PORT=9100 dev/verify.sh cues     # TSDuck decodes the same cues as on 9000
srt-live-transmit -q srt://127.0.0.1:9100 file://con | ffplay -   # watch it (see Notes)
```

If the input goes away the agent logs `input_lost` after 5 s and keeps
retrying (0.5 s backoff, doubling up to 10 s). Receivers on 9100 stay
connected meanwhile.

Golden-file tests decode `testdata/scte-loop-skeleton.ts` (all cues of the
10-minute test loop, 1.5 MB). Regenerate after an intended output change:

```sh
go test ./internal/cue -update
# rebuild the clip itself from the test stream (rarely needed):
go run ./tools/mkskeleton -in ../dev/media/scte-test.ts -out ../testdata/scte-loop-skeleton.ts
```

Release builds set the version:

```sh
go build -ldflags "-X github.com/deckOfManyStrings/SCTESELECT/agent/internal/version.Version=v0.1.0" -o bin/agent ./cmd/agent
```

### Web

```sh
pnpm --filter web dev     # http://localhost:3000
pnpm --filter web build
pnpm --filter web lint
```

### Supabase

```sh
supabase start            # local stack (Docker); Studio at http://127.0.0.1:54323
supabase db reset         # re-apply supabase/migrations and supabase/seed.sql
supabase test db          # pgTAP tests in supabase/tests/database (RLS, ingest)
dev/integration.sh        # agent <-> Edge Function integration tests
pnpm gen:types            # regenerate database.types.ts after a migration
```

Seed (local only): log in as `demo@example.com` / `demo-password` (admin of
"Demo Org"). It also creates the dev agent, the "Test stream" feed
(`127.0.0.1:9000`) and its output (`0.0.0.0:9100`).

- Schema: `supabase/migrations/`. Every table has row-level security; users
  see only their organization. Agent token hashes and SRT passphrases are
  never readable by users. Config changes are recorded in `audit_log`.
- Edge Functions (`supabase/functions/`): `agent-config`, `agent-events`,
  `agent-heartbeat`. The agent authenticates with its token; the functions
  use the service role key from the Edge runtime. That key never goes into
  the agent or the browser.
- The event payload contract is `packages/schema/agent-events.schema.json`.
- If an Edge Function change does not show up locally, restart the runtime:
  `docker restart supabase_edge_runtime_SCTESELECT`.

## Notes

- Homebrew's ffmpeg is built without SRT support, so `ffprobe srt://...` does
  not work on the Mac directly. `dev/verify.sh` receives with
  `srt-live-transmit` instead, and `dev/README.md` shows how to use the
  container's ffprobe.
- Secrets go in git-ignored `.env.local` files. Never commit them.
- Homebrew's ffplay has no SRT support either, so `ffplay srt://...` fails
  with "Protocol not found". Pipe through srt-live-transmit instead:
  `srt-live-transmit -q srt://127.0.0.1:9100 file://con | ffplay -`
- `go test` prints `ld: warning: ignoring duplicate libraries: '-lsrt'`.
  It is harmless (srtgo names the library in several files).
