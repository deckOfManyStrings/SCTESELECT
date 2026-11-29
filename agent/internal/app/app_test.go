package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/srtio"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func freeAddr(t *testing.T) string {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return "127.0.0.1:" + strconv.Itoa(c.LocalAddr().(*net.UDPAddr).Port)
}

// fakeCP is a fake control plane (the three agent Edge Functions).
type fakeCP struct {
	mu         sync.Mutex
	down       bool
	config     string
	events     []map[string]any
	heartbeats []map[string]any
	uids       map[string]bool
}

func (f *fakeCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		w.WriteHeader(503)
		return
	}
	switch r.URL.Path {
	case "/agent-config":
		w.Header().Set("ETag", `"v1"`)
		io.WriteString(w, f.config)
	case "/agent-events":
		var body struct {
			Events []map[string]any `json:"events"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		acc, dup := 0, 0
		for _, e := range body.Events {
			uid := e["uid"].(string)
			if f.uids[uid] {
				dup++
				continue
			}
			f.uids[uid] = true
			f.events = append(f.events, e)
			acc++
		}
		fmt.Fprintf(w, `{"accepted":%d,"duplicates":%d,"rejected":[]}`, acc, dup)
	case "/agent-heartbeat":
		var hb map[string]any
		json.NewDecoder(r.Body).Decode(&hb)
		f.heartbeats = append(f.heartbeats, hb)
		io.WriteString(w, `{"server_time":"2026-01-01T00:00:00Z","config_version":"v1"}`)
	default:
		w.WriteHeader(404)
	}
}

func (f *fakeCP) setDown(d bool) { f.mu.Lock(); f.down = d; f.mu.Unlock() }

func (f *fakeCP) count(typ string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, e := range f.events {
		if e["type"] == typ {
			n++
		}
	}
	return n
}

func (f *fakeCP) lastHeartbeat() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.heartbeats) == 0 {
		return nil
	}
	return f.heartbeats[len(f.heartbeats)-1]
}

func configJSON(src, out string) string {
	return fmt.Sprintf(`{"config_version":"v1",
	 "agent":{"id":"00000000-0000-4000-8000-00000000c001","org_id":"o","name":"test"},
	 "feeds":[{"id":"00000000-0000-4000-8000-00000000d001","name":"Test","enabled":true,
	   "input":{"mode":"caller","address":%q,"latency_ms":120,"passphrase":"","stream_id":"","read_timeout_ms":2000},
	   "outputs":[{"id":"00000000-0000-4000-8000-00000000e001","name":"out","enabled":true,"address":%q,
	     "latency_ms":120,"passphrase":"","max_receivers":4,"safe_mode":"pass","rule_set":null}]}]}`, src, out)
}

func waitFor(t *testing.T, ctx context.Context, what string, cond func() bool) {
	t.Helper()
	for !cond() {
		if ctx.Err() != nil {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// source serves the golden clip as an SRT listener, like the test stream.
type source struct {
	out    *srtio.Output
	cancel context.CancelFunc
	done   chan struct{}
}

func startSource(ctx context.Context, addr string) *source {
	sctx, cancel := context.WithCancel(ctx)
	s := &source{out: &srtio.Output{Address: addr, Log: quiet(), Options: srtio.Options{LatencyMS: 120}}, cancel: cancel, done: make(chan struct{})}
	go func() { s.out.Run(sctx); close(s.done) }()
	return s
}

func (s *source) play(t *testing.T, ctx context.Context) {
	t.Helper()
	clip, err := os.ReadFile("../../../testdata/scte-loop-skeleton.ts")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, "agent connected to source", func() bool { return s.out.Receivers() == 1 })
	msg := 7 * ts.PacketSize
	for off := 0; off < len(clip); off += msg {
		s.out.Write(clip[off:min(off+msg, len(clip))])
		if (off/msg)%4 == 0 {
			time.Sleep(time.Millisecond)
		}
	}
}

func (s *source) stop() { s.cancel(); <-s.done }

func newApp(t *testing.T, cp *httptest.Server, stateDir string) *App {
	t.Helper()
	a, err := New(Options{
		APIURL: cp.URL, Token: "test-token-0123456789", StateDir: stateDir, Version: "test", Log: quiet(),
		HeartbeatEvery: 100 * time.Millisecond, ConfigPollEvery: 200 * time.Millisecond,
		FeedStatsEvery: 200 * time.Millisecond, SenderLinger: 10 * time.Millisecond,
		ConfigFetchRetry: srtio.Backoff{Min: 50 * time.Millisecond, Max: 200 * time.Millisecond},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAgentReportsAndSurvivesOutages(t *testing.T) {
	if testing.Short() {
		t.Skip("network test")
	}
	srtio.Init()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	srcAddr, outAddr := freeAddr(t), freeAddr(t)
	fcp := &fakeCP{config: configJSON(srcAddr, outAddr), uids: map[string]bool{}}
	cp := httptest.NewServer(fcp)
	defer cp.Close()
	state := t.TempDir()

	// --- Run 1: control plane up, then down during the clip. -------------
	actx, acancel := context.WithCancel(ctx)
	a := newApp(t, cp, state)
	adone := make(chan struct{})
	go func() { a.Run(actx); close(adone) }()

	src := startSource(ctx, srcAddr)
	waitFor(t, ctx, "heartbeat with feed status", func() bool {
		hb := fcp.lastHeartbeat()
		if hb == nil {
			return false
		}
		feeds, _ := hb["feeds"].([]any)
		return len(feeds) == 1 && hb["config_source"] == "control_plane"
	})

	// Supabase goes away; the stream keeps flowing and events are queued.
	fcp.setDown(true)
	src.play(t, ctx)
	waitFor(t, ctx, "events queued while down", func() bool { return a.Queue().Len() >= 7+3 })
	if fcp.count("cue") != 0 {
		t.Fatal("events delivered while the control plane was down?")
	}
	// It comes back: everything arrives, exactly once.
	fcp.setDown(false)
	waitFor(t, ctx, "queued events delivered", func() bool {
		return fcp.count("cue") == 7 && fcp.count("break_completed") == 3 && a.Queue().Len() == 0
	})
	waitFor(t, ctx, "minute stats", func() bool { return fcp.count("feed_stats") > 0 })
	acancel()
	<-adone
	src.stop()

	// --- Run 2: control plane down at startup -> start from cache. ------
	fcp.setDown(true)
	a2 := newApp(t, cp, state)
	a2ctx, a2cancel := context.WithCancel(ctx)
	defer a2cancel()
	go a2.Run(a2ctx)
	src2 := startSource(ctx, srcAddr)
	defer src2.stop()
	waitFor(t, ctx, "feed running from cached config", func() bool {
		fs := a2.Feeds()
		return len(fs) == 1 && fs[0].Connected()
	})
	// And it reports once the control plane is back.
	fcp.setDown(false)
	before := fcp.count("cue")
	src2.play(t, ctx)
	waitFor(t, ctx, "events after recovery", func() bool { return fcp.count("cue") == before+7 })
	waitFor(t, ctx, "heartbeat says control plane again", func() bool {
		hb := fcp.lastHeartbeat()
		return hb != nil && hb["config_source"] == "control_plane"
	})
}
