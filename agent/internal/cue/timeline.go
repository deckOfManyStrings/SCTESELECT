package cue

import (
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
)

// Timeline maps 33-bit PTS values to wall-clock time.
//
// It anchors on the most recent PCR and the time that PCR's packet arrived.
// A PTS is converted by taking its signed distance from that PCR (handling
// 33-bit wraparound) and adding it to the arrival time. Because the anchor
// moves with every PCR, a timestamp jump (a source switch, the test
// stream's loop seam, or the ~26.5 hour wrap) is followed immediately.
type Timeline struct {
	have    bool
	pcr     uint64
	arrival time.Time

	// Discontinuities counts PCR jumps that do not match elapsed wall time
	// (or that the stream flagged with discontinuity_indicator).
	Discontinuities uint64
}

// JumpThreshold is how far the PCR may drift from elapsed wall time between
// two PCRs before it counts as a discontinuity.
const JumpThreshold = time.Second

// Observe records a PCR (90 kHz base) and its arrival time. It returns true
// when the PCR jumped relative to the previous one.
func (t *Timeline) Observe(pcr uint64, arrival time.Time, flagged bool) (jumped bool) {
	if t.have {
		wall := arrival.Sub(t.arrival)
		stream := ticksToDuration(ts.PTSDiff(pcr, t.pcr))
		if d := stream - wall; flagged || d > JumpThreshold || d < -JumpThreshold {
			jumped = true
			t.Discontinuities++
		}
	}
	t.have, t.pcr, t.arrival = true, pcr, arrival
	return jumped
}

// Ready reports whether a PCR has been seen.
func (t *Timeline) Ready() bool { return t.have }

// Now returns the arrival time of the latest PCR.
func (t *Timeline) Now() time.Time { return t.arrival }

// ToWall converts a PTS to wall-clock time. ok is false before the first PCR.
func (t *Timeline) ToWall(pts uint64) (time.Time, bool) {
	if !t.have {
		return time.Time{}, false
	}
	return t.arrival.Add(ticksToDuration(ts.PTSDiff(pts, t.pcr))), true
}

func ticksToDuration(ticks int64) time.Duration {
	// 1 tick = 1/90000 s = 100000/9 ns. Multiply first to keep precision;
	// |ticks| < 2^33 so this cannot overflow int64.
	return time.Duration(ticks * 100000 / 9)
}

// DurationFromTicks converts a 90 kHz duration to time.Duration.
func DurationFromTicks(ticks uint64) time.Duration { return ticksToDuration(int64(ticks)) }
