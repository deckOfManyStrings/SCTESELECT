package cloud

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/queue"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/srtio"
)

// Sender drains the event queue to agent-events in batches.
type Sender struct {
	Client *Client
	Queue  *queue.Queue
	Log    *slog.Logger
	// BatchSize is the most events per request (default 200, max 500).
	BatchSize int
	// Linger is how long to wait for more events before sending a small
	// batch (default 1 s).
	Linger time.Duration
	// Backoff between failed attempts (default 1 s .. 30 s).
	Backoff srtio.Backoff
}

// Run sends until ctx ends. Unsent events stay in the queue on disk.
func (s *Sender) Run(ctx context.Context) error {
	if s.BatchSize <= 0 || s.BatchSize > 500 {
		s.BatchSize = 200
	}
	if s.Linger == 0 {
		s.Linger = time.Second
	}
	if s.Backoff.Min == 0 {
		s.Backoff = srtio.Backoff{Min: time.Second, Max: 30 * time.Second}
	}
	failing := false
	var failedSince time.Time
	for {
		batch, err := s.Queue.Peek(s.BatchSize)
		if err != nil {
			s.Log.Error("could not read event queue", "event", "queue_error", "error", err.Error())
			if !wait(ctx, s.Backoff.Next()) {
				return ctx.Err()
			}
			continue
		}
		if len(batch) == 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-s.Queue.Notify():
			case <-time.After(5 * time.Second):
			}
			continue
		}
		// Let a small batch fill up a little.
		if len(batch) < s.BatchSize && !failing {
			if !wait(ctx, s.Linger) {
				return ctx.Err()
			}
			if more, err := s.Queue.Peek(s.BatchSize); err == nil && len(more) > len(batch) {
				batch = more
			}
		}

		events := make([]json.RawMessage, len(batch))
		for i, e := range batch {
			events[i] = json.RawMessage(e.Data)
		}
		res, err := s.Client.PostEvents(ctx, events)
		switch {
		case err == nil:
			if failing {
				s.Log.Info("control plane reachable again; sending queued events", "event", "events_resumed",
					"down_for", time.Since(failedSince).Round(time.Second).String(), "queued", s.Queue.Len())
				failing = false
			}
			s.Backoff.Reset()
			for _, r := range res.Rejected {
				s.Log.Warn("control plane rejected an event; dropping it", "event", "event_rejected",
					"uid", r.UID, "error", r.Error)
			}
			s.Log.Debug("events sent", "event", "events_sent", "accepted", res.Accepted,
				"duplicates", res.Duplicates, "rejected", len(res.Rejected))
			if err := s.Queue.Ack(batch); err != nil {
				s.Log.Error("could not update event queue", "event", "queue_error", "error", err.Error())
			}
		case ctx.Err() != nil:
			return ctx.Err()
		case Retryable(err) || Unauthorized(err):
			d := s.Backoff.Next()
			if Unauthorized(err) {
				d = max(d, 30*time.Second)
			}
			if !failing {
				failing, failedSince = true, time.Now()
				lvl := slog.LevelWarn
				if Unauthorized(err) {
					lvl = slog.LevelError
				}
				s.Log.Log(ctx, lvl, "could not send events; keeping them queued and retrying",
					"event", "events_send_failed", "error", err.Error(), "queued", s.Queue.Len())
			}
			if !wait(ctx, d) {
				return ctx.Err()
			}
		default:
			// The server says the batch itself is bad (400/413...). Retrying
			// the same bytes would block the queue forever: drop it.
			s.Log.Error("control plane refused an event batch; dropping it", "event", "events_dropped",
				"error", err.Error(), "count", len(batch))
			s.Queue.Ack(batch)
		}
	}
}

func wait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
