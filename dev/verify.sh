#!/bin/sh
# Checks the local test stream (dev/docker-compose.yml) from your Mac.
#
#   dev/verify.sh            capture a few seconds over SRT and list the streams
#   dev/verify.sh cues [N]   decode SCTE-35 cues live with TSDuck for N seconds
#                            (default 0 = until Ctrl-C)
#
# The SRT listener serves one receiver at a time: stop any other receiver
# (the agent, ffplay, another verify run) before running this.
set -eu

HOST=${SRT_HOST:-127.0.0.1}
PORT=${SRT_PORT:-9000}
IMAGE=scte-test-stream:dev
CAPTURE_SECONDS=${CAPTURE_SECONDS:-6}

die() { echo "verify: $*" >&2; exit 1; }

docker image inspect "$IMAGE" >/dev/null 2>&1 \
  || die "image $IMAGE not found; run: docker compose -f dev/docker-compose.yml up --build"

case "${1:-streams}" in
streams)
  TMP=$(mktemp -d)
  trap 'rm -rf "$TMP"' EXIT
  CAP="$TMP/capture.ts"

  # Capture from the Mac side through the published UDP port. Homebrew's
  # ffmpeg has no SRT support, so srt-live-transmit (brew "srt") does the
  # receiving; fall back to the container's ffmpeg if it is missing.
  if command -v srt-live-transmit >/dev/null 2>&1; then
    echo "verify: capturing ${CAPTURE_SECONDS}s from srt://$HOST:$PORT (srt-live-transmit)..."
    srt-live-transmit -q -t:"$CAPTURE_SECONDS" "srt://$HOST:$PORT" file://con > "$CAP" 2>/dev/null || true
  else
    echo "verify: capturing ${CAPTURE_SECONDS}s via the container (host.docker.internal:$PORT)..."
    docker run --rm -v "$TMP:/out" --entrypoint ffmpeg "$IMAGE" -v error -y \
      -i "srt://host.docker.internal:$PORT" -t "$CAPTURE_SECONDS" -c copy -map 0 /out/capture.ts
  fi
  [ -s "$CAP" ] || die "nothing received. Is the stream running? (docker compose -f dev/docker-compose.yml ps)"

  if command -v ffprobe >/dev/null 2>&1; then
    PROBE="ffprobe"
    # -v quiet: the capture starts mid-GOP, so the H.264 decoder complains
    # until the first keyframe. That is expected and not an error.
    STREAMS=$(ffprobe -v quiet -show_entries stream=index,codec_type,codec_name,id -of compact "$CAP")
  else
    PROBE="ffprobe (container)"
    STREAMS=$(docker run --rm -v "$TMP:/out" --entrypoint ffprobe "$IMAGE" \
      -v quiet -show_entries stream=index,codec_type,codec_name,id -of compact /out/capture.ts)
  fi
  echo "verify: $PROBE found:"
  echo "$STREAMS" | sed 's/^/  /'

  BYTES=$(wc -c < "$CAP" | tr -d ' ')
  echo "verify: received $BYTES bytes (~$(( BYTES * 8 / CAPTURE_SECONDS / 1000 )) kb/s)"

  ok=true
  echo "$STREAMS" | grep -q 'codec_name=h264|codec_type=video' || { echo "verify: MISSING H.264 video"; ok=false; }
  echo "$STREAMS" | grep -q 'codec_name=aac|codec_type=audio'  || { echo "verify: MISSING AAC audio"; ok=false; }
  echo "$STREAMS" | grep -q 'codec_name=scte_35|codec_type=data' || { echo "verify: MISSING SCTE-35 data stream"; ok=false; }
  $ok || exit 1
  echo "verify: OK (video, audio and SCTE-35 on PID 0x1f0)"
  ;;

cues)
  SECONDS_TO_RUN=${2:-0}
  echo "verify: decoding cues from srt://host.docker.internal:$PORT with TSDuck."
  echo "verify: cues come every 1-3 minutes (see dev/README.md). Ctrl-C to stop."
  TTY=""; [ -t 0 ] && TTY="-it"
  if [ "$SECONDS_TO_RUN" -gt 0 ]; then
    RUN="timeout -s INT $SECONDS_TO_RUN tsp"
  else
    RUN="tsp"
  fi
  # shellcheck disable=SC2086
  exec docker run --rm --init $TTY --entrypoint sh "$IMAGE" -c \
    "$RUN -I srt --caller host.docker.internal:$PORT --transtype live \
       -P splicemonitor --display-commands -O drop 2>&1 | grep -v 'SRT:TsbPd'"
  ;;

*)
  sed -n '2,10p' "$0" | sed 's/^# \{0,1\}//'
  exit 2
  ;;
esac
