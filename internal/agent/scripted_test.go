package agent

import "testing"

func TestBump(t *testing.T) {
	tests := map[string]string{
		"1.10.0-dev.0": "1.10.0-dev.1",
		"1.10.0-dev.9": "1.10.0-dev.10",
		"":             "0.0.0-dev.0",
		"1.10.0":       "0.0.0-dev.0",
	}
	for base, want := range tests {
		if got := bump(base); got != want {
			t.Errorf("bump(%q) = %q, want %q", base, got, want)
		}
	}
}
