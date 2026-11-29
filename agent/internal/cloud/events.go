package cloud

import (
	"encoding/json"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/cue"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/feed"
)

// Event is one record in an agent-events batch
// (packages/schema/agent-events.schema.json).
type Event struct {
	UID           string            `json:"uid"`
	FeedID        string            `json:"feed_id"`
	Type          string            `json:"type"`
	At            time.Time         `json:"at"`
	Summary       string            `json:"summary,omitempty"`
	IsOut         bool              `json:"is_out,omitempty"`
	OutputActions map[string]string `json:"output_actions,omitempty"`
	Cue           *cue.Cue          `json:"cue,omitempty"`
	Break         *cue.Break        `json:"break,omitempty"`
	Stats         *feed.MinuteStats `json:"stats,omitempty"`
}

// FromMonitor converts a monitor event into a control-plane event. ok is
// false for event types the control plane does not store (PMT, PCR jumps,
// orphan cue-ins: the cue itself is stored).
func FromMonitor(feedID string, outputIDs []string, e cue.Event) (ev Event, ok bool) {
	ev = Event{UID: cue.RandomID(), FeedID: feedID, Type: e.Type, At: e.At.UTC()}
	switch e.Type {
	case cue.EventCue:
		c := *e.Cue
		ev.Cue = &c
		ev.Summary = c.Summary()
		ev.IsOut = c.IsOut()
		// Phase 2 has no rules stage: every output keeps every cue.
		if len(outputIDs) > 0 {
			ev.OutputActions = make(map[string]string, len(outputIDs))
			for _, id := range outputIDs {
				ev.OutputActions[id] = "kept"
			}
		}
		return ev, true
	case cue.BreakStarted, cue.BreakCompleted, cue.BreakCancelled:
		b := *e.Break
		ev.Break = &b
		return ev, true
	}
	return ev, false
}

// FromStats converts a minute summary into a control-plane event. The uid
// is derived from feed and minute, so a resend overwrites the same row.
func FromStats(feedID string, s feed.MinuteStats) Event {
	return Event{
		UID:    "stats-" + s.Minute.UTC().Format("200601021504"),
		FeedID: feedID, Type: "feed_stats", At: s.Minute.Add(time.Minute), Stats: &s,
	}
}

// Encode returns the event as one line of JSON.
func (e Event) Encode() ([]byte, error) { return json.Marshal(e) }
