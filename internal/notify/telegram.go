package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// telegramMaxText is the Bot API limit for one message.
const telegramMaxText = 4096

// telegram sends through the Bot API's sendMessage. The URL looks like
// https://api.telegram.org/bot<token>/sendMessage?chat_id=<id>. The Bot API
// documents query string and JSON body as separate ways to pass parameters,
// so chat_id is moved from the query into the JSON body next to the text.
type telegram struct {
	endpoint string // the URL without its query
	chatID   any    // an int64 for numeric ids, else the string (@channel)
	client   *http.Client
}

func newTelegram(u *url.URL, client *http.Client) (Sender, error) {
	if !strings.HasPrefix(u.Path, "/bot") || !strings.HasSuffix(u.Path, "/sendMessage") {
		return nil, fmt.Errorf("notify: telegram URL must look like https://api.telegram.org/bot<token>/sendMessage?chat_id=<id>")
	}
	id := u.Query().Get("chat_id")
	if id == "" {
		return nil, fmt.Errorf("notify: telegram URL needs ?chat_id=<id> at the end")
	}
	var chatID any = id
	if n, err := strconv.ParseInt(id, 10, 64); err == nil {
		chatID = n
	}
	endpoint := *u
	endpoint.RawQuery = ""
	return &telegram{endpoint: endpoint.String(), chatID: chatID, client: client}, nil
}

func (t *telegram) Name() string { return "telegram" }

func (t *telegram) Send(ctx context.Context, text string) error {
	if r := []rune(text); len(r) > telegramMaxText {
		text = string(r[:telegramMaxText-3]) + "..."
	}
	body, err := json.Marshal(map[string]any{"chat_id": t.chatID, "text": text})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("notify: telegram: %w", cleanErr(err))
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		return fmt.Errorf("notify: telegram: %w", cleanErr(err))
	}
	defer resp.Body.Close()

	// Every answer is {"ok": bool, "description": "..."}.
	var answer struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err := json.Unmarshal(data, &answer); err != nil {
		return fmt.Errorf("notify: telegram: HTTP %d, unexpected answer", resp.StatusCode)
	}
	if !answer.OK {
		return fmt.Errorf("notify: telegram: HTTP %d: %s", resp.StatusCode, answer.Description)
	}
	return nil
}
