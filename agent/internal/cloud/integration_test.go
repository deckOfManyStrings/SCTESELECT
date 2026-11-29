package cloud

// Integration tests against local Supabase (supabase start + db reset).
// They exercise the real Edge Functions and database:
//
//	dev/integration.sh            (sets the env below and runs these)
//
//	SCTE_INTEGRATION=1            enable
//	SCTE_SUPABASE_URL             default http://127.0.0.1:54321
//	SCTE_SUPABASE_PUBLISHABLE_KEY local publishable (anon) key, to log in as the demo user

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/cue"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/feed"
)

const devToken = "sa_dev_local_only_0000000000000000000000000000"

type itEnv struct {
	supabase string
	key      string
}

func integration(t *testing.T) itEnv {
	t.Helper()
	if os.Getenv("SCTE_INTEGRATION") != "1" {
		t.Skip("set SCTE_INTEGRATION=1 (see dev/integration.sh)")
	}
	e := itEnv{supabase: os.Getenv("SCTE_SUPABASE_URL"), key: os.Getenv("SCTE_SUPABASE_PUBLISHABLE_KEY")}
	if e.supabase == "" {
		e.supabase = "http://127.0.0.1:54321"
	}
	if e.key == "" {
		t.Fatal("SCTE_SUPABASE_PUBLISHABLE_KEY is not set (dev/integration.sh sets it)")
	}
	return e
}

func (e itEnv) client(token string) *Client {
	return NewClient(e.supabase+"/functions/v1", token, "scte-agent/integration-test")
}

// rest calls PostgREST as the demo user (RLS applies).
func (e itEnv) rest(t *testing.T, method, path string, body any, out any) int {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.supabase+"/rest/v1/"+path, rd)
	req.Header.Set("apikey", e.key)
	req.Header.Set("Authorization", "Bearer "+e.login(t))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Prefer", "return=minimal")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if out != nil && resp.StatusCode < 300 {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, data)
		}
	}
	if resp.StatusCode >= 300 {
		t.Logf("%s %s -> %d %s", method, path, resp.StatusCode, data)
	}
	return resp.StatusCode
}

var demoJWT string

