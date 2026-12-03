package model

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// MaxAge is how old a server's newest snapshot may be before `bunker status`
// flags it. In YAML it is a Go duration ("36h") or whole days with an
// optional rest ("8d", "1d12h"). Zero means not set.
type MaxAge time.Duration

func (m *MaxAge) UnmarshalYAML(n *yaml.Node) error {
	d, err := ParseMaxAge(n.Value)
	if err != nil {
		return fmt.Errorf("line %d: max_age: %w", n.Line, err)
	}
	*m = MaxAge(d)
	return nil
}

// ParseMaxAge parses "36h", "90m", "8d" or "1d12h". The result must be
// positive.
func ParseMaxAge(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	var d time.Duration
	rest := s
	if days, after, ok := strings.Cut(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("%q: want a duration like 36h or 8d", s)
		}
		d, rest = time.Duration(n)*24*time.Hour, after
	}
	if rest != "" {
		r, err := time.ParseDuration(rest)
		if err != nil {
			return 0, fmt.Errorf("%q: want a duration like 36h or 8d", s)
		}
		d += r
	}
	if d <= 0 {
		return 0, fmt.Errorf("%q: must be more than zero", s)
	}
	return d, nil
}

// FormatMaxAge writes d the way it is usually written in bunker.yaml: "8d"
// for whole days, "36h" for whole hours.
func FormatMaxAge(d time.Duration) string {
	switch {
	case d%(24*time.Hour) == 0:
		return fmt.Sprintf("%dd", d/(24*time.Hour))
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	return d.String()
}

// StatusSpec is the status: block of bunker.yaml.
type StatusSpec struct {
	// MaxAge applies to every server without its own max_age.
	MaxAge MaxAge `json:"max_age,omitempty" yaml:"max_age,omitempty"`
}
