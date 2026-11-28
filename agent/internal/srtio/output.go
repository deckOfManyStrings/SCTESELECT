package srtio

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/haivision/srtgo"
)

// Output is an SRT listener that sends the feed to every connected
// receiver. Each receiver has its own queue and goroutine: Write never
// blocks, and a receiver that falls behind is disconnected without
// affecting the others (CLAUDE.md rule 5).
type Output struct {
	Address string
	Options Options
	Log     *slog.Logger
	// MaxReceivers caps simultaneous receivers (default 4).
	MaxReceivers int
	// QueueMessages is each receiver's queue length in SRT messages
	// (default 1024, about 2.7 s at 4 Mb/s).
	QueueMessages int

	initOnce  sync.Once
	readyOnce sync.Once
	mu        sync.Mutex
	receivers map[*receiver]struct{}
	ready     chan struct{}
}

type receiver struct {
	remote  string
	q       chan []byte
	dropped atomic.Bool
}

func (o *Output) defaults() {
	o.initOnce.Do(func() {
		if o.MaxReceivers == 0 {
			o.MaxReceivers = 4
		}
		if o.QueueMessages == 0 {
			o.QueueMessages = 1024
		}
		o.receivers = map[*receiver]struct{}{}
		o.ready = make(chan struct{})
	})
}

// Ready is closed once the listener is accepting connections.
func (o *Output) Ready() <-chan struct{} {
	o.defaults()
	return o.ready
}

// Receivers returns the number of connected receivers.
func (o *Output) Receivers() int {
	o.defaults()
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.receivers)
}

// Write queues one message (at most LivePayloadSize bytes) for every
// receiver. It copies b and never blocks.
func (o *Output) Write(b []byte) {
	o.defaults()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.receivers) == 0 {
		return
	}
	msg := append([]byte(nil), b...)
	for r := range o.receivers {
		select {
		case r.q <- msg:
		default:
			// Queue full: this receiver is too slow. Drop it, keep the rest.
			if r.dropped.CompareAndSwap(false, true) {
				close(r.q)
				delete(o.receivers, r)
				o.Log.Warn("output receiver too slow; disconnecting it", "event", "receiver_dropped",
					"address", o.Address, "remote", r.remote)
			}
		}
	}
}

// Run listens and serves receivers until ctx ends. If the listener cannot
// be opened it retries with backoff.
func (o *Output) Run(ctx context.Context) error {
	o.defaults()
	host, port, err := SplitHostPort(o.Address)
	if err != nil {
		return fmt.Errorf("output address: %w", err)
	}
	Init()
	b := Backoff{Min: time.Second, Max: 10 * time.Second}
	var wg sync.WaitGroup
	defer wg.Wait()
	for ctx.Err() == nil {
		l := srtgo.NewSrtSocket(host, port, o.Options.socketOptions("listener"))
		if l == nil {
			if !sleep(ctx, b.Next()) {
				break
			}
			continue
		}
		if err := l.Listen(o.MaxReceivers); err != nil {
			l.Close()
			d := b.Next()
			o.Log.Error("could not open output listener; retrying", "event", "output_listen_failed",
				"address", o.Address, "error", err.Error(), "retry_in", d.Round(time.Millisecond).String())
			if !sleep(ctx, d) {
				break
			}
			continue
		}
		b.Reset()
		o.Log.Info("output listening", "event", "output_listening", "address", o.Address)
		o.readyOnce.Do(func() { close(o.ready) })
		for ctx.Err() == nil {
			s, addr, err := accept(ctx, l)
			if err != nil {
				o.Log.Warn("output accept failed", "event", "output_error", "error", err.Error())
				break
			}
			if s == nil {
				break // ctx ended
			}
			remote := ""
			if addr != nil {
				remote = addr.String()
			}
			r := &receiver{remote: remote, q: make(chan []byte, o.QueueMessages)}
			o.mu.Lock()
			full := len(o.receivers) >= o.MaxReceivers
			if !full {
				o.receivers[r] = struct{}{}
			}
			n := len(o.receivers)
			o.mu.Unlock()
			if full {
				o.Log.Warn("output has too many receivers; refusing one", "event", "receiver_refused",
					"remote", remote, "max", o.MaxReceivers)
				s.Close()
				continue
			}
			o.Log.Info("output receiver connected", "event", "receiver_connected",
				"address", o.Address, "remote", remote, "receivers", n)
			wg.Add(1)
			go func() {
				defer wg.Done()
				o.serve(ctx, s, r)
			}()
		}
		l.Close()
	}
	// Disconnect everyone.
	o.mu.Lock()
	for r := range o.receivers {
		if r.dropped.CompareAndSwap(false, true) {
			close(r.q)
		}
		delete(o.receivers, r)
	}
	o.mu.Unlock()
	return ctx.Err()
}

func (o *Output) serve(ctx context.Context, s *srtgo.SrtSocket, r *receiver) {
	defer func() {
		s.Close()
		o.mu.Lock()
		if _, ok := o.receivers[r]; ok && r.dropped.CompareAndSwap(false, true) {
			close(r.q)
			delete(o.receivers, r)
		}
		n := len(o.receivers)
		o.mu.Unlock()
		o.Log.Info("output receiver disconnected", "event", "receiver_disconnected",
			"address", o.Address, "remote", r.remote, "receivers", n)
	}()
	for {
		var msg []byte
		select {
		case <-ctx.Done():
			return
		case m, ok := <-r.q:
			if !ok {
				return
			}
			msg = m
		}
		s.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if _, err := s.Write(msg); err != nil {
			if ctx.Err() == nil {
				o.Log.Info("output receiver write failed", "event", "receiver_error",
					"remote", r.remote, "error", err.Error())
			}
			return
		}
	}
}
