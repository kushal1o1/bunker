// Package notify sends short messages about backups to a chat service.
//
// Notifications are optional: with no BUNKER_NOTIFY_URL nothing is sent, and
// a failed send is reported to the caller but must never fail a backup.
//
// The URL is a secret (a Telegram URL holds the bot token), so it is never
// part of an error message.
package notify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// EnvURL is the environment variable that holds the notify URL.
const EnvURL = "BUNKER_NOTIFY_URL"

// Timeout bounds one send, so a slow service cannot hold up a run.
const Timeout = 10 * time.Second

// Sender delivers one message to one service.
type Sender interface {
	// Name is the service, for messages: "telegram".
	Name() string
	Send(ctx context.Context, text string) error
}

// format is one supported service: how to spot its URL and how to build a
// Sender for it. Adding a service is a new file and one entry in formats.
type format struct {
	name    string
	matches func(u *url.URL) bool
	build   func(u *url.URL, client *http.Client) (Sender, error)
}

var formats = []format{
	{name: "telegram", matches: hostIs("api.telegram.org"), build: newTelegram},
}

func hostIs(host string) func(*url.URL) bool {
	return func(u *url.URL) bool { return strings.EqualFold(u.Hostname(), host) }
}

// FromEnv builds a Sender from BUNKER_NOTIFY_URL. It returns nil, nil when
// the variable is not set: notifications are off.
func FromEnv() (Sender, error) {
	raw := strings.TrimSpace(os.Getenv(EnvURL))
	if raw == "" {
		return nil, nil
	}
	return FromURL(raw)
}

// FromURL picks the service from the URL's host.
func FromURL(raw string) (Sender, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		// url.Parse errors quote the whole URL, token included.
		return nil, fmt.Errorf("notify: %s is not a valid URL", EnvURL)
	}
	if u.Scheme != "https" {
		return nil, fmt.Errorf("notify: %s must start with https://", EnvURL)
	}
	for _, f := range formats {
		if f.matches(u) {
			return f.build(u, newClient())
		}
	}
	return nil, fmt.Errorf("notify: unsupported URL host %s (supported: %s)", u.Hostname(), supported())
}

func supported() string {
	names := make([]string, len(formats))
	for i, f := range formats {
		names[i] = f.name
	}
	return strings.Join(names, ", ")
}

// newClient does not follow redirects: a redirect would send the token on
// to another address.
func newClient() *http.Client {
	return &http.Client{
		Timeout: Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// cleanErr drops the URL from an HTTP client error. A *url.Error prints as
// `Post "https://...": <cause>`, which would put the token in a log.
func cleanErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return fmt.Errorf("no answer within %s", Timeout)
		}
		return ue.Err
	}
	return err
}
