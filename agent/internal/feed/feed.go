// Package feed runs one feed: SRT input -> stage chain -> SRT output, with
// a read-only monitor tap (demux + cue parser) on the side.
//
// The forwarding path never waits on the monitor. Packets are copied to the
// monitor through a bounded queue; if the monitor falls behind, the copy is
// dropped (and counted) and the output is unaffected.
package feed

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/config"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/cue"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/demux"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/pipeline"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/srtio"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
)

// tapQueue is the monitor queue length in input messages (about 3 s of a
// 4 Mb/s feed at 7 packets per message).
const tapQueue = 1024

// packetsPerMessage is how many TS packets fit one SRT live message.
const packetsPerMessage = srtio.LivePayloadSize / ts.PacketSize

// Options are extra knobs, mostly for tests.
type Options struct {
	// Sink receives every monitor event (cues, breaks, PMT). Optional.
	// Called from the monitor goroutine.
	Sink func(cue.Event)
	// Stages to run between input and output. Phase 1: none.
	Stages []pipeline.Stage
	// StatsEvery is how often to emit stats (default: every wall-clock
	// minute; negative disables).
	StatsEvery time.Duration
	// OnStats receives each MinuteStats. Optional.
	OnStats func(MinuteStats)
}

// Feed is one running feed.
type Feed struct {
	cfg  config.Feed
	log  *slog.Logger
	opts Options

	in    *srtio.Input
	out   *srtio.Output
	chain *pipeline.Chain

	framer ts.Framer
	batch  []byte
	tap    chan []pipeline.Packet

	connected atomic.Bool
	stats     stats
}

type stats struct {
	bytesIn, packetsIn, messagesOut atomic.Uint64
	tapDropped, cues, reconnects    atomic.Uint64
	resyncSkipped                   atomic.Uint64
}

// New builds a feed from config. Call Run to start it.
func New(cfg config.Feed, log *slog.Logger, opts Options) *Feed {
	log = log.With("feed", cfg.Name)
	f := &Feed{cfg: cfg, log: log, opts: opts,
		chain: pipeline.NewChain(log, opts.Stages...),
		batch: make([]byte, 0, srtio.LivePayloadSize),
		tap:   make(chan []pipeline.Packet, tapQueue),
	}
	if f.opts.StatsEvery == 0 {
		f.opts.StatsEvery = time.Minute
	}
	f.out = &srtio.Output{
		Address: cfg.Output.Address,
		Options: srtio.Options{
			LatencyMS:  cfg.Output.SRT.LatencyMS,
			Passphrase: cfg.Output.SRT.Passphrase,
		},
		MaxReceivers: cfg.Output.MaxReceivers,
		Log:          log.With("side", "output"),
	}
	f.in = &srtio.Input{
		Mode:    cfg.Input.Mode,
		Address: cfg.Input.Address,
		Options: srtio.Options{
			LatencyMS:  cfg.Input.SRT.LatencyMS,
			Passphrase: cfg.Input.SRT.Passphrase,
			StreamID:   cfg.Input.StreamID,
		},
		ReadTimeout: time.Duration(cfg.Input.ReadTimeoutMS) * time.Millisecond,
		Log:         log.With("side", "input"),
		OnConnect: func(string) {
			f.connected.Store(true)
		},
		OnData: f.onData,
		OnLost: func(error) {
			f.connected.Store(false)
			f.stats.reconnects.Add(1)
			f.framer.Reset()
			f.flush()
		},
	}
	return f
}

// Connected reports whether the input is currently connected.
func (f *Feed) Connected() bool { return f.connected.Load() }

// Receivers returns the number of receivers on the output.
func (f *Feed) Receivers() int { return f.out.Receivers() }

// OutputReady is closed when the output listener is up.
func (f *Feed) OutputReady() <-chan struct{} { return f.out.Ready() }

