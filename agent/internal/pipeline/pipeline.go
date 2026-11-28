// Package pipeline defines the packet-processing stage interface and the
// chain that runs stages in order.
//
// Stages work on raw TS packets (CLAUDE.md rule 1: packet level only). A
// stage may pass a packet through, drop it, rewrite it, or emit extra
// packets (for later cue injection). Phase 1 runs no stages: the chain is a
// pass-through.
package pipeline

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
)

// Packet is a TS packet plus the time it arrived from the input.
type Packet struct {
	TS      ts.Packet
	Arrival time.Time
}

// Stage processes packets. Process is called once per input packet, in
// order, from a single goroutine. It calls emit zero or more times; emitted
// packets go to the next stage. A stage that returns an error triggers the
// chain's fail-safe for that packet (see Chain).
type Stage interface {
	Name() string
	Process(p Packet, emit func(Packet)) error
	Close() error
}

// Chain runs stages in order.
//
// Fail-safe (CLAUDE.md rule 4): if a stage returns an error or panics, the
// packets it emitted for that input are discarded and the input packet is
// passed on unchanged instead. A bad stage therefore never stops the feed;
// the default safe mode is "pass everything unchanged". Phase 5 adds the
// per-output "strip all cues" safe mode.
type Chain struct {
	stages []Stage
	log    *slog.Logger
	// Errors counts fail-safe activations per stage name.
	Errors map[string]uint64

	bufs [2][]Packet
}

// NewChain builds a chain. With no stages it is a pass-through.
func NewChain(log *slog.Logger, stages ...Stage) *Chain {
	return &Chain{stages: stages, log: log, Errors: map[string]uint64{}}
}

// Len returns the number of stages.
func (c *Chain) Len() int { return len(c.stages) }

// Process runs p through every stage and calls out for each resulting
// packet.
func (c *Chain) Process(p Packet, out func(Packet)) {
	if len(c.stages) == 0 {
		out(p)
		return
	}
	cur := append(c.bufs[0][:0], p)
	next := c.bufs[1][:0]
	for _, s := range c.stages {
		next = next[:0]
		for _, in := range cur {
			mark := len(next)
			err := runStage(s, in, func(o Packet) { next = append(next, o) })
			if err != nil {
				next = append(next[:mark], in)
				c.Errors[s.Name()]++
				// Log the first error and then every 1000th, to avoid floods.
				if n := c.Errors[s.Name()]; n == 1 || n%1000 == 0 {
					c.log.Warn("stage failed; passing packet unchanged",
						"event", "stage_error", "stage", s.Name(), "error", err.Error(), "count", n)
				}
			}
		}
		cur, next = next, cur
	}
	for _, o := range cur {
		out(o)
	}
	c.bufs[0], c.bufs[1] = cur[:0], next[:0]
}

// Close closes every stage and returns the first error.
func (c *Chain) Close() error {
	var first error
	for _, s := range c.stages {
		if err := s.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func runStage(s Stage, p Packet, emit func(Packet)) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in stage %s: %v", s.Name(), r)
		}
	}()
	return s.Process(p, emit)
}
