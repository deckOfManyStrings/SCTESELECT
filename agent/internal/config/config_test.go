package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	t.Setenv("TEST_SRT_PASS", "from-the-environment")
	tests := []struct {
		name    string
		yaml    string
		wantErr []string // substrings; empty = must succeed
		check   func(t *testing.T, c *Config)
	}{
		{
			name: "minimal caller gets defaults",
			yaml: "feed:\n  input:\n    address: 127.0.0.1:9000\n",
			check: func(t *testing.T, c *Config) {
				f := c.Feed
				if c.LogLevel != "info" || f.Name != "feed-1" || f.Input.Mode != "caller" ||
					f.Output.Address != "0.0.0.0:9100" || f.Input.ReadTimeoutMS != 5000 || f.Output.MaxReceivers != 4 {
					t.Errorf("defaults: %+v", c)
				}
			},
		},
		{
			name: "listener with empty host and passphrase from env",
			yaml: `
feed:
  name: studio
  input:
    mode: listener
    address: ":9200"
    latency_ms: 300
    passphrase_env: TEST_SRT_PASS
  output:
    address: 127.0.0.1:9100
    passphrase: "output-secret-1"
`,
			check: func(t *testing.T, c *Config) {
				if c.Feed.Input.SRT.ResolvedPassphrase() != "from-the-environment" || c.Feed.Input.SRT.LatencyMS != 300 {
					t.Errorf("%+v", c.Feed.Input)
				}
				if c.Feed.Output.SRT.ResolvedPassphrase() != "output-secret-1" {
					t.Errorf("%+v", c.Feed.Output)
				}
			},
		},
		{
			name:    "unknown key is an error",
			yaml:    "feed:\n  input:\n    adress: 127.0.0.1:9000\n",
			wantErr: []string{"adress"},
		},
		{
			name:    "caller needs a host",
			yaml:    "feed:\n  input:\n    address: \":9000\"\n",
			wantErr: []string{"caller mode needs a host"},
		},
		{
			name:    "hostnames are rejected",
			yaml:    "feed:\n  input:\n    address: encoder.example.com:9000\n",
			wantErr: []string{"must be an IP address"},
		},
		{
			name: "all problems reported together",
			yaml: `
log_level: loud
feed:
  input:
    mode: rendezvous
    address: 127.0.0.1:0
    passphrase: short
    latency_ms: 5
  output:
    max_receivers: 100
`,
			wantErr: []string{"log_level", "mode", "invalid port", "passphrase must be 10-79", "latency_ms", "max_receivers"},
		},
		{
			name:    "missing env passphrase",
			yaml:    "feed:\n  input:\n    address: 127.0.0.1:9000\n    passphrase_env: NOT_SET_ANYWHERE_123\n",
			wantErr: []string{"NOT_SET_ANYWHERE_123 is empty"},
		},
		{
			name:    "input and output on the same address",
			yaml:    "feed:\n  input:\n    mode: listener\n    address: 0.0.0.0:9100\n",
			wantErr: []string{"same address"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Parse([]byte(tt.yaml))
			if len(tt.wantErr) == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if tt.check != nil {
					tt.check(t, c)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error")
			}
			for _, w := range tt.wantErr {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not mention %q", err, w)
				}
			}
		})
	}
}

func TestExampleConfigIsValid(t *testing.T) {
	path := filepath.Join("..", "..", "agent.example.yaml")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("agent.example.yaml: %v", err)
	}
}
