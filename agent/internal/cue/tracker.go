package cue

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"time"
)

// Break kinds.
const (
	KindSpliceInsert = "splice_insert"
	KindSegmentation = "segmentation"
)

// End reasons.
const (
	EndCueIn          = "cue_in"           // splice_insert cue-in with the same event ID
	EndSegmentation   = "segmentation_end" // matching segmentation end type
	EndDuration       = "duration_elapsed" // planned duration passed with no end cue (auto-return)
	EndMissingCueIn   = "missing_cue_in"   // duration passed long ago, no auto-return, no cue-in
	EndSuperseded     = "superseded"       // a new start for the same event replaced it
	EndCancelled      = "cancelled"        // splice_event_cancel / segmentation_event_cancel
	EndEvicted        = "evicted"          // too many open breaks; oldest dropped
	BreakStarted      = "break_started"
	BreakCompleted    = "break_completed"
	BreakCancelled    = "break_cancelled"
	OrphanEnd         = "orphan_cue_in" // an end with no open start
	defaultGrace      = 2 * time.Second
	missingCueInGrace = 30 * time.Second
	maxOpen           = 256
)

// Break is a paired cue-out/cue-in (or segmentation start/end).
type Break struct {
	// UID identifies the break across its start and end events.
	UID      string `json:"uid"`
	Kind     string `json:"kind"`
	EventID  uint32 `json:"event_id"`
	TypeID   *uint8 `json:"segmentation_type_id,omitempty"`
	TypeName string `json:"segmentation_type_name,omitempty"`

	Start    time.Time `json:"start"`
	StartPTS *uint64   `json:"start_pts,omitempty"`
	// PlannedSeconds is the duration the cue-out announced.
	PlannedSeconds *float64 `json:"planned_seconds,omitempty"`
	AutoReturn     bool     `json:"auto_return,omitempty"`

	End           *time.Time `json:"end,omitempty"`
	EndPTS        *uint64    `json:"end_pts,omitempty"`
	ActualSeconds *float64   `json:"actual_seconds,omitempty"`
	EndReason     string     `json:"end_reason,omitempty"`

	// Repeats counts identical cue-outs received while open.
	Repeats int `json:"repeats,omitempty"`
}

// BreakEvent is a change in break state.
type BreakEvent struct {
	Type  string `json:"type"`
	Break Break  `json:"break"`
}

type breakKey struct {
	kind    string
	eventID uint32
	typeID  uint8
}

// Tracker pairs cues into breaks. It works on wall-clock splice times
// (from Timeline), so timestamp jumps in the stream do not confuse it.
// Not safe for concurrent use.
type Tracker struct {
	// Grace is how long after a planned end to wait for the end cue before
	// closing the break as duration_elapsed.
	Grace time.Duration
	// NewID returns a unique break ID (default: 16 random bytes, hex).
	NewID func() string

	open map[breakKey]*Break
}

// NewTracker returns an empty tracker.
func NewTracker() *Tracker {
	return &Tracker{Grace: defaultGrace, NewID: RandomID, open: map[breakKey]*Break{}}
}