func (e itEnv) login(t *testing.T) string {
	t.Helper()
	if demoJWT != "" {
		return demoJWT
	}
	body := `{"email":"demo@example.com","password":"demo-password"}`
	req, _ := http.NewRequest("POST", e.supabase+"/auth/v1/token?grant_type=password", strings.NewReader(body))
	req.Header.Set("apikey", e.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var r struct {
		AccessToken string `json:"access_token"`
	}
	json.NewDecoder(resp.Body).Decode(&r)
	if r.AccessToken == "" {
		t.Fatalf("demo login failed (%d); did you run supabase db reset?", resp.StatusCode)
	}
	demoJWT = r.AccessToken
	return demoJWT
}

func ctx10(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestIntegrationAuth(t *testing.T) {
	e := integration(t)
	ctx := ctx10(t)
	bad := e.client("not-a-real-agent-token-000000")
	if _, _, _, err := bad.FetchConfig(ctx, ""); !Unauthorized(err) {
		t.Errorf("agent-config with bad token: %v", err)
	}
	if _, err := bad.PostEvents(ctx, nil); !Unauthorized(err) {
		t.Errorf("agent-events with bad token: %v", err)
	}
	if _, err := bad.SendHeartbeat(ctx, Heartbeat{}); !Unauthorized(err) {
		t.Errorf("agent-heartbeat with bad token: %v", err)
	}
	// No token at all.
	resp, err := http.Get(e.supabase + "/functions/v1/agent-config")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("no token: %d", resp.StatusCode)
	}

	// Revocation: an admin creates an agent, it works, the admin revokes
	// it, and it stops working.
	token := "sa_it_" + cue.RandomID()
	sum := sha256.Sum256([]byte(token))
	name := "integration " + time.Now().Format(time.RFC3339Nano)
	if code := e.rest(t, "POST", "agents", map[string]string{
		"org_id": "00000000-0000-4000-8000-00000000a001", "name": name,
		"token_hash": hex.EncodeToString(sum[:]), "token_prefix": token[:10],
	}, nil); code != 201 {
		t.Fatalf("create agent: %d", code)
	}
	t.Cleanup(func() { e.rest(t, "DELETE", "agents?name=eq."+url.QueryEscape(name), nil, nil) })
	if _, _, _, err := e.client(token).FetchConfig(ctx, ""); err != nil {
		t.Fatalf("new agent cannot fetch config: %v", err)
	}
	e.rest(t, "PATCH", "agents?name=eq."+url.QueryEscape(name), map[string]string{"revoked_at": time.Now().UTC().Format(time.RFC3339)}, nil)
	if _, _, _, err := e.client(token).FetchConfig(ctx, ""); !Unauthorized(err) {
		t.Fatalf("revoked agent still accepted: %v", err)
	}
}

func TestIntegrationConfig(t *testing.T) {
	e := integration(t)
	ctx := ctx10(t)
	c := e.client(devToken)
	raw, etag, nm, err := c.FetchConfig(ctx, "")
	if err != nil || nm {
		t.Fatalf("fetch: %v", err)
	}
	cfg, err := ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Agent.ID != "00000000-0000-4000-8000-00000000c001" || len(cfg.Feeds) == 0 || cfg.Feeds[0].ID != testFeed {
		t.Fatalf("unexpected config: %s", raw)
	}
	if strings.TrimPrefix(etag, "W/") != `"`+cfg.ConfigVersion+`"` {
		t.Fatalf("etag %q vs version %q", etag, cfg.ConfigVersion)
	}
	if _, _, nm, err := c.FetchConfig(ctx, etag); err != nil || !nm {
		t.Fatalf("If-None-Match should give 304: nm=%v err=%v", nm, err)
	}
	if feeds := cfg.RunnableFeeds(quiet()); len(feeds) != 1 || feeds[0].Output.Address != "0.0.0.0:9100" {
		t.Fatalf("seed feed not runnable: %+v", feeds)
	}
}

func TestIntegrationEvents(t *testing.T) {
	e := integration(t)
	ctx := ctx10(t)
	c := e.client(devToken)

	events := goldenEvents(t) // fresh random uids every run
	var raws []json.RawMessage
	var breakUID string
	for _, ev := range events {
		b, _ := ev.Encode()
		raws = append(raws, b)
		if ev.Type == "break_completed" && breakUID == "" {
			breakUID = ev.Break.UID
		}
	}
	res, err := c.PostEvents(ctx, raws)
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted != len(raws) || len(res.Rejected) != 0 {
		t.Fatalf("first send: %+v", res)
	}
	// Resend (as after a timeout): all duplicates.
	res, err = c.PostEvents(ctx, raws)
	if err != nil || res.Duplicates != len(raws) || res.Accepted != 0 {
		t.Fatalf("resend: %+v %v", res, err)
	}

	// An event for a feed this agent does not own is rejected, the rest lands.
	other, _ := json.Marshal(Event{UID: "it-" + cue.RandomID()[:12], FeedID: "00000000-0000-4000-8000-0000000000ff",
		Type: "feed_stats", At: time.Now(), Stats: nil})
	good, _ := FromStats(testFeed, statsAt(time.Now())).Encode()
	res, err = c.PostEvents(ctx, []json.RawMessage{other, good, json.RawMessage(`{"uid":"x","type":"cue"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted != 1 || len(res.Rejected) != 2 || !strings.Contains(res.Rejected[0].Error+res.Rejected[1].Error, "not assigned to this agent") {
		t.Fatalf("mixed batch: %+v", res)
	}

	// The demo user can see the paired break, completed, through RLS.
	var breaks []struct {
		Status        string  `json:"status"`
		ActualSeconds float64 `json:"actual_seconds"`
		EndReason     string  `json:"end_reason"`
		EventID       int     `json:"event_id"`
	}
	e.rest(t, "GET", "breaks?select=status,actual_seconds,end_reason,event_id&break_uid=eq."+breakUID, nil, &breaks)
	if len(breaks) != 1 || breaks[0].Status != "completed" || breaks[0].EndReason != "cue_in" || breaks[0].EventID != 101 {
		t.Fatalf("break row: %+v", breaks)
	}
	if breaks[0].ActualSeconds < 59 || breaks[0].ActualSeconds > 61 {
		t.Fatalf("break duration %.3f", breaks[0].ActualSeconds)
	}

	// Too many events in one batch is refused as a whole (413, not retried).
	many := make([]json.RawMessage, 501)
	for i := range many {
		many[i] = good
	}
	if _, err := c.PostEvents(ctx, many); err == nil || Retryable(err) {
		t.Fatalf("501 events: %v", err)
	}
}

func TestIntegrationHeartbeat(t *testing.T) {
	e := integration(t)
	ctx := ctx10(t)
	c := e.client(devToken)
	raw, _, _, err := c.FetchConfig(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := ParseConfig(raw)
	before := time.Now().Add(-2 * time.Second)
	reply, err := c.SendHeartbeat(ctx, Heartbeat{Version: "it-test", Hostname: "integration", StartedAt: time.Now(),
		Feeds: []any{map[string]any{"feed_id": testFeed, "input_connected": false}}})
	if err != nil {
		t.Fatal(err)
	}
	if reply.ConfigVersion != cfg.ConfigVersion {
		t.Fatalf("heartbeat config_version %q, config says %q", reply.ConfigVersion, cfg.ConfigVersion)
	}
	var agents []struct {
		LastHeartbeat time.Time      `json:"last_heartbeat"`
		Version       string         `json:"version"`
		Status        map[string]any `json:"status"`
	}
	e.rest(t, "GET", "agents?select=last_heartbeat,version,status&id=eq.00000000-0000-4000-8000-00000000c001", nil, &agents)
	if len(agents) != 1 || agents[0].LastHeartbeat.Before(before) || agents[0].Version != "it-test" {
		t.Fatalf("agent row after heartbeat: %+v", agents)
	}
	if fmt.Sprint(agents[0].Status["hostname"]) != "integration" {
		t.Fatalf("status not stored: %+v", agents[0].Status)
	}
}

func statsAt(t time.Time) feed.MinuteStats {
	return feed.MinuteStats{Minute: t.UTC().Truncate(time.Minute), InputConnected: true}
}
