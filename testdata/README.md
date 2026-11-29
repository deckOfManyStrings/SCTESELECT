# testdata

Sample MPEG-TS files and the expected decoded output for golden-file tests.

- `scte-loop-skeleton.ts`: the whole 10-minute loop of the Phase 0 test
  stream reduced to what the cue parser needs (PAT/PMT every 0.5 s, every
  SCTE-35 packet, one payload-free PCR packet every 100 ms). Made with
  `agent/tools/mkskeleton`. It keeps the original timestamps.
- `scte-loop-skeleton.golden.json`: expected monitor output for that clip
  (7 cues, 3 x 60 s ad breaks, the program start). Regenerate with
  `cd agent && go test ./internal/cue -update`, and review the diff.
- Phase 7 adds synthetic edge-case streams and `testdata/real/` (real-world
  recordings, kept out of git if large or private).
