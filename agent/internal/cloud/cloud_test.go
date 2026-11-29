package cloud

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/cue"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/demux"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/feed"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/pipeline"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/queue"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/srtio"
)

const testFeed = "00000000-0000-4000-8000-00000000d001"

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	f, err := os.Open("../../../packages/schema/agent-events.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource("agent-events.schema.json", doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile("agent-events.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return sch
}

// goldenEvents runs the golden clip through the monitor and converts every
// monitor event the way the agent does.
func goldenEvents(t *testing.T) []Event {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/scte-loop-skeleton.ts")
	if err != nil {
		t.Fatal(err)
	}
	var out []Event
	m := cue.NewMonitor(quiet(), func(e cue.Event) {
		if ev, ok := FromMonitor(testFeed, []string{"00000000-0000-4000-8000-00000000e001"}, e); ok {
			out = append(out, ev)
		}
	})
	src := &bytesSource{r: bufio.NewReader(bytes.NewReader(data)), t0: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := demux.New(quiet(), m).Run(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	return out
}

type bytesSource struct {
	r  *bufio.Reader
	t0 time.Time
	n  int
}

func (s *bytesSource) Next() (pipeline.Packet, error) {
	var p pipeline.Packet
	if _, err := io.ReadFull(s.r, p.TS[:]); err != nil {
		return p, io.EOF
	}
	s.n++
	p.Arrival = s.t0.Add(time.Duration(s.n) * 75 * time.Millisecond) // ~10 min over the clip
	return p, nil
}

func TestEventsMatchSchema(t *testing.T) {
	sch := compileSchema(t)
	events := goldenEvents(t)
	events = append(events, FromStats(testFeed, feed.MinuteStats{
		Minute: time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC), InputConnected: true, BytesIn: 30_000_000, InputMbps: 4, Cues: 1,
	}))

	types := map[string]int{}
	var raws []json.RawMessage
	for _, e := range events {
		types[e.Type]++
		b, err := e.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if bytes.IndexByte(b, '\n') >= 0 {
			t.Fatal("encoded event contains a newline")
		}
		raws = append(raws, b)
	}
	want := map[string]int{"cue": 7, "break_started": 4, "break_completed": 3, "feed_stats": 1}
	for k, v := range want {
		if types[k] != v {
			t.Errorf("%d %s events, want %d (all: %v)", types[k], k, v, types)
		}
	}
	body, _ := json.Marshal(map[string]any{"events": raws})
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if err := sch.Validate(inst); err != nil {
		t.Fatalf("batch does not match agent-events.schema.json:\n%v", err)
	}

	// A break's start and end share a uid, so they update one row.
	starts := map[string]bool{}
	for _, e := range events {
		switch e.Type {
		case "break_started":
			starts[e.Break.UID] = true
		case "break_completed":
			if !starts[e.Break.UID] {
				t.Errorf("break_completed %s has no matching start", e.Break.UID)
			}
		}
	}
	// Cue events carry the plain-language summary and per-output action.
	for _, e := range events {
		if e.Type == "cue" && (e.Summary == "" || e.OutputActions["00000000-0000-4000-8000-00000000e001"] != "kept") {
			t.Errorf("cue event missing summary/output action: %+v", e)
		}
	}
}

func TestSchemaRejectsBadEvents(t *testing.T) {
	sch := compileSchema(t)
	for name, body := range map[string]string{
		"missing feed_id": `{"events":[{"uid":"abcdefgh","type":"cue","at":"2026-01-01T00:00:00Z","cue":{}}]}`,
		"unknown type":    `{"events":[{"uid":"abcdefgh","feed_id":"` + testFeed + `","type":"nope","at":"2026-01-01T00:00:00Z"}]}`,
		"cue without cue": `{"events":[{"uid":"abcdefgh","feed_id":"` + testFeed + `","type":"cue","at":"2026-01-01T00:00:00Z"}]}`,
		"short uid":       `{"events":[{"uid":"a","feed_id":"` + testFeed + `","type":"feed_stats","at":"2026-01-01T00:00:00Z","stats":{"minute":"2026-01-01T00:00:00Z","input_connected":true}}]}`,
	} {
		inst, _ := jsonschema.UnmarshalJSON(strings.NewReader(body))
		if err := sch.Validate(inst); err == nil {
			t.Errorf("%s: schema accepted an invalid batch", name)
		}
	}
}

func TestStatsUIDIsStablePerMinute(t *testing.T) {
	m := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	a := FromStats(testFeed, feed.MinuteStats{Minute: m, Cues: 1})
	b := FromStats(testFeed, feed.MinuteStats{Minute: m, Cues: 2})
	if a.UID != b.UID || len(a.UID) < 8 {
		t.Fatalf("uids %q %q", a.UID, b.UID)
	}
}

// --- config ---------------------------------------------------------------

const sampleConfig = `{
  "config_version": "abc123",
  "agent": {"id": "00000000-0000-4000-8000-00000000c001", "org_id": "o", "name": "Dev"},
  "feeds": [
    {"id": "f1", "name": "Good", "enabled": true,
     "input": {"mode": "caller", "address": "127.0.0.1:9000", "latency_ms": 500, "passphrase": "", "stream_id": "", "read_timeout_ms": 5000},
     "outputs": [
       {"id": "o-off", "name": "Off", "enabled": false, "address": "0.0.0.0:9101", "latency_ms": 0, "passphrase": "", "max_receivers": 4, "safe_mode": "pass", "rule_set": null},
       {"id": "o1", "name": "Main", "enabled": true, "address": "0.0.0.0:9100", "latency_ms": 500, "passphrase": "output-secret-1", "max_receivers": 2, "safe_mode": "pass", "rule_set": null},
       {"id": "o2", "name": "Second", "enabled": true, "address": "0.0.0.0:9102", "latency_ms": 0, "passphrase": "", "max_receivers": 4, "safe_mode": "pass", "rule_set": null}
     ]},
    {"id": "f2", "name": "Disabled", "enabled": false, "input": {"mode": "caller", "address": "127.0.0.1:9001"}, "outputs": []},
    {"id": "f3", "name": "No outputs", "enabled": true, "input": {"mode": "caller", "address": "127.0.0.1:9002"}, "outputs": []},
    {"id": "f4", "name": "Invalid", "enabled": true, "input": {"mode": "caller", "address": ":9003"},
     "outputs": [{"id": "o4", "name": "x", "enabled": true, "address": "0.0.0.0:9104", "max_receivers": 4}]}
  ]
}`

func TestRunnableFeeds(t *testing.T) {
	cfg, err := ParseConfig([]byte(sampleConfig))
	if err != nil {
		t.Fatal(err)
	}
	feeds := cfg.RunnableFeeds(quiet())
	if len(feeds) != 1 {
		t.Fatalf("got %d runnable feeds, want 1: %+v", len(feeds), feeds)
	}
	f := feeds[0]
	if f.ID != "f1" || f.Output.ID != "o1" || f.Output.MaxReceivers != 2 ||
		f.Output.SRT.Passphrase != "output-secret-1" || f.Input.SRT.LatencyMS != 500 {
		t.Fatalf("feed = %+v", f)
	}
	if _, err := ParseConfig([]byte(`{"feeds":[]}`)); err == nil {
		t.Fatal("config without agent/version accepted")
	}
}

func TestCache(t *testing.T) {
	c := Cache{Path: filepath.Join(t.TempDir(), "sub", "config.json")}
	if _, _, err := c.Load(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty cache: %v", err)
	}
	if err := c.Save([]byte(sampleConfig)); err != nil {
		t.Fatal(err)
	}
	cfg, raw, err := c.Load()
	if err != nil || cfg.ConfigVersion != "abc123" || string(raw) != sampleConfig {
		t.Fatalf("load: %v %v", cfg, err)
	}
	st, _ := os.Stat(c.Path)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("cache mode = %v, want 0600 (it holds passphrases)", st.Mode().Perm())
	}
}

