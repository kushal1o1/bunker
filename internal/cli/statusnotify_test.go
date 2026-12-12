package cli

import (
	"strings"
	"testing"
	"time"
)

// Hourly cron runs: a message on a new problem, silence while it stays,
// a reminder after a day, and one when the server is OK again.
func TestPlanNotifyOnlyOnChange(t *testing.T) {
	t0 := time.Date(2026, 12, 12, 4, 0, 0, 0, time.UTC)
	ok := statusRow{name: "web-01", age: "3h", lastRun: "-"}
	stale := statusRow{name: "db-02", age: "2d4h !", lastRun: "-", problem: "no snapshot newer than 36h"}
	failed := statusRow{name: "db-02", age: "5h", lastRun: "FAILED 1h ago: pg_dump exit 1", problem: "last agent run failed"}
	fine := statusRow{name: "db-02", age: "1h", lastRun: "ok 1h ago"}

	steps := []struct {
		after time.Duration
		rows  []statusRow
		want  string // "" means nothing is sent
	}{
		{0, []statusRow{ok, stale}, "1 server(s) need attention\n- db-02: no snapshot newer than 36h, newest snapshot 2d4h old"},
		{time.Hour, []statusRow{ok, stale}, ""},
		{23 * time.Hour, []statusRow{ok, stale}, ""},
		{25 * time.Hour, []statusRow{ok, stale}, "- db-02: no snapshot newer than 36h"},
		{26 * time.Hour, []statusRow{ok, failed}, "- db-02: last agent run failed: FAILED 1h ago: pg_dump exit 1"},
		{27 * time.Hour, []statusRow{ok, fine}, "bunker: OK again: db-02"},
		{28 * time.Hour, []statusRow{ok, fine}, ""},
	}
	var state map[string]serverAlert
	for _, s := range steps {
		text, next := planNotify(state, s.rows, t0.Add(s.after))
		switch {
		case s.want == "" && text != "":
			t.Errorf("after %s: sent %q, want nothing", s.after, text)
		case s.want != "" && !strings.Contains(text, s.want):
			t.Errorf("after %s: sent %q, want it to contain %q", s.after, text, s.want)
		}
		if strings.Contains(text, "web-01") {
			t.Errorf("after %s: a healthy server is in the message: %q", s.after, text)
		}
		state = next
	}
}
