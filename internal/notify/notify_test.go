package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const testToken = "123456:SECRET-token-value"

// telegramTo builds a telegram Sender that talks to srv instead of
// api.telegram.org.
func telegramTo(t *testing.T, srv *httptest.Server, chatID string) Sender {
	t.Helper()
	u, err := url.Parse(srv.URL + "/bot" + testToken + "/sendMessage?chat_id=" + chatID)
	if err != nil {
		t.Fatal(err)
	}
	s, err := newTelegram(u, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTelegramSendsChatIDAndTextAsJSON(t *testing.T) {
	var gotPath, gotQuery string
	var got map[string]any
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("body is not JSON: %v", err)
		}
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()

	if err := telegramTo(t, srv, "4242").Send(context.Background(), "backup failed"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if gotPath != "/bot"+testToken+"/sendMessage" || gotQuery != "" {
		t.Errorf("request went to %s?%s", gotPath, gotQuery)
	}
	// A numeric chat id is sent as a number, the text as given.
	if got["chat_id"] != float64(4242) || got["text"] != "backup failed" {
		t.Errorf("body = %v", got)
	}
}

// The URL holds the bot token, and errors end up in logs and status.json.
func TestErrorsNeverContainTheToken(t *testing.T) {
	refused := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
	}))
	defer refused.Close()
	err := telegramTo(t, refused, "1").Send(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "Unauthorized") {
		t.Errorf("refused send: err = %v, want the service's reason", err)
	}
	errs := []error{err}

	gone := httptest.NewTLSServer(http.NotFoundHandler())
	s := telegramTo(t, gone, "1")
	gone.Close()
	errs = append(errs, s.Send(context.Background(), "x"))

	for _, raw := range []string{
		"http://api.telegram.org/bot" + testToken + "/sendMessage?chat_id=1",
		"https://api.telegram.org/bot" + testToken + "/sendMessage",
		"https://example.com/bot" + testToken + "/sendMessage?chat_id=1",
		"https://api.telegram.org/bot" + testToken + "/sendMessage?chat_id=1%zz",
		"::not a url " + testToken,
	} {
		_, err := FromURL(raw)
		if err == nil {
			t.Errorf("FromURL(%q) accepted", raw)
		}
		errs = append(errs, err)
	}

	for _, err := range errs {
		if err != nil && strings.Contains(err.Error(), "SECRET") {
			t.Errorf("error leaks the token: %v", err)
		}
	}
}