// Run runs the feed until ctx ends. Network problems are retried forever
// inside; Run only returns when ctx is done.
func (f *Feed) Run(ctx context.Context) error {
	f.log.Info("feed starting", "event", "feed_starting",
		"input_mode", f.cfg.Input.Mode, "input", f.cfg.Input.Address,
		"output", f.cfg.Output.Address, "stages", f.chain.Len())
	var wg sync.WaitGroup
	run := func(name string, fn func(context.Context) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.guard(ctx, name, fn)
		}()
	}
	run("output", f.out.Run)
	run("monitor", f.runMonitor)
	run("input", f.in.Run)
	if f.opts.StatsEvery > 0 {
		run("stats", f.runStats)
	}
	wg.Wait()
	f.chain.Close()
	f.log.Info("feed stopped", "event", "feed_stopped")
	return ctx.Err()
}

// guard runs fn and restarts it after a panic or unexpected return, so one
// broken part never takes the feed down.
func (f *Feed) guard(ctx context.Context, name string, fn func(context.Context) error) {
	b := srtio.Backoff{Min: 500 * time.Millisecond, Max: 10 * time.Second}
	for ctx.Err() == nil {
		err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("panic: %v", r)
				}
			}()
			return fn(ctx)
		}()
		if ctx.Err() != nil {
			return
		}
		d := b.Next()
		f.log.Error("feed component stopped unexpectedly; restarting", "event", "component_restart",
			"component", name, "error", fmt.Sprint(err), "retry_in", d.Round(time.Millisecond).String())
		t := time.NewTimer(d)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return
		}
	}
}

// onData handles one message from the input. It runs on the input
// goroutine and must stay fast: frame, run stages, send, tap.
func (f *Feed) onData(b []byte) {
	now := time.Now()
	f.stats.bytesIn.Add(uint64(len(b)))
	tapped := make([]pipeline.Packet, 0, len(b)/ts.PacketSize+1)
	f.framer.Push(b, func(p *ts.Packet) {
		f.stats.packetsIn.Add(1)
		pkt := pipeline.Packet{TS: *p, Arrival: now}
		tapped = append(tapped, pkt)
		f.chain.Process(pkt, f.emit)
	})
	f.stats.resyncSkipped.Store(f.framer.Skipped())
	// Keep message boundaries: flush at the end of each input message so
	// aligned input leaves exactly as it came in.
	f.flush()
	if len(tapped) > 0 {
		select {
		case f.tap <- tapped:
		default:
			if n := f.stats.tapDropped.Add(1); n == 1 || n%1000 == 0 {
				f.log.Warn("cue monitor is behind; skipping some packets (output unaffected)",
					"event", "monitor_behind", "dropped_messages", n)
			}
		}
	}
}

func (f *Feed) emit(p pipeline.Packet) {
	f.batch = append(f.batch, p.TS[:]...)
	if len(f.batch) >= packetsPerMessage*ts.PacketSize {
		f.flush()
	}
}

func (f *Feed) flush() {
	if len(f.batch) == 0 {
		return
	}
	f.out.Write(f.batch)
	f.stats.messagesOut.Add(1)
	f.batch = f.batch[:0]
}

func (f *Feed) runMonitor(ctx context.Context) error {
	sink := func(e cue.Event) {
		if e.Type == cue.EventCue {
			f.stats.cues.Add(1)
		}
		if f.opts.Sink != nil {
			f.opts.Sink(e)
		}
	}
	m := cue.NewMonitor(f.log.With("side", "monitor"), sink)
	return demux.New(f.log.With("side", "demux"), m).Run(ctx, &tapSource{ctx: ctx, ch: f.tap})
}