// --- client and sender ----------------------------------------------------

func TestClientErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-token-0123456789" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":"unknown or revoked agent token"}`))
			return
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Write([]byte(sampleConfig))
	}))
	defer srv.Close()

	bad := NewClient(srv.URL, "wrong-token-0123456789", "test")
	_, _, _, err := bad.FetchConfig(context.Background(), "")
	if !Unauthorized(err) || Retryable(err) {
		t.Fatalf("bad token: %v", err)
	}
	c := NewClient(srv.URL+"/", "good-token-0123456789", "test")
	raw, etag, nm, err := c.FetchConfig(context.Background(), "")
	if err != nil || nm || etag != `"v1"` || len(raw) == 0 {
		t.Fatalf("fetch: %v %v %q", err, nm, etag)
	}
	_, _, nm, err = c.FetchConfig(context.Background(), etag)
	if err != nil || !nm {
		t.Fatalf("conditional fetch: %v %v", err, nm)
	}
	if !Retryable(errors.New("dial tcp: connection refused")) || Retryable(&StatusError{Code: 400}) || !Retryable(&StatusError{Code: 503}) {
		t.Fatal("Retryable classification wrong")
	}
}

// fakeEvents is an agent-events endpoint whose behavior can be switched.
type fakeEvents struct {
	mu     sync.Mutex
	mode   string // "ok", "down", "bad"
	got    []string
	calls  atomic.Int32
	reject string // uid to reject
}

func (f *fakeEvents) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	switch f.mode {
	case "down":
		w.WriteHeader(503)
		return
	case "bad":
		w.WriteHeader(400)
		w.Write([]byte(`{"error":"body must be { events: [...] }"}`))
		return
	}
	var body struct {
		Events []struct {
			UID string `json:"uid"`
		} `json:"events"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	res := map[string]any{"accepted": 0, "duplicates": 0, "rejected": []any{}}
	for _, e := range body.Events {
		if e.UID == f.reject {
			res["rejected"] = []any{map[string]string{"uid": e.UID, "error": "nope"}}
			continue
		}
		f.got = append(f.got, e.UID)
	}
	json.NewEncoder(w).Encode(res)
}

