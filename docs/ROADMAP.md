# SCTE Monitor & Fixer — Build Roadmap

Nov 27, 2026 · @Bobby Kingsada

## How to use this roadmap

Build in 8 phases, one Claude Code session per phase. Don't paste the whole roadmap at once. Each phase ends with something you can run and check yourself before moving on. Phase 3 gives you a working monitor you can demo to customers; Phase 6 completes version 1.

1. **Phase 0: Repo scaffold.** Monorepo, local dev environment, a looping test stream with SCTE-35 cues.
2. **Phase 1: Agent skeleton.** Go agent: SRT in, decode cues, SRT out unchanged.
3. **Phase 2: Database and reporting.** Supabase schema, agent tokens, cues land in the database.
4. **Phase 3: Monitor UI.** Login, feed list, live cue timeline. First demo.
5. **Phase 4: Rules engine.** Keep/drop rules in the agent, plus the browser preview (same code via WebAssembly).
6. **Phase 5: Outputs and reliability.** Multiple outputs, backup input, safe mode, live config reload.
7. **Phase 6: Alerts and polish.** Email/Slack alerts, offline detection, CSV export, add-agent and add-feed flows.
8. **Phase 7: Hardening and release.** Edge-case test library, soak test, Sentry, published Docker image, customer install guide.

**The loop for every phase:**

1. Do the "You do first" steps for that phase (Part C).
2. Create a branch: `git checkout -b phase-N`.
3. Start a fresh Claude Code session in the repo folder (`claude`), or type `/clear` to reset an existing one.
4. Paste that phase's prompt. Claude Code will first show a plan; read it and approve or correct it.
5. Let it build. It should run its own tests as it goes.
6. Run the "Done when" checks yourself. If something fails, describe exactly what you saw and paste any error output back into the session.
7. Commit, push, merge the branch into `main`, then start the next phase.

Two files live in the repo so every session has context: `CLAUDE.md` (Part B, the project brief Claude Code reads automatically) and `docs/ROADMAP.md` (this doc, exported as Markdown).

## Part A: One-time setup (you do this)

Do all of this before Phase 0. It takes about an hour. Accounts marked "later" can wait until the phase that needs them.

### 1. Install tools on your Mac

