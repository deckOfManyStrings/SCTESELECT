#!/bin/sh
# Builds the 10-minute test clip with SCTE-35 cues baked in.
#
#   1. ffmpeg: H.264 + AAC test pattern, running clock burned in, constant
#      4 Mb/s mux rate (null-packet padding gives TSDuck room to insert cues).
#   2. TSDuck: add an SCTE-35 PID (0x1F0, stream type 0x86, CUEI registration)
#      to the PMT and inject the cue schedule below at exact PTS values.
#
# Cue schedule (seconds from the start of the clip):
#     5  time_signal + segmentation descriptor: Program Start (type 0x10)
#    60  splice_insert cue-out, event 101, 60 s break, auto-return
#   120  splice_insert cue-in,  event 101
#   240  splice_insert cue-out, event 102
#   300  splice_insert cue-in,  event 102
#   420  splice_insert cue-out, event 103
#   480  splice_insert cue-in,  event 103
#
# Each cue is sent 4 s before its splice time (pre-roll), once.
#
# Usage: make-clip.sh OUTPUT.ts
set -eu

OUT=${1:?usage: make-clip.sh OUTPUT.ts}
CLIP_SECONDS=${CLIP_SECONDS:-600}
CUE_PID=0x01F0
FONT=/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

echo "make-clip: encoding ${CLIP_SECONDS}s test pattern (takes a minute or two)..."
ffmpeg -hide_banner -loglevel warning -nostdin -y \
  -f lavfi -i "testsrc2=size=1280x720:rate=30" \
  -f lavfi -i "sine=frequency=1000:sample_rate=48000" \
  -t "$CLIP_SECONDS" \
  -vf "drawtext=fontfile=${FONT}:text='%{pts\:hms}':x=(w-tw)/2:y=h-th-40:fontsize=72:fontcolor=white:box=1:boxcolor=black@0.6:boxborderw=16" \
  -c:v libx264 -preset veryfast -profile:v high -pix_fmt yuv420p \
  -g 30 -keyint_min 30 -sc_threshold 0 \
  -b:v 3M -maxrate 3M -bufsize 3M -x264-params nal-hrd=cbr \
  -c:a aac -b:a 128k -ac 2 \
  -f mpegts -muxrate 4M \
  -mpegts_service_id 1 -mpegts_pmt_start_pid 0x1000 -mpegts_start_pid 0x100 \
  -metadata service_name="SCTE Test" -metadata service_provider="SCTESELECT dev" \
  "$WORK/base.ts"

# PTS of the first video frame: every cue time is an offset from it.
T0=$(ffprobe -v error -select_streams v:0 -show_entries packet=pts \
  -read_intervals '%+#1' -of csv=p=0 "$WORK/base.ts" | head -n1 | tr -d '\r ,')
case "$T0" in
  ''|*[!0-9]*) echo "make-clip: could not read first video PTS (got '$T0')" >&2; exit 1 ;;
esac
echo "make-clip: first video PTS = $T0"

pts() { echo $(( (T0 + $1 * 90000) % 8589934592 )); }
UPID_HEX=$(printf 'SCTESELECT-TEST-PROGRAM' | od -An -tx1 | tr -d ' \n')

cue_out() { # $1 = event id, $2 = seconds
  cat <<XML
  <splice_information_table>
    <splice_insert splice_event_id="$1" out_of_network="true" splice_immediate="false"
                   pts_time="$(pts "$2")" unique_program_id="1" avail_num="$(( $1 - 100 ))" avails_expected="3">
      <break_duration auto_return="true" duration="5400000"/>
    </splice_insert>
  </splice_information_table>
XML
}

cue_in() { # $1 = event id, $2 = seconds
  cat <<XML
  <splice_information_table>
    <splice_insert splice_event_id="$1" out_of_network="false" splice_immediate="false"
                   pts_time="$(pts "$2")" unique_program_id="1" avail_num="$(( $1 - 100 ))" avails_expected="3"/>
  </splice_information_table>
XML
}

{
  echo '<?xml version="1.0" encoding="UTF-8"?>'
  echo '<tsduck>'
  cat <<XML
  <splice_information_table>
    <time_signal pts_time="$(pts 5)"/>
    <splice_segmentation_descriptor segmentation_event_id="1" segmentation_type_id="0x10"
                                    segment_num="1" segments_expected="1"
                                    segmentation_duration="$(( CLIP_SECONDS * 90000 ))">
      <segmentation_upid type="0x09">${UPID_HEX}</segmentation_upid>
    </splice_segmentation_descriptor>
  </splice_information_table>
XML
  cue_out 101 60;  cue_in 101 120
  cue_out 102 240; cue_in 102 300
  cue_out 103 420; cue_in 103 480
  echo '</tsduck>'
} > "$WORK/cues.xml"

echo "make-clip: inserting SCTE-35 cues on PID $CUE_PID..."
tsp -I file "$WORK/base.ts" \
  -P pmt --service 1 --add-pid "$CUE_PID/0x86" --add-registration 0x43554549 \
  -P spliceinject --service 1 --files "$WORK/cues.xml" --wait-first-batch \
     --max-file-size 65536 --inject-count 1 --start-delay 4000 \
  -O file "$WORK/out.ts"

mv "$WORK/out.ts" "$OUT"
cp "$WORK/cues.xml" "${OUT%.ts}.cues.xml"
echo "make-clip: wrote $OUT"
