// Package config loads the agent's temporary local YAML config.
//
// Phase 1 only: one feed with one SRT input and one SRT output. Phase 2
// replaces this file with config fetched from the control plane.
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Config is the whole file.
type Config struct {
	LogLevel string `yaml:"log_level"` // debug, info, warn, error
	Feed     Feed   `yaml:"feed"`
}

// Feed is one input forwarded to one output.
type Feed struct {
	Name   string `yaml:"name"`
	Input  Input  `yaml:"input"`
	Output Output `yaml:"output"`
}

// Input is where the agent receives the feed.
type Input struct {
	Mode    string `yaml:"mode"`    // "caller" (connect out) or "listener" (wait for the sender)
	Address string `yaml:"address"` // host:port; for listeners host may be empty
	SRT     SRT    `yaml:",inline"`
	// StreamID is sent when calling (some servers route on it).
	StreamID string `yaml:"stream_id"`
	// ReadTimeoutMS: no data for this long counts as input lost.
	ReadTimeoutMS int `yaml:"read_timeout_ms"`
}

// Output is where the agent serves the feed (always an SRT listener in
// Phase 1).
type Output struct {
	Address      string `yaml:"address"`
	SRT          SRT    `yaml:",inline"`
	MaxReceivers int    `yaml:"max_receivers"`
}

// SRT holds per-socket settings.
type SRT struct {
	LatencyMS int `yaml:"latency_ms"`
	// Passphrase enables AES encryption (10-79 characters). Prefer
	// PassphraseEnv so the secret stays out of the file.
	Passphrase    string `yaml:"passphrase"`
	PassphraseEnv string `yaml:"passphrase_env"`
}

// ResolvedPassphrase returns the passphrase, reading PassphraseEnv if set.
func (s SRT) ResolvedPassphrase() string {
	if s.PassphraseEnv != "" {
		return os.Getenv(s.PassphraseEnv)
	}
	return s.Passphrase
}

// Load reads, defaults and validates a config file.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Parse decodes, defaults and validates config bytes. Unknown keys are
// errors, so typos don't silently fall back to defaults.
func Parse(b []byte) (*Config, error) {
	var c Config
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	c.applyDefaults()
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) applyDefaults() {
	if c.LogLevel == "" {
		c.LogLevel = "info"
	}
	f := &c.Feed
	if f.Name == "" {
		f.Name = "feed-1"
	}
	if f.Input.Mode == "" {
		f.Input.Mode = "caller"
	}
	if f.Input.ReadTimeoutMS == 0 {
		f.Input.ReadTimeoutMS = 5000
	}
	if f.Output.Address == "" {
		f.Output.Address = "0.0.0.0:9100"
	}
	if f.Output.MaxReceivers == 0 {
		f.Output.MaxReceivers = 4
	}
}

// Validate checks every field and returns all problems at once.
func (c *Config) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		add("log_level: %q is not one of debug, info, warn, error", c.LogLevel)
	}
	f := c.Feed
	switch f.Input.Mode {
	case "caller", "listener":
	default:
		add("feed.input.mode: %q must be caller or listener", f.Input.Mode)
	}
	if err := checkAddr(f.Input.Address, f.Input.Mode == "caller"); err != nil {
		add("feed.input.address: %v", err)
	}
	if err := checkAddr(f.Output.Address, false); err != nil {
		add("feed.output.address: %v", err)
	}
	if f.Input.ReadTimeoutMS < 1000 || f.Input.ReadTimeoutMS > 60000 {
		add("feed.input.read_timeout_ms: %d must be 1000-60000", f.Input.ReadTimeoutMS)
	}
	if f.Output.MaxReceivers < 1 || f.Output.MaxReceivers > 64 {
		add("feed.output.max_receivers: %d must be 1-64", f.Output.MaxReceivers)
	}
	for name, s := range map[string]SRT{"feed.input": f.Input.SRT, "feed.output": f.Output.SRT} {
		if s.LatencyMS != 0 && (s.LatencyMS < 20 || s.LatencyMS > 10000) {
			add("%s.latency_ms: %d must be 20-10000", name, s.LatencyMS)
		}
		if s.Passphrase != "" && s.PassphraseEnv != "" {
			add("%s: set passphrase or passphrase_env, not both", name)
		}
		if s.PassphraseEnv != "" && os.Getenv(s.PassphraseEnv) == "" {
			add("%s.passphrase_env: environment variable %s is empty", name, s.PassphraseEnv)
		}
		if p := s.ResolvedPassphrase(); p != "" && (len(p) < 10 || len(p) > 79) {
			add("%s: passphrase must be 10-79 characters (got %d)", name, len(p))
		}
	}
	if f.Input.Address != "" && f.Input.Address == f.Output.Address {
		add("feed: input and output use the same address %s", f.Input.Address)
	}
	return errors.Join(errs...)
}

func checkAddr(addr string, needHost bool) error {
	if addr == "" {
		return errors.New("required (host:port)")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
		return fmt.Errorf("invalid port %q", port)
	}
	if needHost && host == "" {
		return errors.New("caller mode needs a host to connect to")
	}
	if host != "" && host != "localhost" && net.ParseIP(host) == nil {
		return fmt.Errorf("host %q must be an IP address (or localhost)", host)
	}
	return nil
}