Run these in Terminal (Homebrew first if you don't have it, from [brew.sh](https://brew.sh)):

```
brew install git go node pnpm srt pkg-config ffmpeg
brew install supabase/tap/supabase
```

- [x] Docker Desktop installed and running (whale icon in the menu bar)
- [x] `go version` prints 1.23 or newer
- [x] `node -v` prints 20 or newer, `pnpm -v` works
- [x] `supabase --version` works
- [x] `srt-live-transmit -version` works (comes with `srt`; the agent also needs this library to compile)
- [x] Claude Code installed and signed in

TSDuck (the test stream tool) runs inside Docker in Phase 0, so you don't need to install it locally.

### 2. Accounts

| Service | When | What to do |
| --- | --- | --- |
| GitHub | Now | Done: private repo `deckOfManyStrings/SCTESELECT`. |
| Supabase | Phase 3 | Create a project. Until then, everything runs on local Supabase. |
| Vercel | Phase 3 | Import the GitHub repo and set the root directory to `apps/web`. |
| Resend | Phase 6 | Create an API key and verify a sending domain. |
| Slack | Phase 6 | Create an incoming webhook for a test channel. |
| Sentry | Phase 7 | Create two projects: `web` (Next.js) and `agent` (Go). |

### 3. Create the repo locally

```
git clone https://github.com/deckOfManyStrings/SCTESELECT.git
cd SCTESELECT
mkdir docs
```

1. Save Part B below as `CLAUDE.md` in the repo root.
2. Export this doc as Markdown and save it as `docs/ROADMAP.md`.
3. Commit and push: `git add . && git commit -m "Project brief and roadmap" && git push`.

### 4. Rules for secrets

- Keys go in `.env.local` files (Claude Code will set them up as git-ignored). Never commit them.
- When Claude Code needs a key, it will ask you to paste it into the `.env` file yourself. Don't paste keys into the chat.
- The Supabase **service role** key never goes into the agent or the browser.

### 5. Start collecting test streams

Ask anyone you know with SCTE-35 feeds for short recordings (5–30 minutes of `.ts`). Real-world streams with messy or broken cues are the most valuable. Keep them in a private folder for now; Phase 7 adds them to the test library.

## Part B: CLAUDE.md (save in the repo root)

Claude Code reads this file automatically at the start of every session. It holds the decisions that must never drift: the architecture, the safety rules, and how to work. Copy everything inside the box into `CLAUDE.md`.

```markdown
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
- Local Supabase: supabase start / supabase db reset
- Test stream: see dev/README.md
- Agent: cd agent && go test ./... && go run ./cmd/agent
- Web: pnpm --filter web dev
```

## Part C: Phase prompts

Each phase has three parts: what you do first, the prompt to paste into Claude Code, and the checks that prove it's done. Don't start the next phase until every box is ticked.

### Phase 0: Repo scaffold and test stream

**You do first:** Part A complete. Docker Desktop running.

```text
Read CLAUDE.md and docs/ROADMAP.md. We are doing Phase 0 only.

Goal: scaffold the monorepo and a local test stream.
1. Create the repo layout from CLAUDE.md: pnpm workspace, apps/web (minimal
   Next.js App Router + TypeScript + Tailwind, one placeholder page),
   agent (Go module, cmd/agent that prints its version), packages/schema
   (empty, with a README), supabase (supabase init), testdata, dev, docs.
2. Root .gitignore covering node_modules, .env*, build output, Go binaries.
3. dev/docker-compose.yml with a test stream generator:
   - Use ffmpeg to create a 10-minute H.264 + AAC test pattern .ts file with
     a running clock burned in.
   - Use TSDuck to add a SCTE-35 PID to the PMT and inject cues: a
     splice_insert ad break (cue-out, 60s duration, then cue-in) every
     3 minutes, and a time_signal with a segmentation descriptor
     (program start) once per loop.
   - Loop it forever as an SRT listener on localhost:9000 (publish the UDP
     port correctly for Docker Desktop on macOS).
4. dev/README.md: how to start the stream and how to verify it with ffprobe
   and TSDuck (show the cue PID and decoded cues).
5. Root README.md with setup and commands.
Show me the plan first.
```

**Done when:**

- [ ] `docker compose -f dev/docker-compose.yml up` starts without errors
- [ ] `ffprobe srt://127.0.0.1:9000` lists video, audio and an SCTE-35 data stream
- [ ] The TSDuck command in dev/README.md prints decoded cues every few minutes
- [ ] `pnpm --filter web dev` shows the placeholder page; `go run ./cmd/agent` prints a version
- [ ] Committed and merged to `main`

### Phase 1: Agent skeleton (SRT in, cues decoded, SRT out)

**You do first:** Start the test stream from Phase 0.

```text
Read CLAUDE.md and docs/ROADMAP.md. We are doing Phase 1 only.

Goal: a Go agent that passes a feed through unchanged and decodes every cue.
1. Temporary config from a local YAML file (one feed: SRT input caller or
   listener with optional passphrase, one SRT output). Phase 2 replaces this.
2. Pipeline with a Stage interface designed so future stages (rules, cue
   injection, splicing) plug in. In this phase there are no stages: pass-through.
3. TS demux: find the SCTE-35 PID from the PMT; handle PMT changes.
4. Cue parser: decode splice_insert, time_signal + segmentation descriptors,
   splice_null. Pair cue-out/cue-in into break events (by event ID or
   segmentation pairing). Convert PTS to wall-clock time and handle PTS
   wraparound. Log each cue and each completed break as structured JSON.
5. SRT output as a listener on localhost:9100, byte-identical pass-through.
6. Input loss: reconnect with backoff; never crash.
7. Tests: golden-file tests for the parser using a short clip saved in
   testdata; unit tests for pairing and PTS wraparound.
Show me the plan first.
```

**Done when:**

- [ ] Agent logs every cue from the test stream, plus a break event with the right duration
- [ ] `ffplay srt://127.0.0.1:9100` plays the test pattern smoothly
- [ ] TSDuck on port 9100 shows the same cues as port 9000
- [ ] Stop the test stream for 30s and restart it: the agent reconnects by itself
- [ ] `go test ./...` passes

### Phase 2: Database and agent reporting

**You do first:** Nothing new. Local Supabase runs in Docker (`supabase start`).

```text
Read CLAUDE.md and docs/ROADMAP.md. We are doing Phase 2 only.

Goal: the agent gets its config from Supabase and reports everything back.
1. Migrations for: organizations, members (roles: viewer, operator, admin),
   agents (token hash, version, last_heartbeat), feeds, outputs, rule_sets
   (JSON, version), cue_events (time, pts, type, decoded JSON, raw hex,
   per-output kept/dropped), breaks, alerts, feed_stats_minutely, audit_log.
   RLS on every table so users only see their organization's data.
2. Edge Functions agent-config, agent-events, agent-heartbeat. They validate
   the agent token (stored hashed) and only touch that agent's rows.
3. Agent: replace the YAML with config from agent-config (bootstrap with
   AGENT_TOKEN and API URL env vars). Cache config to disk and start from the
   cache if Supabase is down. Send cue events in batches with a local retry
   queue; heartbeat every 10s; minute stats summary.
4. seed.sql: a demo org, a demo user, one agent with a known dev token, one
   feed pointing at the Phase 0 test stream.
5. Tests: RLS tests (a user from org B cannot read org A), Edge Function tests,
   agent queue tests.
Show me the plan first.
```

**Done when:**

- [ ] `supabase db reset` runs cleanly and Studio (`localhost:54323`) shows the tables
- [ ] With the agent running, new rows appear in `cue_events` and `breaks`
- [ ] `agents.last_heartbeat` updates every \~10s
- [ ] `supabase stop` for 1 minute: the feed keeps flowing, and missed events arrive after `supabase start`
- [ ] RLS tests pass

### Phase 3: Monitor UI (first demo)

**You do first:** Create the Supabase cloud project. Import the repo into Vercel (root directory `apps/web`). Claude Code will tell you which environment variables to paste where.

```text
Read CLAUDE.md and docs/ROADMAP.md. We are doing Phase 3 only.

Goal: a clean, simple web app to watch cues live. Plain language first.
1. Auth with Supabase (email + password and magic link). On first login,
   create an organization.
2. Feeds list: status light (input up/down, agent online), last cue seen,
   cues in the last hour.
3. Feed view (the main screen): a live horizontal timeline of the last 2 hours
   with breaks drawn as blocks, plus a cue table in plain language
   ("Ad break started, 2:00, event 1234"). New cues appear live through
   Supabase Realtime without refreshing. Clicking a cue opens a detail panel;
   an Advanced toggle shows every decoded field and the raw hex.
4. Live input stats (bitrate, packet loss, retransmits) via Realtime
   broadcast from the agent.
5. Deploy: link the cloud Supabase project, push migrations, deploy to
   Vercel. Write the steps I need to do in README.md.
Show me the plan and rough screen layouts first.
```

**Done when:**

- [ ] You can sign up, log in and see the demo feed locally
- [ ] A new cue appears on the timeline within \~2 seconds, no refresh
- [ ] Cue details and raw hex show under Advanced
- [ ] The Vercel site works with cloud Supabase, with your local agent pointed at the cloud
- [ ] **Milestone: record a 2-minute screen demo for customer interviews**

### Phase 4: Rules engine and preview

**You do first:** Nothing new.

```text
Read CLAUDE.md and docs/ROADMAP.md. We are doing Phase 4 only.

Goal: users choose which cues to keep, and can preview the effect first.
1. packages/schema: a JSON Schema for rule sets. Rules match on command type,
   segmentation type, duration range, event ID, UPID, and act on paired
   events (keep/drop the whole break). Presets: Keep everything, Ad breaks
   only, Program boundaries only, Strip all cues.
2. Go rules engine as a separate package with no I/O, so it compiles to
   WebAssembly. Thorough table-driven tests.
3. Rules stage in the agent: drop packets on the cue PID for dropped cues,
   fix continuity counters on that PID, keep the PMT valid. A cue-out that is
   still pending a decision is held until its pair rule is known.
4. Record kept/dropped per cue in cue_events.
5. UI: a rules page with presets, a dropdown-based rule builder (sentences
   like "Drop breaks shorter than 10 seconds"), and a preview that runs
   the WASM engine over the last 24 hours of cue history, showing kept
   cues in green and dropped in gray.
Show me the plan first.
```

**Done when:**

- [ ] "Strip all cues": TSDuck on the output shows no cues, and video still plays
- [ ] "Ad breaks only": only break cues pass; the program-start cue is gone
- [ ] TSDuck's continuity check on the output reports 0 errors
- [ ] The preview matches what the agent actually did over the same period
- [ ] Engine tests pass in both Go and the WASM build

### Phase 5: Multiple outputs and reliability

**You do first:** Nothing new. Claude Code will add a second test stream for backup input testing.

```text
Read CLAUDE.md and docs/ROADMAP.md. We are doing Phase 5 only.

Goal: several outputs per feed, each with its own rules, and robust behavior.
1. Multiple outputs per feed, each with its own rule set, SRT settings,
   safe mode (pass everything unchanged / strip all cues) and on-bad-cue
   setting (pass / drop). Outputs run independently: a slow or dead
   receiver never blocks the others.
2. Backup input: automatic failover to the backup within ~500 ms, and
   switch back after the main is stable for 10s. Log and record both events.
3. Live config reload: the agent subscribes to Supabase Realtime and applies
   changes to feeds, outputs and rules without a restart or dropping frames.
4. UI: output cards (add, edit, status, safe mode), backup input settings.
5. Add a second test stream to dev/ for failover tests. Write integration
   tests for failover, receiver loss, and safe mode.
Show me the plan first.
```

**Done when:**

- [ ] Two outputs with different rules run at the same time, each verified with TSDuck
- [ ] Stop the main test stream: the output continues from the backup within about a second
- [ ] Kill one output's receiver: the other output is unaffected
- [ ] Edit a rule in the UI: the change applies within seconds, without a restart
- [ ] Turn off Wi-Fi for 2 minutes: the feeds keep running on the cached config

### Phase 6: Alerts, onboarding and export

**You do first:** Create the Resend API key and Slack webhook (Part A). When Claude Code asks, add them as Supabase secrets yourself.

```text
Read CLAUDE.md and docs/ROADMAP.md. We are doing Phase 6 only.

Goal: v1 is complete and usable by a new customer without my help.
1. Alerts, created by the agent where it can detect them: no cues for X
   minutes (per feed setting), cue-out with no cue-in, malformed or duplicate
   cue, break much longer or shorter than expected, input down, failover
   happened, output down. Each alert has a plain-language message and links
   to that moment on the timeline.
2. pg_cron jobs: agent offline (no heartbeat for 60s), and data retention
   (delete cue events older than 90 days, configurable).
3. Delivery: an Edge Function sends alerts by email (Resend) and Slack
   webhook, with per-org settings and no repeat spam for the same issue.
4. Add-agent flow: generate a token, show the one-line docker run command,
   and confirm when the agent first connects.
5. Add-feed wizard: paste an SRT address, the agent probes it and shows the
   stream format, the cue PID and live cues, then one click creates the feed.
6. History page: search and filter cues, export CSV and JSON.
Show me the plan first.
```

**Done when:**

- [ ] Each alert type can be triggered with a test script and shows up in the UI, email and Slack
- [ ] Stopping the agent raises "agent offline" within about a minute
- [ ] On a second computer (or a fresh VM), a new agent is set up from the UI in under 5 minutes
- [ ] The add-feed wizard detects the cue PID on the test stream
- [ ] CSV export opens correctly in Excel or Google Sheets

### Phase 7: Hardening and release

**You do first:** Create the Sentry projects. Put the real-world test streams you collected into `testdata/real/` (keep them out of git if they're large or private; Claude Code will set up Git LFS or a download script).

```text
Read CLAUDE.md and docs/ROADMAP.md. We are doing Phase 7 only.

Goal: production quality and a release customers can install.
1. Edge-case test library: generate synthetic streams with bad CRCs,
   missing cue-ins, duplicate events, splice_immediate, cancel cues, PTS
   wraparound, PMT changes, and cues on an unexpected PID. Add golden tests
   for each, plus tests for every file in testdata/real.
2. Soak test script: 24 hours with 5 feeds and 2 outputs each, logging
   memory, CPU and continuity errors.
3. Sentry in the web app and the agent.
4. GitHub Actions: run all tests on every pull request; on a version tag,
   build a multi-architecture (amd64 + arm64) agent image and publish it
   to GitHub Container Registry.
5. The agent reports its version; the UI warns when an agent is outdated.
6. docs/INSTALL.md: a customer install guide (requirements, firewall/UDP
   ports, docker run, troubleshooting).
Show me the plan first.
```

**Done when:**

- [ ] CI is green on a pull request
- [ ] A version tag publishes the image, and `docker pull` works on a clean machine
- [ ] 24-hour soak: flat memory use and 0 continuity errors
- [ ] Sentry receives a test error from both the web app and the agent
- [ ] Someone else follows docs/INSTALL.md without your help
- [ ] **Milestone: version 1 ready for pilot customers**

## Tips, troubleshooting and when to stop

The biggest risk is letting Claude Code run for a long time without checking. Review the plan, check each phase yourself, and keep each session to one phase.

**Working with Claude Code**

- Use plan mode (Shift+Tab) when you paste a phase prompt, so nothing is written until you approve the plan.
- If a phase is too big for one session, split it: "Do steps 1–2 only, then stop." Start the rest after `/clear`.
- When something breaks, give it facts: the exact command, what you expected, what happened, and the full error.
- Read the diff before committing (`git diff` or GitHub Desktop). You don't need to understand every line, but question anything that touches unrelated files.
- If CLAUDE.md turns out to be wrong or missing something, fix it straight away. It steers every future session.

**Common problems**

| Problem | Likely cause and fix |
| --- | --- |
| Agent won't compile; SRT errors | `libsrt` not found. Run `brew install srt pkg-config`. In Docker, the image needs the SRT dev package. |
| SRT connects locally but not from Docker | UDP port not published. Use `-p 9000:9000/udp`; from inside a container, reach your Mac at `host.docker.internal`. |
| Stream plays but TSDuck shows continuity errors | Cue packets were dropped without fixing the continuity counters (CLAUDE.md rule 2). Ask Claude Code to add a test for it. |
| Cues show the wrong time | PTS-to-clock mapping or wraparound. Ask for a golden test using the failing clip. |
| UI doesn't update live | Realtime not enabled for that table, or RLS is blocking the subscription. |
| `supabase start` fails | Docker Desktop isn't running, or old containers are stuck. Run `supabase stop --no-backup`, then start again. |

**When to stop and rethink**

- The same bug survives three attempts. Stop, ask Claude Code to explain the root cause and the options, then decide.
- A library (srtgo, gots, go-astits) turns out to be unmaintained or buggy. Agree on a replacement before continuing.
- A phase takes more than twice as long as the ones before it. It's probably too big; split it.
- Customer interviews after Phase 3 change your priorities. Update this roadmap and CLAUDE.md before building more.
