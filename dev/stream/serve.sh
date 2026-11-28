#!/bin/bash
# Container entrypoint: build the test clip on first run (cached in /media),
# then loop it forever at real-time speed as an SRT listener.
#
# Two tsp processes, so playout never stalls:
#   playout:  file (looped) -> continuity fix -> regulate -> UDP 127.0.0.1:5000
#   delivery: UDP 127.0.0.1:5000 -> SRT listener :9000
# While no SRT receiver is connected, the delivery side stops reading and the
# kernel drops the UDP packets. A single pipeline would instead block, and
# regulate would then burst to "catch up" when a receiver connects, sending
# faster than real time.
#
# At each loop the clip restarts, so PTS/PCR jump back ~10 minutes (like a
# source switch). Continuity counters are renumbered so the seam does not
# show up as packet loss.
set -euo pipefail

MEDIA=${MEDIA_DIR:-/media}
CLIP="$MEDIA/scte-test.ts"
STAMP="$MEDIA/scte-test.stamp"
PORT=${SRT_PORT:-9000}
LATENCY_MS=${SRT_LATENCY_MS:-500}
BITRATE=4000000   # must match ffmpeg -muxrate in make-clip.sh
UDP_PORT=5000    # container-internal, not published

# Rebuild the clip when make-clip.sh changes.
WANT=$(sha256sum /stream/make-clip.sh | cut -d' ' -f1)
if [ ! -f "$CLIP" ] || [ "$(cat "$STAMP" 2>/dev/null)" != "$WANT" ]; then
  mkdir -p "$MEDIA"
  /stream/make-clip.sh "$CLIP"
  echo "$WANT" > "$STAMP"
fi

tsp --realtime \
  -I file --infinite "$CLIP" \
  -P continuity --fix \
  -P regulate --bitrate "$BITRATE" \
  -O ip "127.0.0.1:$UDP_PORT" --packet-burst 7 &
PLAYOUT=$!

# Small buffer: packets that queue up inside tsp while no receiver is
# connected are sent in one burst on connect. 0.25 MB (~0.5 s) keeps it small.
tsp --realtime --buffer-size-mb 0.25 \
  -I ip "$UDP_PORT" \
  -O srt --listener "0.0.0.0:$PORT" --transtype live --latency "$LATENCY_MS" \
     --multiple --restart-delay 500 &
DELIVERY=$!

trap 'kill $PLAYOUT $DELIVERY 2>/dev/null' INT TERM
echo "serve: looping $CLIP as SRT listener on port $PORT (one receiver at a time)"

# If either process exits, stop the other and exit so Docker restarts us.
wait -n "$PLAYOUT" "$DELIVERY" || true
echo "serve: a tsp process exited; stopping" >&2
kill "$PLAYOUT" "$DELIVERY" 2>/dev/null || true
exit 1
