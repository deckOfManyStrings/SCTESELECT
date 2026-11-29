package cloud

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/config"
)

// AgentConfig is the agent-config response
// (supabase/functions/_shared/agent.ts, AgentConfig).
type AgentConfig struct {
	ConfigVersion string `json:"config_version"`
	Agent         struct {
		ID    string `json:"id"`
		OrgID string `json:"org_id"`
		Name  string `json:"name"`
	} `json:"agent"`
	Feeds []FeedConfig `json:"feeds"`
}

// FeedConfig is one feed in AgentConfig.
type FeedConfig struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Input   struct {
		Mode          string `json:"mode"`
		Address       string `json:"address"`
		LatencyMS     int    `json:"latency_ms"`
		Passphrase    string `json:"passphrase"`
		StreamID      string `json:"stream_id"`
		ReadTimeoutMS int    `json:"read_timeout_ms"`
	} `json:"input"`
	Outputs []OutputConfig `json:"outputs"`
}

// OutputConfig is one output of a feed.
type OutputConfig struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Enabled      bool            `json:"enabled"`
	Address      string          `json:"address"`
	LatencyMS    int             `json:"latency_ms"`
	Passphrase   string          `json:"passphrase"`
	MaxReceivers int             `json:"max_receivers"`
	SafeMode     string          `json:"safe_mode"`
	RuleSet      json.RawMessage `json:"rule_set"`
}

// ParseConfig decodes an agent-config body.
func ParseConfig(raw []byte) (*AgentConfig, error) {
	var c AgentConfig
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if c.Agent.ID == "" || c.ConfigVersion == "" {
		return nil, fmt.Errorf("config: missing agent id or config_version")
	}
	return &c, nil
}

// RunnableFeeds converts the config into runnable feeds. Disabled feeds, feeds
// without an enabled output and invalid feeds are skipped with a log line;
// they never stop the others (CLAUDE.md rule 5).
//
// Phase 2 runs one output per feed (the first enabled one). Phase 5 adds
// multiple outputs.
func (c *AgentConfig) RunnableFeeds(log *slog.Logger) []config.Feed {
	var out []config.Feed
	for _, fc := range c.Feeds {
		l := log.With("feed", fc.Name, "feed_id", fc.ID)
		if !fc.Enabled {
			l.Info("feed is disabled; not starting it", "event", "feed_skipped")
			continue
		}
		var outs []OutputConfig
		for _, o := range fc.Outputs {
			if o.Enabled {
				outs = append(outs, o)
			}
		}
		if len(outs) == 0 {
			l.Warn("feed has no enabled output; not starting it", "event", "feed_skipped")
			continue
		}
		if len(outs) > 1 {
			l.Warn("feed has several outputs; this version runs only the first (more outputs arrive in Phase 5)",
				"event", "extra_outputs_ignored", "output", outs[0].Name, "ignored", len(outs)-1)
		}
		o := outs[0]
		f := config.Feed{
			ID: fc.ID, Name: fc.Name, Enabled: true,
			Input: config.Input{
				Mode: fc.Input.Mode, Address: fc.Input.Address, StreamID: fc.Input.StreamID,
				ReadTimeoutMS: fc.Input.ReadTimeoutMS,
				SRT:           config.SRT{LatencyMS: fc.Input.LatencyMS, Passphrase: fc.Input.Passphrase},
			},
			Output: config.Output{
				ID: o.ID, Name: o.Name, Address: o.Address, MaxReceivers: o.MaxReceivers,
				SRT: config.SRT{LatencyMS: o.LatencyMS, Passphrase: o.Passphrase},
			},
		}
		f.ApplyDefaults()
		if err := f.Validate(); err != nil {
			l.Error("feed config is invalid; not starting it", "event", "feed_invalid", "error", err.Error())
			continue
		}
		out = append(out, f)
	}
	return out
}

// Cache stores the last good config on disk so the agent can start (and
// keep running) while the control plane is unreachable. The file holds SRT
// passphrases, so it is written 0600.
type Cache struct{ Path string }

// Save writes raw atomically (temp file + rename).
func (c Cache) Save(raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o700); err != nil {
		return err
	}
	tmp := c.Path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.Path)
}

// Load reads and parses the cached config.
func (c Cache) Load() (*AgentConfig, []byte, error) {
	raw, err := os.ReadFile(c.Path)
	if err != nil {
		return nil, nil, err
	}
	cfg, err := ParseConfig(raw)
	if err != nil {
		return nil, nil, err
	}
	return cfg, raw, nil
}
