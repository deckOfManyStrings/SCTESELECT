# dev: local test stream

A looping 10-minute test feed with SCTE-35 cues, served as an SRT listener on
`srt://127.0.0.1:9000`. Use it as the input for the agent in every phase.

## Start and stop

Docker Desktop must be running.

```sh
docker compose -f dev/docker-compose.yml up --build -d   # start in the background
docker compose -f dev/docker-compose.yml logs -f         # watch progress
docker compose -f dev/docker-compose.yml down            # stop
```

The first start builds the image (TSDuck + ffmpeg) and encodes the clip, which
takes about a minute. The clip is cached in `dev/media/` (git-ignored), so later
starts are instant. It is rebuilt automatically when `stream/make-clip.sh`
changes. Delete `dev/media/` to force a rebuild.

The stream is ready when the log shows:

```
serve: looping /media/scte-test.ts as SRT listener on port 9000 (one receiver at a time)
```

**One receiver at a time.** The listener serves a single SRT connection. When a
receiver disconnects, the next one can connect. Playout runs in real time
whether or not anyone is connected, like a live feed: a new receiver joins
wherever the clip happens to be.

## What is in the stream

| PID   | Content                                                    |
| ----- | ---------------------------------------------------------- |
| 0x100 | H.264 video, 1280x720, 30 fps, 3 Mb/s, running clock burned in |
| 0x101 | AAC audio, stereo, 128 kb/s, 1 kHz tone                    |
| 0x1F0 | SCTE-35 (stream type 0x86, CUEI registration in the PMT)   |

Single program (service id 1, PMT on 0x1000), constant 4 Mb/s mux rate.

Cue schedule, in seconds from the start of each 10-minute loop. Each cue is
sent about 3.5 s before its splice time (pre-roll), once.

| Time  | Cue                                                                   |
| ----- | --------------------------------------------------------------------- |
| 0:05  | `time_signal` + segmentation descriptor: Program Start (0x10), event 1, ADI UPID `SCTESELECT-TEST-PROGRAM`, duration 600 s |
| 1:00  | `splice_insert` cue-out, event 101, break duration 60 s, auto-return, avail 1 of 3 |
| 2:00  | `splice_insert` cue-in, event 101                                     |
| 4:00  | `splice_insert` cue-out, event 102 (avail 2 of 3)                     |
| 5:00  | `splice_insert` cue-in, event 102                                     |
| 7:00  | `splice_insert` cue-out, event 103 (avail 3 of 3)                     |
| 8:00  | `splice_insert` cue-in, event 103                                     |

The exact cue XML used for injection is saved next to the clip as
`dev/media/scte-test.cues.xml`.

When the clip loops, PTS and PCR jump back about 10 minutes, like a source
switch. Continuity counters are renumbered at the seam, so it does not look
like packet loss.

## Verify it

```sh
dev/verify.sh          # capture 6 s over SRT, check video + audio + SCTE-35 are present
dev/verify.sh cues     # decode cues live with TSDuck (Ctrl-C to stop)
dev/verify.sh cues 200 # same, stop after 200 s
```

`verify.sh` (with no arguments) receives on your Mac through the published UDP
port with `srt-live-transmit`, then runs `ffprobe` on the capture. Expected:

```
stream|index=0|codec_name=h264|codec_type=video|id=0x100
stream|index=1|codec_name=aac|codec_type=audio|id=0x101
stream|index=2|codec_name=scte_35|codec_type=data|id=0x1f0
verify: OK (video, audio and SCTE-35 on PID 0x1f0)
```

`verify.sh cues` runs TSDuck's `splicemonitor` in a container and prints each
cue fully decoded, for example:

```
* splice PID 0x01F0 (496), event 0x00000065 (101) out, occurrence #1, time to event: 3,713 ms
* SCTE 35 Splice Information, TID 0xFC (252), PID 0x01F0 (496)
    Command type: 0x05 (SpliceInsert), size: 20 bytes
    Splice event id: 0x00000065 (101), cancel: 0
    Out of network: yes, program splice: yes, duration set: yes, immediate: no
    Duration PTS: 0x0005265C0 (5,400,000, 60,000 ms), auto return: yes
    CRC32: 0x1E1310EB (OK)
```

### Running the commands by hand

```sh
# TSDuck, from a container (TSDuck is not installed on the Mac):
docker run --rm -it --init --entrypoint tsp scte-test-stream:dev \
  -I srt --caller host.docker.internal:9000 --transtype live \
  -P splicemonitor --display-commands -O drop

# ffprobe directly on SRT needs an ffmpeg built with libsrt. Homebrew's ffmpeg
# bottle does not include it, so use the one in the container
# (-v quiet hides harmless decoder warnings from joining mid-GOP):
docker run --rm --entrypoint ffprobe scte-test-stream:dev \
  -v quiet -show_entries stream=index,codec_type,codec_name,id -of compact \
  srt://host.docker.internal:9000
```

### Checking the agent's output

The agent (Phase 1+) re-serves the feed on `srt://127.0.0.1:9100`. The same
script checks it, and unlike port 9000 several receivers can connect at once:

```sh
SRT_PORT=9100 dev/verify.sh
SRT_PORT=9100 dev/verify.sh cues 200
```

## Troubleshooting

- **`connection rejected ... too many client connections`**: another receiver
  is connected. Stop it (check `docker ps` for leftover `tsp` containers).
- **Nothing received**: check `docker compose -f dev/docker-compose.yml ps`
  and the logs. The port must be published as `9000:9000/udp`.
- **`RCV-DROPPED` warnings**: the listener uses 500 ms SRT latency to absorb
  the short burst sent when a receiver connects. If you still see drops,
  raise it by adding `environment: [SRT_LATENCY_MS=1000]` to the service in
  `docker-compose.yml`.

## How playout works

`stream/serve.sh` runs two `tsp` processes in the container:

1. **Playout:** loops the clip, renumbers continuity counters at the seam,
   paces it to 4 Mb/s and sends it to UDP `127.0.0.1:5000` inside the
   container.
2. **Delivery:** reads that UDP and serves it as the SRT listener on 9000.

They are split so playout never stalls. In a single pipeline, the SRT
output blocks while no receiver is connected. Then, on connect, `regulate`
bursts faster than real time to catch up, and the receiver sees media
arrive too fast. With the split, the kernel simply drops UDP packets while
nobody is listening. If either process dies, the container exits and Docker
restarts it.

A receiver that just connected sees one continuity gap on each PID within
its first second (the few packets queued from before it joined, then the
live feed). After that the stream is continuous. A continuity check over
a capture should report only those first-second errors.

## Files

- `docker-compose.yml`: the `test-stream` service (UDP 9000, `./media` cache).
- `stream/Dockerfile`: Ubuntu 24.04 + ffmpeg + TSDuck 3.45 (amd64 and arm64).
- `stream/make-clip.sh`: encodes the clip and injects the cue schedule.
- `stream/serve.sh`: entrypoint. Builds the clip if needed, then loops it over SRT.
- `verify.sh`: the checks above.
