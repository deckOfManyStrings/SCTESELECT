package config

import (
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	good := func() Feed {
		f := Feed{Input: Input{Address: "127.0.0.1:9000"}}
		f.ApplyDefaults()
		return f
	}
	tests := []struct {
		name    string
		mod     func(f *Feed)
		wantErr []string
	}{
		{"defaults are valid", func(*Feed) {}, nil},
		{"listener with empty host", func(f *Feed) { f.Input.Mode, f.Input.Address = "listener", ":9200" }, nil},
		{"passphrases ok", func(f *Feed) { f.Input.SRT.Passphrase = "0123456789"; f.Output.SRT.Passphrase = "abcdefghijk" }, nil},
		{"caller needs a host", func(f *Feed) { f.Input.Address = ":9000" }, []string{"caller mode needs a host"}},
		{"hostnames rejected", func(f *Feed) { f.Input.Address = "encoder.example.com:9000" }, []string{"must be an IP address"}},
		{"listener port clash", func(f *Feed) { f.Input.Mode, f.Input.Address = "listener", ":9100" }, []string{"both listen on port 9100"}},
		{"everything wrong at once", func(f *Feed) {
			f.Input.Mode = "rendezvous"
			f.Input.Address = "127.0.0.1:0"
			f.Input.SRT.Passphrase = "short"
			f.Input.SRT.LatencyMS = 5
			f.Output.MaxReceivers = 100
			f.Input.ReadTimeoutMS = 10
		}, []string{"mode", "invalid port", "passphrase must be 10-79", "latency", "max receivers", "read timeout"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := good()
			tt.mod(&f)
			err := f.Validate()
			if len(tt.wantErr) == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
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
