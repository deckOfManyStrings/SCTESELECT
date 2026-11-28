# SCTE Monitor & Fixer

Receives live SRT video feeds, shows every SCTE-35 cue, lets users choose which
cues to keep per output, and forwards the feed to one or more SRT destinations.

- Project brief and rules: [`CLAUDE.md`](CLAUDE.md)
- Build plan: [`docs/ROADMAP.md`](docs/ROADMAP.md)

**Status: Phase 1 (agent skeleton: SRT in, cues decoded, SRT out) is complete.**

## Repo layout

| Path              | What it is                                                         |
| ----------------- | ------------------------------------------------------------------ |
| `apps/web`        | Control-plane web app: Next.js (App Router), strict TypeScript, Tailwind |
| `agent`           | Media agent: Go module (`cmd/agent`, `internal/...`)              |
| `packages/schema` | JSON Schemas shared by agent and web (from Phase 2)               |
| `supabase`        | Supabase config; migrations, Edge Functions, seed (from Phase 2)  |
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

The agent receives one SRT feed, logs every SCTE-35 cue and every paired
ad break as JSON lines on stdout, and serves the stream unchanged as an SRT
listener on port 9100. Config is a local YAML file for now (Phase 2 moves
it to the control plane).

```sh
cd agent
cp agent.example.yaml agent.yaml   # once; agent.yaml is git-ignored
go test ./...
go run ./cmd/agent -config agent.yaml
go run ./cmd/agent -version
```

Requires Go 1.26+ (the gots SCTE-35 library needs it).

With the test stream running you should see, within a few minutes:

```
{"level":"INFO","msg":"program found, cues on PID 0x1f0","event":"pmt",...}
{"level":"INFO","msg":"Ad break start, event 101, 1m0s","event":"cue","cue":{...}}
{"level":"INFO","msg":"Ad break (event 101) started","event":"break_started",...}
{"level":"INFO","msg":"Ad break end, event 101","event":"cue",...}
{"level":"INFO","msg":"Ad break (event 101) ended after 1m0.001s (cue_in)","event":"break_completed",...}
```

Useful `event` values: `cue`, `break_started`, `break_completed`,
`break_cancelled`, `orphan_cue_in`, `pmt`, `pcr_discontinuity`,
`input_connected`, `input_lost`, `receiver_connected`, `feed_stats`.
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

Input options (`agent.yaml`): `mode: caller` connects to the sender,
`mode: listener` waits for it. For encryption set `passphrase_env` to the
name of an environment variable (for example put `SRT_INPUT_PASSPHRASE=...`
in `agent/.env.local` and export it) rather than writing the passphrase in
the file.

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
- Homebrew's ffplay has no SRT support either, so `ffplay srt://...` fails
  with "Protocol not found". Pipe through srt-live-transmit instead:
  `srt-live-transmit -q srt://127.0.0.1:9100 file://con | ffplay -`
- `go test` prints `ld: warning: ignoring duplicate libraries: '-lsrt'`.
  It is harmless (srtgo names the library in several files).