// MinuteStats summarizes one minute of a feed. Counters are deltas for
// that minute; Receivers and InputConnected are sampled at the end.
type MinuteStats struct {
	Minute          time.Time `json:"minute"`
	InputConnected  bool      `json:"input_connected"`
	BytesIn         uint64    `json:"bytes_in"`
	PacketsIn       uint64    `json:"packets_in"`
	InputMbps       float64   `json:"input_mbps"`
	Cues            uint64    `json:"cues"`
	InputReconnects uint64    `json:"input_reconnects"`
	MonitorDropped  uint64    `json:"monitor_dropped"`
	Receivers       int       `json:"receivers"`
}

// Status is the feed's live state, for heartbeats.
type Status struct {
	FeedID         string `json:"feed_id"`
	Name           string `json:"name"`
	InputConnected bool   `json:"input_connected"`
	Receivers      int    `json:"receivers"`
	BytesIn        uint64 `json:"bytes_in"`
	Cues           uint64 `json:"cues"`
	Reconnects     uint64 `json:"input_reconnects"`
	// SRT receive stats since the previous Status call (heartbeat interval).
	SRT *srtio.InputStats `json:"srt,omitempty"`
}

// Status returns the feed's live state. Call it from one place (the
// heartbeat): SRT interval counters reset on each call.
func (f *Feed) Status() Status {
	st := Status{
		FeedID: f.cfg.ID, Name: f.cfg.Name, InputConnected: f.Connected(), Receivers: f.Receivers(),
		BytesIn: f.stats.bytesIn.Load(), Cues: f.stats.cues.Load(), Reconnects: f.stats.reconnects.Load(),
	}
	if s, ok := f.in.Stats(); ok {
		st.SRT = &s
	}
	return st
}

// runStats emits a MinuteStats at each wall-clock minute boundary (or every
// StatsEvery in tests) to the log and to Options.OnStats.
func (f *Feed) runStats(ctx context.Context) error {
	type snap struct{ bytes, packets, cues, reconnects, dropped uint64 }
	take := func() snap {
		return snap{f.stats.bytesIn.Load(), f.stats.packetsIn.Load(), f.stats.cues.Load(),
			f.stats.reconnects.Load(), f.stats.tapDropped.Load()}
	}
	prev := take()
	start := time.Now()
	for {
		// Next boundary: the top of the next minute, so rows line up with
		// feed_stats_minutely.minute.
		wait := time.Until(time.Now().Truncate(time.Minute).Add(time.Minute))
		if f.opts.StatsEvery != time.Minute {
			wait = f.opts.StatsEvery
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
		now := time.Now()
		cur := take()
		secs := now.Sub(start).Seconds()
		ms := MinuteStats{
			// The minute this summary covers (the one that just ended).
			Minute:          now.Add(-time.Second).Truncate(time.Minute).UTC(),
			InputConnected:  f.Connected(),
			BytesIn:         cur.bytes - prev.bytes,
			PacketsIn:       cur.packets - prev.packets,
			Cues:            cur.cues - prev.cues,
			InputReconnects: cur.reconnects - prev.reconnects,
			MonitorDropped:  cur.dropped - prev.dropped,
			Receivers:       f.Receivers(),
		}
		if secs > 0 {
			ms.InputMbps = float64(ms.BytesIn) * 8 / secs / 1e6
		}
		prev, start = cur, now
		f.log.Info("feed stats", "event", "feed_stats", "stats", ms,
			"resync_bytes_skipped", f.stats.resyncSkipped.Load(), "messages_out", f.stats.messagesOut.Load())
		if f.opts.OnStats != nil {
			f.opts.OnStats(ms)
		}
	}
}

// tapSource feeds tapped packets to the demuxer.
type tapSource struct {
	ctx context.Context
	ch  <-chan []pipeline.Packet
	cur []pipeline.Packet
}

func (s *tapSource) Next() (pipeline.Packet, error) {
	for len(s.cur) == 0 {
		select {
		case <-s.ctx.Done():
			return pipeline.Packet{}, s.ctx.Err()
		case s.cur = <-s.ch:
		}
	}
	p := s.cur[0]
	s.cur = s.cur[1:]
	return p, nil
}
