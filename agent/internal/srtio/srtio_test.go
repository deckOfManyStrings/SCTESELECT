package srtio

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// freePort returns a UDP port that was free a moment ago.
func freePort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

func TestBackoff(t *testing.T) {
	b := Backoff{Min: 100 * time.Millisecond, Max: time.Second}
	want := []time.Duration{100, 200, 400, 800, 1000, 1000}
	for i, w := range want {
		w *= time.Millisecond
		got := b.Next()
		if got < w*8/10 || got > w*12/10 {
			t.Fatalf("step %d: %v not within 20%% of %v", i, got, w)
		}
	}
	b.Reset()
	if got := b.Next(); got > 120*time.Millisecond {
		t.Fatalf("after reset: %v", got)
	}
}

func TestSplitHostPort(t *testing.T) {
	tests := []struct {
		in   string
		host string
		port uint16
		ok   bool
	}{
		{"127.0.0.1:9000", "127.0.0.1", 9000, true},
		{":9100", "0.0.0.0", 9100, true},
		{"localhost:9100", "127.0.0.1", 9100, true},
		{"127.0.0.1", "", 0, false},
		{"127.0.0.1:0", "", 0, false},
		{"127.0.0.1:99999", "", 0, false},
	}
	for _, tt := range tests {
		h, p, err := SplitHostPort(tt.in)
		if (err == nil) != tt.ok || h != tt.host || p != tt.port {
			t.Errorf("SplitHostPort(%q) = %q,%d,%v", tt.in, h, p, err)
		}
	}
}

func TestOutputDropsSlowReceiverOnly(t *testing.T) {
	o := &Output{Address: "127.0.0.1:1", Log: quietLog(), QueueMessages: 2}
	o.defaults()
	slow := &receiver{remote: "slow", q: make(chan []byte, 2)}
	fast := &receiver{remote: "fast", q: make(chan []byte, 2)}
	o.receivers[slow] = struct{}{}
	o.receivers[fast] = struct{}{}

	for i := range 3 {
		o.Write([]byte{byte(i)})
		<-fast.q // fast keeps up
	}
	if o.Receivers() != 1 {
		t.Fatalf("receivers = %d, want 1 (slow dropped)", o.Receivers())
	}
	if _, ok := o.receivers[fast]; !ok {
		t.Fatal("fast receiver was dropped")
	}
	// The slow receiver's queue is closed after its buffered messages.
	n := 0
	for range slow.q {
		n++
	}
	if n != 2 {
		t.Fatalf("slow got %d buffered messages, want 2", n)
	}
}

// TestLoopback sends data through a real SRT connection: Output listener
// -> Input caller. Then it stops the Output and starts it again to check
// that the Input reconnects on its own.
func TestLoopback(t *testing.T) {
	if testing.Short() {
		t.Skip("network test")
	}
	addr := "127.0.0.1:" + strconv.Itoa(freePort(t))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var mu sync.Mutex
	var got bytes.Buffer
	connects := make(chan struct{}, 10)
	losts := make(chan struct{}, 10)
	in := &Input{
		Mode: "caller", Address: addr, Log: quietLog(),
		ReadTimeout: 2 * time.Second,
		Backoff:     Backoff{Min: 100 * time.Millisecond, Max: 300 * time.Millisecond},
		OnConnect:   func(string) { connects <- struct{}{} },
		OnData: func(b []byte) {
			mu.Lock()
			got.Write(b)
			mu.Unlock()
		},
		OnLost: func(error) { losts <- struct{}{} },
	}
	inDone := make(chan struct{})
	go func() { in.Run(ctx); close(inDone) }()

	send := func(o *Output, tag byte) []byte {
		var want []byte
		for i := range 50 {
			msg := bytes.Repeat([]byte{tag, byte(i)}, LivePayloadSize/2)
			want = append(want, msg...)
			o.Write(msg)
			time.Sleep(2 * time.Millisecond)
		}
		return want
	}
	waitFor := func(ch chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", what)
		}
	}
	waitReceiver := func(o *Output) {
		t.Helper()
		for o.Receivers() == 0 {
			if ctx.Err() != nil {
				t.Fatal("no receiver connected")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitBytes := func(n int) []byte {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			mu.Lock()
			l := got.Len()
			mu.Unlock()
			if l >= n || time.Now().After(deadline) {
				mu.Lock()
				defer mu.Unlock()
				b := append([]byte(nil), got.Bytes()...)
				got.Reset()
				return b
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	// Round 1.
	octx, ocancel := context.WithCancel(ctx)
	o := &Output{Address: addr, Log: quietLog(), Options: Options{LatencyMS: 120}}
	oDone := make(chan struct{})
	go func() { o.Run(octx); close(oDone) }()
	waitFor(connects, "first connect")
	waitReceiver(o)
	want := send(o, 'A')
	if b := waitBytes(len(want)); !bytes.Equal(b, want) {
		t.Fatalf("round 1: got %d bytes, want %d identical bytes", len(b), len(want))
	}

	// Kill the output: the input must notice and keep retrying.
	ocancel()
	<-oDone
	waitFor(losts, "input lost")

	// Round 2: bring it back on the same port.
	o2 := &Output{Address: addr, Log: quietLog(), Options: Options{LatencyMS: 120}}
	go o2.Run(ctx)
	waitFor(connects, "reconnect")
	waitReceiver(o2)
	want = send(o2, 'B')
	if b := waitBytes(len(want)); !bytes.Equal(b, want) {
		t.Fatalf("round 2: got %d bytes, want %d identical bytes", len(b), len(want))
	}

	cancel()
	select {
	case <-inDone:
	case <-time.After(5 * time.Second):
		t.Fatal("input did not stop after cancel")
	}
}

func TestInputListenerMode(t *testing.T) {
	if testing.Short() {
		t.Skip("network test")
	}
	// Agent input as listener; a test "encoder" calls into it. The encoder
	// side is an Output-like caller built from the same primitives.
	addr := "127.0.0.1:" + strconv.Itoa(freePort(t))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	data := make(chan []byte, 100)
	in := &Input{Mode: "listener", Address: addr, Log: quietLog(),
		Options: Options{Passphrase: "correct-horse-battery"},
		OnData:  func(b []byte) { data <- append([]byte(nil), b...) }}
	go in.Run(ctx)

	// Caller sender: retry until the listener is up.
	sender := &Input{Mode: "caller", Address: addr, Log: quietLog(),
		Options: Options{Passphrase: "correct-horse-battery"}}
	sock := dialForTest(ctx, t, sender)
	defer sock.Close()
	msg := bytes.Repeat([]byte{0x47}, LivePayloadSize)
	go func() {
		for ctx.Err() == nil {
			if _, err := sock.Write(msg); err != nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	select {
	case b := <-data:
		if !bytes.Equal(b, msg) {
			t.Fatalf("got %d bytes", len(b))
		}
	case <-ctx.Done():
		t.Fatal("no data through listener input")
	}
}
