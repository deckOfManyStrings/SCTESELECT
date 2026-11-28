// Package srtio wraps haivision/srtgo with the behavior the agent needs:
// an input that reconnects forever with backoff, and an output listener that
// serves several receivers without letting a slow one block the feed.
package srtio

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/haivision/srtgo"
)

// LivePayloadSize is the largest message SRT live mode carries by default:
// 7 TS packets.
const LivePayloadSize = 1316

var initOnce sync.Once

// Init starts the SRT library and routes its log output to slog.Default().
// It is safe to call more than once.
func Init() {
	initOnce.Do(func() {
		srtgo.InitSRT()
		srtgo.SrtSetLogLevel(srtgo.SrtLogLevelWarning)
		srtgo.SrtSetLogHandler(libsrtLog)
	})
}

// libsrtLog forwards libsrt messages to slog. The accept-poll message is
// expected (we poll Accept with deadlines) and dropped.
func libsrtLog(level srtgo.SrtLogLevel, file string, line int, area, msg string) {
	msg = strings.TrimSpace(msg)
	if strings.Contains(msg, "no pending connection available") {
		return
	}
	lvl := slog.LevelWarn
	if level <= srtgo.SrtLogLevelErr {
		lvl = slog.LevelError
	}
	slog.Default().Log(context.Background(), lvl, msg, "event", "libsrt", "area", area)
}

// Cleanup releases the SRT library at process exit.
func Cleanup() { srtgo.CleanupSRT() }

// Options are SRT socket settings shared by inputs and outputs.
type Options struct {
	Passphrase string // empty = no encryption
	LatencyMS  int    // 0 = library default (120 ms)
	StreamID   string // caller only
}

func (o Options) socketOptions(mode string) map[string]string {
	m := map[string]string{
		"mode":      mode,
		"transtype": "live",
		"blocking":  "0",
	}
	if o.LatencyMS > 0 {
		m["latency"] = strconv.Itoa(o.LatencyMS)
	}
	if o.Passphrase != "" {
		m["passphrase"] = o.Passphrase
		m["pbkeylen"] = "16"
	}
	if o.StreamID != "" && mode == "caller" {
		m["streamid"] = o.StreamID
	}
	return m
}

// SplitHostPort parses "host:port". An empty host is allowed (all
// interfaces, for listeners).
func SplitHostPort(addr string) (string, uint16, error) {
	host, ps, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, err
	}
	p, err := strconv.ParseUint(ps, 10, 16)
	if err != nil || p == 0 {
		return "", 0, fmt.Errorf("invalid port %q", ps)
	}
	if host == "" {
		host = "0.0.0.0"
	}
	if host == "localhost" {
		host = "127.0.0.1" // srtgo only resolves IP literals
	}
	return host, uint16(p), nil
}

// isTimeout reports whether err is an srtgo read/write deadline expiry.
func isTimeout(err error) bool {
	var et *srtgo.SrtEpollTimeout
	return errors.As(err, &et)
}

// Backoff produces exponentially growing, jittered delays.
type Backoff struct {
	Min, Max time.Duration
	n        int
}

// Next returns the next delay: Min, 2*Min, 4*Min ... up to Max, each with
// up to ±20% jitter so many agents don't retry in lockstep.
func (b *Backoff) Next() time.Duration {
	d := b.Min << min(b.n, 20)
	if d > b.Max || d <= 0 {
		d = b.Max
	}
	b.n++
	j := time.Duration(float64(d) * (rand.Float64()*0.4 - 0.2))
	return d + j
}

// Reset starts over from Min.
func (b *Backoff) Reset() { b.n = 0 }

// sleep waits for d or until ctx ends. It reports whether ctx is still live.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// pollInterval bounds every blocking SRT call. srtgo's Close does not wake
// a goroutine blocked in Accept/Read/Write (non-blocking mode only wakes on
// a poll event or a deadline), so instead of closing sockets on cancel we
// use short deadlines and check the context between them.
const pollInterval = 500 * time.Millisecond

// accept waits for a connection, returning (nil, nil, nil) when ctx ends.
func accept(ctx context.Context, l *srtgo.SrtSocket) (*srtgo.SrtSocket, *net.UDPAddr, error) {
	for ctx.Err() == nil {
		l.SetReadDeadline(time.Now().Add(pollInterval))
		s, addr, err := l.Accept()
		if err != nil && isTimeout(err) {
			continue
		}
		return s, addr, err
	}
	return nil, nil, nil
}
