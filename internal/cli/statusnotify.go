package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kushal1o1/bunker/internal/notify"
)

// remindEvery is how often a problem that has not changed is sent again.
const remindEvery = 24 * time.Hour

// serverAlert is what was last sent about one server.
type serverAlert struct {
	Problem string    `json:"problem"`
	Since   time.Time `json:"since"`
	Sent    time.Time `json:"sent"`
}

// notifyState is notify.json: per config file, per server, the problem last
// sent. status --notify runs from cron, so without it every run would send
// the same message again.
type notifyState struct {
	Configs map[string]map[string]serverAlert `json:"configs"`
}

// notifyStatePath is ~/.local/state/bunker/notify.json, or under
// $XDG_STATE_HOME. A var so tests can point it elsewhere.
var notifyStatePath = func() (string, error) {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "bunker", "notify.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "bunker", "notify.json"), nil
}

// planNotify decides what to send for the servers in rows. A message goes
// out when a server gets a new problem, when a problem is a day old since it
// was last sent, or when a server is OK again. It lists every current
// problem, not only the new one. prev is the last sent state for these
// servers; next replaces it once the message is sent. text is "" when
// nothing needs sending.
func planNotify(prev map[string]serverAlert, rows []statusRow, now time.Time) (text string, next map[string]serverAlert) {
	next = map[string]serverAlert{}
	var problems, recovered []string
	send := false
	for _, r := range rows {
		old, had := prev[r.name]
		if r.problem == "" {
			if had {
				recovered = append(recovered, r.name)
				send = true
			}
			continue
		}
		problems = append(problems, "- "+r.name+": "+alertDetail(r))
		switch {
		case !had || old.Problem != r.problem:
			next[r.name] = serverAlert{Problem: r.problem, Since: now, Sent: now}
			send = true
		case now.Sub(old.Sent) >= remindEvery:
			next[r.name] = serverAlert{Problem: r.problem, Since: old.Since, Sent: now}
			send = true
		default:
			next[r.name] = old
		}
	}
	if !send {
		return "", prev
	}

	var b strings.Builder
	if len(problems) > 0 {
		fmt.Fprintf(&b, "bunker: %d server(s) need attention\n%s", len(problems), strings.Join(problems, "\n"))
	}
	if len(recovered) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "bunker: OK again: %s", strings.Join(recovered, ", "))
	}
	return b.String(), next
}

// alertDetail is the reason plus what the table shows about it.
func alertDetail(r statusRow) string {
	d := r.problem
	if strings.HasPrefix(r.lastRun, "FAILED") || strings.HasPrefix(r.lastRun, "cannot") || strings.HasPrefix(r.lastRun, "bad") {
		d += ": " + r.lastRun
	}
	if r.age != "-" && r.age != "" {
		d += ", newest snapshot " + strings.TrimSuffix(r.age, " !") + " old"
	}
	return d
}

// notifyStatus sends what planNotify decides and saves the new state. Every
// failure here is only a warning on errw: notifications are optional and
// must not change what status reports or its exit code. A failed send keeps
// the old state, so the next run tries again.
func notifyStatus(ctx context.Context, errw io.Writer, cfgPath string, rows []statusRow, now time.Time) {
	warn := func(format string, args ...any) { fmt.Fprintf(errw, "Warning: "+format+"\n", args...) }

	sender, err := notify.FromEnv()
	if err != nil {
		warn("%v; nothing sent", err)
		return
	}
	if sender == nil {
		warn("--notify: %s is not set; nothing sent", notify.EnvURL)
		return
	}
	statePath, err := notifyStatePath()
	if err != nil {
		warn("notify state: %v; nothing sent", err)
		return
	}
	state, err := loadNotifyState(statePath)
	if err != nil {
		warn("%v; nothing sent", err)
		return
	}
	key, err := filepath.Abs(cfgPath)
	if err != nil {
		key = cfgPath
	}

	text, next := planNotify(state.Configs[key], rows, now)
	if text == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, notify.Timeout)
	defer cancel()
	if err := sender.Send(ctx, text); err != nil {
		warn("%v", err)
		return
	}

	// Servers not checked in this run (status web-01 --notify) keep their
	// state.
	merged := state.Configs[key]
	if merged == nil {
		merged = map[string]serverAlert{}
	}
	for _, r := range rows {
		delete(merged, r.name)
		if a, ok := next[r.name]; ok {
			merged[r.name] = a
		}
	}
	state.Configs[key] = merged
	if err := saveNotifyState(statePath, state); err != nil {
		warn("notify state: %v (the next run may send the same message again)", err)
	}
}

func loadNotifyState(path string) (*notifyState, error) {
	st := &notifyState{Configs: map[string]map[string]serverAlert{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, fmt.Errorf("notify state: %w", err)
	}
	if err := json.Unmarshal(data, st); err != nil {
		return nil, fmt.Errorf("notify state %s: %w (delete it to start over)", path, err)
	}
	if st.Configs == nil {
		st.Configs = map[string]map[string]serverAlert{}
	}
	return st, nil
}

// saveNotifyState writes the state atomically, private to the user: it holds
// server names and problems.
func saveNotifyState(path string, st *notifyState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
