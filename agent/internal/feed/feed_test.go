package feed

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"log/slog"
	"net"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/config"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/cue"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/srtio"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return "127.0.0.1:" + strconv.Itoa(c.LocalAddr().(*net.UDPAddr).Port)
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func waitUntil(t *testing.T, ctx context.Context, what string, cond func() bool) {
	t.Helper()
	for !cond() {
		if ctx.Err() != nil {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestPassThroughEndToEnd runs the whole agent path over real SRT on
// localhost:
//
//	source (SRT listener) -> feed input (caller) -> feed -> feed output
//	(listener) -> receiver (caller)
//
// It checks the receiver gets byte-identical data, the monitor decodes all
// cues in the clip, and the feed reconnects after the source restarts.
func TestPassThroughEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("network test")
	}
	clip, err := os.ReadFile("../../../testdata/scte-loop-skeleton.ts")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	srcAddr, outAddr := freeAddr(t), freeAddr(t)

	// Feed under test.
	var mu sync.Mutex
	var cues []*cue.Cue
	f := New(config.Feed{
		ID: "e2e-feed", Name: "e2e", Enabled: true,
		Input:  config.Input{Mode: "caller", Address: srcAddr, ReadTimeoutMS: 2000, SRT: config.SRT{LatencyMS: 120}},
		Output: config.Output{Address: outAddr, MaxReceivers: 4, SRT: config.SRT{LatencyMS: 120}},
	}, quiet(), Options{StatsEvery: -1, Sink: func(e cue.Event) {
		if e.Type == cue.EventCue {
			mu.Lock()
			cues = append(cues, e.Cue)
			mu.Unlock()
		}
	}})
	feedDone := make(chan struct{})
	go func() { f.Run(ctx); close(feedDone) }()

	// Receiver on the feed output.
	var got bytes.Buffer
	var gotMu sync.Mutex
	rx := &srtio.Input{Mode: "caller", Address: outAddr, Log: quiet(), ReadTimeout: 30 * time.Second,
		Backoff: srtio.Backoff{Min: 100 * time.Millisecond, Max: 300 * time.Millisecond},
		OnData: func(b []byte) {
			gotMu.Lock()
			got.Write(b)
			gotMu.Unlock()
		}}
	go rx.Run(ctx)
	waitUntil(t, ctx, "receiver on feed output", func() bool { return f.Receivers() == 1 })

	// play starts a source, sends the clip, and returns its cancel func.
	play := func() (stop func()) {
		sctx, scancel := context.WithCancel(ctx)
		src := &srtio.Output{Address: srcAddr, Log: quiet(), Options: srtio.Options{LatencyMS: 120}}
		done := make(chan struct{})
		go func() { src.Run(sctx); close(done) }()
		waitUntil(t, ctx, "feed input connected", func() bool { return f.Connected() && src.Receivers() == 1 })
		msg := 7 * ts.PacketSize
		for off := 0; off < len(clip); off += msg {
			src.Write(clip[off:min(off+msg, len(clip))])
			if (off/msg)%4 == 0 {
				time.Sleep(time.Millisecond) // ~30 Mb/s
			}
		}
		return func() { scancel(); <-done }
	}

	check := func(round string) {
		t.Helper()
		waitUntil(t, ctx, round+" data at receiver", func() bool {
			gotMu.Lock()
			defer gotMu.Unlock()
			return got.Len() >= len(clip)
		})
		time.Sleep(300 * time.Millisecond) // anything extra would be a bug
		gotMu.Lock()
		b := append([]byte(nil), got.Bytes()...)
		got.Reset()
		gotMu.Unlock()
		if sha256.Sum256(b) != sha256.Sum256(clip) {
			t.Fatalf("%s: output differs from input (%d vs %d bytes)", round, len(b), len(clip))
		}
		waitUntil(t, ctx, round+" cues decoded", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(cues) >= 7
		})
		mu.Lock()
		for i, c := range cues {
			if !c.CRCOK || c.Error != "" {
				t.Errorf("%s cue %d: %+v", round, i, c)
			}
		}
		if len(cues) != 7 {
			t.Errorf("%s: %d cues, want 7", round, len(cues))
		}
		cues = nil
		mu.Unlock()
	}

	stop := play()
	check("round 1")

	// Live SRT stats for the heartbeat: received packets since last call.
	st := f.Status()
	if st.SRT == nil || st.SRT.PacketsReceived == 0 || !st.InputConnected || st.Receivers != 1 {
		t.Fatalf("status after round 1: %+v srt=%+v", st, st.SRT)
	}
	if again := f.Status(); again.SRT == nil || again.SRT.PacketsReceived >= st.SRT.PacketsReceived {
		t.Fatalf("SRT interval counters did not reset: %+v then %+v", st.SRT, again.SRT)
	}

	// Source goes away and comes back: the feed must reconnect by itself
	// and the receiver must stay connected throughout.
	stop()
	waitUntil(t, ctx, "input lost", func() bool { return !f.Connected() })
	if f.Receivers() != 1 {
		t.Fatalf("receiver dropped during input loss")
	}
	stop = play()
	check("round 2")
	stop()

	cancel()
	select {
	case <-feedDone:
	case <-time.After(10 * time.Second):
		t.Fatal("feed did not stop after cancel")
	}
}