// Open returns the currently open breaks, oldest first.
func (t *Tracker) Open() []Break {
	out := make([]Break, 0, len(t.open))
	for _, b := range t.open {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}

// Process applies one cue. at is the cue's splice time in wall-clock terms
// (the received time for immediate cues). It returns the resulting events.
func (t *Tracker) Process(c *Cue, at time.Time) []BreakEvent {
	var ev []BreakEvent
	if c.Error != "" && c.SpliceInsert == nil && len(c.Segmentations) == 0 {
		return nil
	}
	if si := c.SpliceInsert; si != nil {
		k := breakKey{kind: KindSpliceInsert, eventID: si.EventID}
		switch {
		case si.Cancel:
			if b, ok := t.open[k]; ok {
				ev = append(ev, t.close(k, b, at, nil, EndCancelled, BreakCancelled))
			}
		case si.OutOfNetwork:
			ev = append(ev, t.start(k, at, c.SpliceTimePTS, si.DurationSeconds, si.AutoReturn, nil, "")...)
		default:
			if b, ok := t.open[k]; ok {
				ev = append(ev, t.close(k, b, at, c.SpliceTimePTS, EndCueIn, BreakCompleted))
			} else {
				ev = append(ev, BreakEvent{Type: OrphanEnd, Break: Break{
					Kind: KindSpliceInsert, EventID: si.EventID, Start: at, StartPTS: c.SpliceTimePTS,
				}})
			}
		}
	}
	for _, s := range c.Segmentations {
		ev = append(ev, t.segmentation(s, at, c.SpliceTimePTS)...)
	}
	return ev
}

func (t *Tracker) segmentation(s Segmentation, at time.Time, pts *uint64) []BreakEvent {
	if s.Cancel {
		var ev []BreakEvent
		for _, k := range t.sortedKeys() {
			if k.kind == KindSegmentation && k.eventID == s.EventID {
				ev = append(ev, t.close(k, t.open[k], at, nil, EndCancelled, BreakCancelled))
			}
		}
		return ev
	}
	if IsSegmentationStart(s.TypeID) {
		k := breakKey{kind: KindSegmentation, eventID: s.EventID, typeID: s.TypeID}
		typ := s.TypeID
		return t.start(k, at, pts, s.DurationSeconds, s.DurationSeconds != nil, &typ, s.TypeName)
	}
	starts := segStartsFor(s.TypeID)
	if len(starts) == 0 {
		return nil // a point event (e.g. Content Identification): nothing to pair
	}
	for _, st := range starts {
		k := breakKey{kind: KindSegmentation, eventID: s.EventID, typeID: st}
		if b, ok := t.open[k]; ok {
			return []BreakEvent{t.close(k, b, at, pts, EndSegmentation, BreakCompleted)}
		}
	}
	typ := s.TypeID
	return []BreakEvent{{Type: OrphanEnd, Break: Break{
		Kind: KindSegmentation, EventID: s.EventID, TypeID: &typ, TypeName: s.TypeName, Start: at, StartPTS: pts,
	}}}
}

// sameMoment is how close two splice times must be to count as a repeat of
// the same cue-out rather than a new one.
const sameMoment = time.Second

func (t *Tracker) start(k breakKey, at time.Time, pts *uint64, planned *float64, autoReturn bool, typ *uint8, typName string) []BreakEvent {
	var ev []BreakEvent
	if b, ok := t.open[k]; ok {
		if d := at.Sub(b.Start); d < sameMoment && d > -sameMoment {
			b.Repeats++
			return nil
		}
		ev = append(ev, t.close(k, b, at, pts, EndSuperseded, BreakCompleted))
	}
	if len(t.open) >= maxOpen {
		oldest := t.sortedKeys()[0]
		ev = append(ev, t.close(oldest, t.open[oldest], at, nil, EndEvicted, BreakCompleted))
	}
	b := &Break{
		UID:  t.NewID(),
		Kind: k.kind, EventID: k.eventID, TypeID: typ, TypeName: typName,
		Start: at, StartPTS: pts, PlannedSeconds: planned, AutoReturn: autoReturn,
	}
	t.open[k] = b
	return append(ev, BreakEvent{Type: BreakStarted, Break: *b})
}

func (t *Tracker) close(k breakKey, b *Break, at time.Time, pts *uint64, reason, evType string) BreakEvent {
	delete(t.open, k)
	end := at
	b.End = &end
	b.EndPTS = pts
	// Millisecond precision: wall times come from different PCR anchors,
	// so finer digits are noise.
	actual := at.Sub(b.Start).Round(time.Millisecond).Seconds()
	b.ActualSeconds = &actual
	b.EndReason = reason
	return BreakEvent{Type: evType, Break: *b}
}

// Advance closes breaks whose planned duration has passed without an end
// cue. now is the current stream time in wall-clock terms.
func (t *Tracker) Advance(now time.Time) []BreakEvent {
	var ev []BreakEvent
	for _, k := range t.sortedKeys() {
		b := t.open[k]
		if b.PlannedSeconds == nil {
			continue
		}
		end := b.Start.Add(time.Duration(*b.PlannedSeconds * float64(time.Second)))
		switch {
		case b.AutoReturn && now.After(end.Add(t.Grace)):
			ev = append(ev, t.close(k, b, end, nil, EndDuration, BreakCompleted))
		case !b.AutoReturn && now.After(end.Add(missingCueInGrace)):
			ev = append(ev, t.close(k, b, end, nil, EndMissingCueIn, BreakCompleted))
		}
	}
	return ev
}

// sortedKeys returns open keys ordered by start time, for deterministic
// output.
func (t *Tracker) sortedKeys() []breakKey {
	keys := make([]breakKey, 0, len(t.open))
	for k := range t.open {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := t.open[keys[i]], t.open[keys[j]]
		if !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start)
		}
		return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j])
	})
	return keys
}

// RandomID returns 16 random bytes as hex (32 characters).
func RandomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
