package agent

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/kushal1o1/bunker/internal/notify"
)

// maxNotifyError keeps a long pg_dump or tar error from filling the message.
const maxNotifyError = 500

// NotifyFailure tells the notify service that a run of agent name failed.
// It never returns an error: notifications are optional, so a failed send is
// only logged and the run's own result stays what it was. s nil means
// notifications are off.
func NotifyFailure(ctx context.Context, s notify.Sender, log io.Writer, name string, runErr error) {
	if s == nil || runErr == nil {
		return
	}
	reason := runErr.Error()
	if r := []rune(reason); len(r) > maxNotifyError {
		reason = string(r[:maxNotifyError]) + "..."
	}
	text := fmt.Sprintf("bunker: backup of %s failed\n%s\n%s", name, reason,
		time.Now().UTC().Format("2006-01-02 15:04 UTC"))

	// The run may have been stopped (SIGTERM): still worth telling.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), notify.Timeout)
	defer cancel()
	if err := s.Send(ctx, text); err != nil && log != nil {
		fmt.Fprintf(log, "%s %s: %v\n", time.Now().UTC().Format(time.RFC3339), name, err)
	}
}

// checkNotify sends a test message when notifications are on. It is never a
// FAIL: an agent without working notifications still backs up.
func (c *Checker) checkNotify(ctx context.Context) CheckResult {
	switch {
	case c.NotifyErr != nil:
		return CheckResult{Warn, "notify", c.NotifyErr.Error()}
	case c.Notify == nil:
		return CheckResult{OK, "notify", "off (" + notify.EnvURL + " is not set)"}
	}
	ctx, cancel := context.WithTimeout(ctx, notify.Timeout)
	defer cancel()
	text := fmt.Sprintf("bunker: test message from agent %s (bunker agent check)", c.Cfg.Agent.Name)
	if err := c.Notify.Send(ctx, text); err != nil {
		return CheckResult{Warn, "notify", err.Error()}
	}
	return CheckResult{OK, "notify", "test message sent to " + c.Notify.Name()}
}
