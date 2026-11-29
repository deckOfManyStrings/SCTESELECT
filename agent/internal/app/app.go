// Package app runs the whole agent: it gets config from the control plane
// (or the disk cache when the control plane is unreachable), starts one
// feed per configured feed, and reports events, stats and heartbeats.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/cloud"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/config"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/cue"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/feed"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/queue"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/srtio"
)

// Options configure the agent. Only APIURL and Token are required.
type Options struct {
	APIURL   string // functions endpoint, e.g. http://127.0.0.1:54321/functions/v1
	Token    string // agent token
	StateDir string // config cache and event queue (default ./state)
	Version  string
	Log      *slog.Logger

	HeartbeatEvery   time.Duration // default 10 s
	ConfigPollEvery  time.Duration // default 30 s
	FeedStatsEvery   time.Duration // default: each wall-clock minute
	SenderLinger     time.Duration // default 1 s
	ConfigFetchRetry srtio.Backoff // default 1 s .. 30 s
}

// App is a running agent.
type App struct {
	opts   Options
	log    *slog.Logger
	client *cloud.Client
	cache  cloud.Cache
	queue  *queue.Queue

	started time.Time
	mu      sync.Mutex
	feeds   []*feed.Feed
	running string // config version the feeds were started with
	source  string // "control_plane" or "cache"
	latest  atomic.Value
	refetch chan struct{}
	pushErr atomic.Uint64
}

// New validates options and opens the state directory.
func New(opts Options) (*App, error) {
	if opts.APIURL == "" || opts.Token == "" {
		return nil, errors.New("SCTE_API_URL and AGENT_TOKEN must be set")
	}
	if opts.StateDir == "" {
		opts.StateDir = "state"
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.HeartbeatEvery == 0 {
		opts.HeartbeatEvery = 10 * time.Second
	}
	if opts.ConfigPollEvery == 0 {
		opts.ConfigPollEvery = 30 * time.Second
	}
	if opts.FeedStatsEvery == 0 {
		opts.FeedStatsEvery = time.Minute
	}
	if opts.ConfigFetchRetry.Min == 0 {
		opts.ConfigFetchRetry = srtio.Backoff{Min: time.Second, Max: 30 * time.Second}
	}
	if err := os.MkdirAll(opts.StateDir, 0o700); err != nil {
		return nil, fmt.Errorf("state dir: %w", err)
	}
	q, err := queue.Open(filepath.Join(opts.StateDir, "queue"), queue.Options{})
	if err != nil {
		return nil, fmt.Errorf("event queue: %w", err)
	}
	a := &App{
		opts:    opts,
		log:     opts.Log,
		client:  cloud.NewClient(opts.APIURL, opts.Token, "scte-agent/"+opts.Version),
		cache:   cloud.Cache{Path: filepath.Join(opts.StateDir, "config.json")},
		queue:   q,
		refetch: make(chan struct{}, 1),
	}
	a.latest.Store("")
	return a, nil
}

// Queue exposes the event queue (tests).
func (a *App) Queue() *queue.Queue { return a.queue }

// Feeds returns the running feeds.
func (a *App) Feeds() []*feed.Feed {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]*feed.Feed(nil), a.feeds...)
}

// Run runs until ctx ends.
func (a *App) Run(ctx context.Context) error {
	defer a.queue.Close()
	a.started = time.Now()
	if n := a.queue.Len(); n > 0 {
		a.log.Info("found unsent events from a previous run; they will be sent", "event", "queue_restored", "queued", n)
	}

	var wg sync.WaitGroup
	goRun := func(fn func(context.Context)) {
		wg.Add(1)
		go func() { defer wg.Done(); fn(ctx) }()
	}

	// Events can be sent (and queued ones flushed) before config arrives.
	sender := &cloud.Sender{Client: a.client, Queue: a.queue, Log: a.log.With("side", "sender"), Linger: a.opts.SenderLinger}
	goRun(func(ctx context.Context) { sender.Run(ctx) })
	goRun(a.heartbeatLoop)

	cfg, err := a.initialConfig(ctx)
	if err != nil {
		wg.Wait()
		return err
	}
	a.startFeeds(ctx, &wg, cfg)
	goRun(a.configLoop)

	wg.Wait()
	a.log.Info("agent stopped", "event", "agent_stopped", "queued_events", a.queue.Len())
	return ctx.Err()
}

