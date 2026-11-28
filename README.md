# SCTE Monitor & Fixer

Receives live SRT video feeds, shows every SCTE-35 cue, lets users choose which
cues to keep per output, and forwards the feed to one or more SRT destinations.

- Project brief and rules: [`CLAUDE.md`](CLAUDE.md)
- Build plan: [`docs/ROADMAP.md`](docs/ROADMAP.md)

**Status: Phase 0 (repo scaffold and test stream) is complete.**

## Repo layout

| Path              | What it is                                                         |
| ----------------- | ------------------------------------------------------------------ |
| `apps/web`        | Control-plane web app: Next.js (App Router), strict TypeScript, Tailwind |
| `agent`           | Media agent: Go module (`cmd/agent`, `internal/...`)              |
| `packages/schema` | JSON Schemas shared by agent and web (from Phase 2)               |
| `supabase`        | Supabase config; migrations, Edge Functions, seed (from Phase 2)  |
| `testdata`        | Sample `.ts` clips and golden files (from Phase 1)                |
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

```sh
cd agent
go test ./...
go run ./cmd/agent        # prints: scte-agent dev (go1.x, darwin/arm64)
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

### Supabase (from Phase 2)

```sh
supabase start
supabase db reset
```

## Notes

- Homebrew's ffmpeg is built without SRT support, so `ffprobe srt://...` does
  not work on the Mac directly. `dev/verify.sh` receives with
  `srt-live-transmit` instead, and `dev/README.md` shows how to use the
  container's ffprobe.
- Secrets go in git-ignored `.env.local` files. Never commit them.
