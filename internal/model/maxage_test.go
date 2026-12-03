package model

import (
	"testing"
	"time"
)

func TestParseMaxAge(t *testing.T) {
	good := map[string]time.Duration{
		"36h":   36 * time.Hour,
		"90m":   90 * time.Minute,
		"8d":    8 * 24 * time.Hour,
		"1d12h": 36 * time.Hour,
	}
	for in, want := range good {
		if got, err := ParseMaxAge(in); err != nil || got != want {
			t.Errorf("ParseMaxAge(%q) = %s, %v; want %s", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0h", "0d", "-1h", "d", "1.5d", "8days", "36"} {
		if _, err := ParseMaxAge(in); err == nil {
			t.Errorf("ParseMaxAge(%q) accepted", in)
		}
	}
}
