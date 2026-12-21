package srtio

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/haivision/srtgo"
)

// Input receives one SRT stream, as caller or listener, and keeps doing so:
// connection failures and input loss are logged and retried with backoff.
// It never returns because of a network problem, only when ctx ends.
type Input struct {
	Mode    string // "caller" or "listener"
	Address string // host:port
	Options Options
	Log     *slog.Logger

	// ReadTimeout is how long without data before the input counts as lost.
	ReadTimeout time.Duration
	// Backoff between reconnect attempts.
	Backoff Backoff

	// Called from Run's goroutine.
	OnConnect func(remote string)
	OnData    func(b []byte)
	OnLost    func(err error)

	mu  sync.Mutex
	cur *srtgo.SrtSocket // connected socket, for Stats
}

// InputStats are SRT receive statistics since the previous Stats call
// (libsrt resets its interval counters on each read), plus RTT now.
type InputStats struct {
	MbpsRecv        float64 `json:"mbps_recv"`
	PacketsReceived int64   `json:"packets_received"`
	PacketsLost     int     `json:"packets_lost"`
	PacketsRetrans  int     `json:"packets_retransmitted"`
	PacketsDropped  int     `json:"packets_dropped"`
	RTTms           float64 `json:"rtt_ms"`
	LatencyMS       int     `json:"latency_ms"`
}

// Stats returns receive statistics for the current connection; ok is false
// when not connected. Call it from one place only (it resets the interval
// counters).
func (in *Input) Stats() (st InputStats, ok bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.cur == nil {
		return st, false
	}
	s, err := in.cur.Stats()
	if err != nil {
		return st, false
	}
	return InputStats{
		MbpsRecv: s.MbpsRecvRate, PacketsReceived: s.PktRecv, PacketsLost: s.PktRcvLoss,
		PacketsRetrans: s.PktRcvRetrans, PacketsDropped: s.PktRcvDrop, RTTms: s.MsRTT, LatencyMS: s.MsRcvTsbPdDelay,
	}, true
}

func (in *Input) setCurrent(s *srtgo.SrtSocket) {
	in.mu.Lock()
	in.cur = s
	in.mu.Unlock()
}

func (in *Input) defaults() {
	if in.ReadTimeout == 0 {
		in.ReadTimeout = 5 * time.Second
	}
	if in.Backoff.Min == 0 {
		in.Backoff.Min = 500 * time.Millisecond
	}
	if in.Backoff.Max == 0 {
		in.Backoff.Max = 10 * time.Second
	}
	if in.OnConnect == nil {
		in.OnConnect = func(string) {}
	}
	if in.OnLost == nil {
		in.OnLost = func(error) {}
	}
}

// Run receives until ctx ends.
func (in *Input) Run(ctx context.Context) error {
	in.defaults()
	host, port, err := SplitHostPort(in.Address)
	if err != nil {
		return fmt.Errorf("input address: %w", err)
	}
	Init()
	if in.Mode == "listener" {
		return in.runListener(ctx, host, port)
	}
	return in.runCaller(ctx, host, port)
}

func (in *Input) runCaller(ctx context.Context, host string, port uint16) error {
	attempt := 0
	for ctx.Err() == nil {
		attempt++
		s := srtgo.NewSrtSocket(host, port, in.Options.socketOptions("caller"))
		if s == nil {
			in.Log.Error("could not create SRT socket", "event", "input_error")
			if !sleep(ctx, in.Backoff.Next()) {
				break
			}
			continue
		}
		err := s.Connect() // bounded by SRT's connect timeout (3 s)
		if err != nil {
			s.Close()
			if ctx.Err() != nil {
				break
			}
			d := in.Backoff.Next()
			// The first failure is worth a warning; repeats are quieter.
			lvl := slog.LevelInfo
			if attempt == 1 {
				lvl = slog.LevelWarn
			}
			in.Log.Log(ctx, lvl, "could not connect to input; retrying",
				"event", "input_connect_failed", "address", in.Address, "error", err.Error(),
				"attempt", attempt, "retry_in", d.Round(time.Millisecond).String())
			if !sleep(ctx, d) {
				break
			}
			continue
		}
		attempt = 0
		in.Backoff.Reset()
		in.serve(ctx, s, in.Address)
		s.Close()
		if !sleep(ctx, in.Backoff.Next()) {
			break
		}
	}
	return ctx.Err()
}

func (in *Input) runListener(ctx context.Context, host string, port uint16) error {
	for ctx.Err() == nil {
		l := srtgo.NewSrtSocket(host, port, in.Options.socketOptions("listener"))
		if l == nil {
			in.Log.Error("could not create SRT socket", "event", "input_error")
			if !sleep(ctx, in.Backoff.Next()) {
				break
			}
			continue
		}
		if err := l.Listen(1); err != nil {
			l.Close()
			d := in.Backoff.Next()
			in.Log.Warn("could not listen for input; retrying", "event", "input_listen_failed",
				"address", in.Address, "error", err.Error(), "retry_in", d.Round(time.Millisecond).String())
			if !sleep(ctx, d) {
				break
			}
			continue
		}
		in.Log.Info("waiting for input sender", "event", "input_listening", "address", in.Address)
		for ctx.Err() == nil {
			s, addr, err := accept(ctx, l)
			if err != nil {
				in.Log.Warn("accept failed", "event", "input_error", "error", err.Error())
				break
			}
			if s == nil {
				break // ctx ended
			}
			in.Backoff.Reset()
			remote := ""
			if addr != nil {
				remote = addr.String()
			}
			in.serve(ctx, s, remote)
			s.Close()
		}
		l.Close()
		if !sleep(ctx, in.Backoff.Next()) {
			break
		}
	}
	return ctx.Err()
}

// serve reads from a connected socket until it fails or goes quiet.
func (in *Input) serve(ctx context.Context, s *srtgo.SrtSocket, remote string) {
	in.Log.Info("input connected", "event", "input_connected", "address", in.Address, "remote", remote)
	in.setCurrent(s)
	defer in.setCurrent(nil)
	in.OnConnect(remote)
	buf := make([]byte, 1500)
	var total uint64
	start := time.Now()
	var lost error
	lastData := time.Now()
	for {
		if ctx.Err() != nil {
			return
		}
		s.SetReadDeadline(time.Now().Add(min(pollInterval, in.ReadTimeout)))
		n, err := s.Read(buf)
		if err != nil {
			if isTimeout(err) {
				if time.Since(lastData) < in.ReadTimeout {
					continue
				}
				lost = fmt.Errorf("no data for %s", in.ReadTimeout)
			} else {
				lost = err
			}
			if ctx.Err() != nil {
				return
			}
			break
		}
		lastData = time.Now()
		if n == 0 {
			lost = errors.New("connection closed by sender")
			break
		}
		total += uint64(n)
		in.OnData(buf[:n])
	}
	in.Log.Warn("input lost; reconnecting", "event", "input_lost", "address", in.Address,
		"error", lost.Error(), "bytes", total, "connected_for", time.Since(start).Round(time.Second).String())
	in.OnLost(lost)
}
