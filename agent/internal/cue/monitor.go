package cue

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/demux"
)

// Event types emitted by Monitor besides the break event types.
const (
	EventCue              = "cue"
	EventPMT              = "pmt"
	EventPCRDiscontinuity = "pcr_discontinuity"
)

// Event is anything the monitor reports. Exactly one of Cue, Break or PMT
// is set (none for pcr_discontinuity).
type Event struct {
	Type  string         `json:"type"`
	At    time.Time      `json:"at"`
	Cue   *Cue           `json:"cue,omitempty"`
	Break *Break         `json:"break,omitempty"`
	PMT   *demux.PMTInfo `json:"pmt,omitempty"`
}

// Monitor implements demux.Handler: it decodes cues, times them, pairs them
// into breaks, logs everything as structured JSON and passes events to an
// optional sink (Phase 2 sends these to the control plane).
//
// A bad cue never escapes: decode errors are logged and reported as a cue
// with Error set, and panics are recovered.
type Monitor struct {
	log     *slog.Logger
	sink    func(Event)
	tl      Timeline
	tracker *Tracker
}

// NewMonitor returns a monitor. sink may be nil.
func NewMonitor(log *slog.Logger, sink func(Event)) *Monitor {
	return &Monitor{log: log, sink: sink, tracker: NewTracker()}
}

// SetIDGenerator replaces the break ID generator (tests use a counter for
// deterministic output).
func (m *Monitor) SetIDGenerator(fn func() string) { m.tracker.NewID = fn }

// Timeline exposes the PTS-to-wall-clock mapping (read-only use).
func (m *Monitor) Timeline() *Timeline { return &m.tl }

// OpenBreaks returns breaks still waiting for their end.
func (m *Monitor) OpenBreaks() []Break { return m.tracker.Open() }

func (m *Monitor) emit(e Event) {
	if m.sink != nil {
		m.sink(e)
	}
}

// OnPMT implements demux.Handler.
func (m *Monitor) OnPMT(info demux.PMTInfo, arrival time.Time) {
	defer m.recover("pmt")
	attrs := []any{"event", "pmt", "program_number", info.ProgramNumber, "pmt_pid", info.PMTPID,
		"pcr_pid", info.PCRPID, "cue_pids", info.CuePIDs, "streams", info.Streams}
	if len(info.CuePIDs) == 0 {
		m.log.Warn("program found, but it has no SCTE-35 stream", attrs...)
	} else {
		m.log.Info(fmt.Sprintf("program found, cues on PID %#x", info.CuePIDs[0]), attrs...)
	}
	m.emit(Event{Type: EventPMT, At: arrival, PMT: &info})
}

// OnPCR implements demux.Handler.
func (m *Monitor) OnPCR(pcr uint64, discontinuity bool, arrival time.Time) {
	defer m.recover("pcr")
	if m.tl.Observe(pcr, arrival, discontinuity) {
		m.log.Info("stream timestamps jumped (source switch or loop)",
			"event", EventPCRDiscontinuity, "pcr", pcr, "flagged", discontinuity)
		m.emit(Event{Type: EventPCRDiscontinuity, At: arrival})
	}
	m.breakEvents(m.tracker.Advance(arrival), arrival)
}

// OnSection implements demux.Handler.
func (m *Monitor) OnSection(pid uint16, section []byte, arrival time.Time) {
	defer m.recover("cue")
	c, err := Decode(section)
	c.PID = pid
	c.ReceivedAt = arrival
	at := arrival
	if c.SpliceTimePTS != nil {
		if w, ok := m.tl.ToWall(*c.SpliceTimePTS); ok {
			c.SpliceTime = &w
			at = w
		}
	}
	if err != nil {
		m.log.Warn(c.Summary(), "event", EventCue, "error", err.Error(), "cue", c)
	} else {
		m.log.Info(c.Summary(), "event", EventCue, "cue", c)
	}
	m.emit(Event{Type: EventCue, At: arrival, Cue: &c})
	m.breakEvents(m.tracker.Process(&c, at), arrival)
}

func (m *Monitor) breakEvents(evs []BreakEvent, now time.Time) {
	for _, e := range evs {
		b := e.Break
		switch e.Type {
		case BreakStarted:
			m.log.Info(breakLabel(b)+" started", "event", e.Type, "break", b)
		case BreakCompleted:
			lvl := slog.LevelInfo
			if b.EndReason == EndMissingCueIn || b.EndReason == EndEvicted {
				lvl = slog.LevelWarn
			}
			m.log.Log(context.Background(), lvl, fmt.Sprintf("%s ended after %s (%s)", breakLabel(b),
				fmtSeconds(*b.ActualSeconds), b.EndReason), "event", e.Type, "break", b)
		case BreakCancelled:
			m.log.Info(breakLabel(b)+" cancelled", "event", e.Type, "break", b)
		case OrphanEnd:
			m.log.Warn(breakLabel(b)+" end received with no matching start", "event", e.Type, "break", b)
		}
		m.emit(Event{Type: e.Type, At: now, Break: &b})
	}
}

func breakLabel(b Break) string {
	if b.Kind == KindSpliceInsert {
		return fmt.Sprintf("Ad break (event %d)", b.EventID)
	}
	return fmt.Sprintf("%s (event %d)", b.TypeName, b.EventID)
}

func (m *Monitor) recover(where string) {
	if r := recover(); r != nil {
		m.log.Error("recovered from panic while handling stream data",
			"event", "monitor_panic", "where", where, "panic", fmt.Sprint(r))
	}
}
