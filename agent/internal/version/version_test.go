package version

import "testing"

func TestFormat(t *testing.T) {
	tests := []struct {
		name    string
		version string
		want    string
	}{
		{"release", "v0.1.0", "scte-agent v0.1.0 (go1.23.0, linux/amd64)"},
		{"dev", "dev", "scte-agent dev (go1.23.0, linux/amd64)"},
		{"empty falls back to dev", "", "scte-agent dev (go1.23.0, linux/amd64)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Format(tt.version, "go1.23.0", "linux", "amd64")
			if got != tt.want {
				t.Errorf("Format(%q) = %q, want %q", tt.version, got, tt.want)
			}
		})
	}
}