func (f *fakeEvents) set(mode string) { f.mu.Lock(); f.mode = mode; f.mu.Unlock() }
func (f *fakeEvents) received() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.got...)
}

func TestSenderRetriesThenDelivers(t *testing.T) {
	fe := &fakeEvents{mode: "down", reject: "evt-00000003"}
	srv := httptest.NewServer(fe)
	defer srv.Close()
	q, _ := queue.Open(t.TempDir(), queue.Options{})
	defer q.Close()
	for _, uid := range []string{"evt-00000001", "evt-00000002", "evt-00000003", "evt-00000004"} {
		q.Push([]byte(`{"uid":"` + uid + `"}`))
	}
	s := &Sender{Client: NewClient(srv.URL, "tok", "test"), Queue: q, Log: quiet(),
		Linger: 10 * time.Millisecond, Backoff: srtio.Backoff{Min: 20 * time.Millisecond, Max: 50 * time.Millisecond}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go s.Run(ctx)

	// While "down", nothing is lost and it keeps retrying.
	for fe.calls.Load() < 3 {
		time.Sleep(10 * time.Millisecond)
	}
	if q.Len() != 4 {
		t.Fatalf("queue lost events while the server was down: %d", q.Len())
	}
	fe.set("ok")
	for q.Len() > 0 && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
	got := fe.received()
	if strings.Join(got, ",") != "evt-00000001,evt-00000002,evt-00000004" {
		t.Fatalf("received %v", got)
	}

	// A batch the server refuses as malformed is dropped, not retried forever.
	fe.set("bad")
	q.Push([]byte(`{"uid":"evt-00000005"}`))
	for q.Len() > 0 && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
	if ctx.Err() != nil {
		t.Fatal("bad batch was never dropped")
	}
	fe.set("ok")
	q.Push([]byte(`{"uid":"evt-00000006"}`))
	for q.Len() > 0 && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
	if got := fe.received(); got[len(got)-1] != "evt-00000006" {
		t.Fatalf("queue stuck after bad batch: %v", got)
	}
}
