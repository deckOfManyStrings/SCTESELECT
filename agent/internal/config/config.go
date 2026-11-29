// Package config holds the settings for one feed, as the agent runs it.
//
// Since Phase 2 the values come from the control plane (agent-config Edge
// Function; see internal/cloud). This package only defines the shape the
// feed pipeline needs and validates it, so a bad row in the database is
// reported clearly instead of half-starting a feed.
package config

import (
	"errors"
	"fmt"
	"net"
	"strconv"
)

// Feed is one input forwarded to one output.
type Feed struct {
	ID      string
	Name    string
	Enabled bool
	Input   Input
	Output  Output
}

// Input is where the agent receives the feed.
type Input struct {
	Mode    string // "caller" (connect out) or "listener" (wait for the sender)
	Address string // host:port; for listeners host may be empty
	SRT     SRT
	// StreamID is sent when calling (some servers route on it).
	StreamID string
	// ReadTimeoutMS: no data for this long counts as input lost.
	ReadTimeoutMS int
}

// Output is where the agent serves the feed (always an SRT listener).
type Output struct {
	ID           string
	Name         string
	Address      string
	SRT          SRT
	MaxReceivers int
}

// SRT holds per-socket settings.
type SRT struct {
	LatencyMS  int
	Passphrase string // empty = no encryption; otherwise 10-79 characters
}

// ApplyDefaults fills zero values with defaults.
func (f *Feed) ApplyDefaults() {
	if f.Name == "" {
		f.Name = "feed"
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
func (f *Feed) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	switch f.Input.Mode {
	case "caller", "listener":
	default:
		add("input mode %q must be caller or listener", f.Input.Mode)
	}
	if err := checkAddr(f.Input.Address, f.Input.Mode == "caller"); err != nil {
		add("input address: %v", err)
	}
	if err := checkAddr(f.Output.Address, false); err != nil {
		add("output address: %v", err)
	}
	if f.Input.ReadTimeoutMS < 1000 || f.Input.ReadTimeoutMS > 60000 {
		add("input read timeout %d ms must be 1000-60000", f.Input.ReadTimeoutMS)
	}
	if f.Output.MaxReceivers < 1 || f.Output.MaxReceivers > 64 {
		add("output max receivers %d must be 1-64", f.Output.MaxReceivers)
	}
	for name, s := range map[string]SRT{"input": f.Input.SRT, "output": f.Output.SRT} {
		if s.LatencyMS != 0 && (s.LatencyMS < 20 || s.LatencyMS > 10000) {
			add("%s latency %d ms must be 20-10000", name, s.LatencyMS)
		}
		if p := s.Passphrase; p != "" && (len(p) < 10 || len(p) > 79) {
			add("%s passphrase must be 10-79 characters (got %d)", name, len(p))
		}
	}
	if f.Input.Mode == "listener" && samePort(f.Input.Address, f.Output.Address) {
		add("input and output both listen on port %s", port(f.Input.Address))
	}
	return errors.Join(errs...)
}

func checkAddr(addr string, needHost bool) error {
	if addr == "" {
		return errors.New("required (host:port)")
	}
	host, p, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("invalid port %q", p)
	}
	if needHost && host == "" {
		return errors.New("caller mode needs a host to connect to")
	}
	if host != "" && host != "localhost" && net.ParseIP(host) == nil {
		return fmt.Errorf("host %q must be an IP address (or localhost)", host)
	}
	return nil
}

func port(addr string) string {
	_, p, _ := net.SplitHostPort(addr)
	return p
}

func samePort(a, b string) bool { return port(a) != "" && port(a) == port(b) }