// initialConfig fetches config, falling back to the cache. Without either
// it keeps retrying (the agent has nothing to run yet).
func (a *App) initialConfig(ctx context.Context) (*cloud.AgentConfig, error) {
	b := a.opts.ConfigFetchRetry
	triedCache := false
	for {
		cfg, err := a.fetch(ctx)
		if err == nil {
			a.setSource("control_plane")
			return cfg, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		lvl := slog.LevelWarn
		if cloud.Unauthorized(err) {
			lvl = slog.LevelError
		}
		a.log.Log(ctx, lvl, "could not get config from the control plane", "event", "config_fetch_failed", "error", err.Error())
		if !triedCache {
			triedCache = true
			if cfg, _, cerr := a.cache.Load(); cerr == nil {
				a.log.Warn("starting from cached config; will keep trying the control plane",
					"event", "config_from_cache", "config_version", cfg.ConfigVersion)
				a.latest.Store(cfg.ConfigVersion)
				a.setSource("cache")
				return cfg, nil
			} else if !errors.Is(cerr, os.ErrNotExist) {
				a.log.Warn("cached config unreadable", "event", "config_cache_error", "error", cerr.Error())
			}
		}
		d := b.Next()
		a.log.Info("no config yet; retrying", "event", "config_wait", "retry_in", d.Round(time.Millisecond).String())
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}

// fetch gets config and updates the cache.
func (a *App) fetch(ctx context.Context) (*cloud.AgentConfig, error) {
	fctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, _, _, err := a.client.FetchConfig(fctx, "")
	if err != nil {
		return nil, err
	}
	cfg, err := cloud.ParseConfig(raw)
	if err != nil {
		return nil, err
	}
	if err := a.cache.Save(raw); err != nil {
		a.log.Warn("could not cache config", "event", "config_cache_error", "error", err.Error())
	}
	a.latest.Store(cfg.ConfigVersion)
	return cfg, nil
}

func (a *App) setSource(s string) {
	a.mu.Lock()
	a.source = s
	a.mu.Unlock()
}

func (a *App) startFeeds(ctx context.Context, wg *sync.WaitGroup, cfg *cloud.AgentConfig) {
	feeds := cfg.RunnableFeeds(a.log)
	a.log.Info("config loaded", "event", "config_loaded", "config_version", cfg.ConfigVersion,
		"agent", cfg.Agent.Name, "feeds", len(feeds), "configured_feeds", len(cfg.Feeds))
	a.mu.Lock()
	a.running = cfg.ConfigVersion
	a.mu.Unlock()
	for _, fc := range feeds {
		f := feed.New(fc, a.log, feed.Options{
			Sink:       a.monitorSink(fc),
			OnStats:    a.statsSink(fc),
			StatsEvery: a.opts.FeedStatsEvery,
		})
		a.mu.Lock()
		a.feeds = append(a.feeds, f)
		a.mu.Unlock()
		wg.Add(1)
		go func() { defer wg.Done(); f.Run(ctx) }()
	}
	if len(feeds) == 0 {
		a.log.Warn("no feeds to run; assign a feed to this agent in the control plane", "event", "no_feeds")
	}
}

func (a *App) monitorSink(fc config.Feed) func(cue.Event) {
	outputs := []string{fc.Output.ID}
	return func(e cue.Event) {
		if ev, ok := cloud.FromMonitor(fc.ID, outputs, e); ok {
			a.push(ev)
		}
	}
}

func (a *App) statsSink(fc config.Feed) func(feed.MinuteStats) {
	return func(s feed.MinuteStats) { a.push(cloud.FromStats(fc.ID, s)) }
}

func (a *App) push(ev cloud.Event) {
	b, err := ev.Encode()
	if err == nil {
		err = a.queue.Push(b)
	}
	if err != nil {
		if n := a.pushErr.Add(1); n == 1 || n%1000 == 0 {
			a.log.Error("could not queue event", "event", "queue_error", "error", err.Error(), "count", n)
		}
	}
}

// configLoop polls for config changes. Phase 2 does not apply them live
// (that is Phase 5); it caches the new config and asks for a restart.
func (a *App) configLoop(ctx context.Context) {
	t := time.NewTicker(a.opts.ConfigPollEvery)
	defer t.Stop()
	notified := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-a.refetch:
		}
		cfg, err := a.fetch(ctx)
		if err != nil {
			continue // heartbeat already reports connectivity problems
		}
		a.mu.Lock()
		running, source := a.running, a.source
		if source == "cache" {
			a.source = "control_plane"
		}
		a.mu.Unlock()
		if source == "cache" {
			a.log.Info("control plane reachable; config refreshed", "event", "config_refreshed", "config_version", cfg.ConfigVersion)
		}
		if cfg.ConfigVersion != running && cfg.ConfigVersion != notified {
			notified = cfg.ConfigVersion
			a.log.Warn("config changed in the control plane; restart the agent to apply it (live reload comes in Phase 5)",
				"event", "config_changed", "running", running, "latest", cfg.ConfigVersion)
		}
	}
}

func (a *App) heartbeatLoop(ctx context.Context) {
	host, _ := os.Hostname()
	failing := false
	beat := func() {
		a.mu.Lock()
		hb := cloud.Heartbeat{
			Version: a.opts.Version, Hostname: host, StartedAt: a.started.UTC(),
			ConfigVersion: a.running, ConfigSource: a.source,
			QueuedEvents: a.queue.Len(), DroppedEvents: a.queue.Dropped(), Feeds: []any{},
		}
		for _, f := range a.feeds {
			hb.Feeds = append(hb.Feeds, f.Status())
		}
		a.mu.Unlock()
		hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		reply, err := a.client.SendHeartbeat(hctx, hb)
		if err != nil {
			if ctx.Err() == nil && !failing {
				failing = true
				a.log.Warn("control plane unreachable; feeds keep running, events are queued",
					"event", "control_plane_unreachable", "error", err.Error())
			}
			return
		}
		if failing {
			failing = false
			a.log.Info("control plane reachable again", "event", "control_plane_reachable")
		}
		if reply.ConfigVersion != "" && reply.ConfigVersion != a.latest.Load().(string) {
			select {
			case a.refetch <- struct{}{}:
			default:
			}
		}
	}
	beat()
	t := time.NewTicker(a.opts.HeartbeatEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			beat()
		}
	}
}
