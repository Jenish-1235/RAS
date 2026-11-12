package slack

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAMessageIsPostedAsTextWithItsLink(t *testing.T) {
	var got map[string]string
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &got); err != nil || r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("got %s %q, %v; want JSON posted", r.Method, raw, err)
		}
	}))
	defer chat.Close()

	err := Webhook{URL: chat.URL}.Post(context.Background(), "shop 1.4 is ready for production & waits <for> approval.", "https://ras.example.com", "RAS")
	if err != nil {
		t.Fatal(err)
	}
	want := "shop 1.4 is ready for production &amp; waits &lt;for&gt; approval.  <https://ras.example.com|RAS>"
	if got["text"] != want {
		t.Fatalf("posted %q, want %q", got["text"], want)
	}
}

func TestAFailureNeverNamesTheWebhook(t *testing.T) {
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid_token", http.StatusForbidden)
	}))
	defer refusing.Close()
	secret := refusing.URL + "/services/T000/B000/not-to-be-shown"

	err := Webhook{URL: secret}.Post(context.Background(), "hello", "", "")
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "invalid_token") || strings.Contains(err.Error(), "not-to-be-shown") {
		t.Fatalf("got %v, want what the chat answered and nothing of its address", err)
	}

	refusing.Close() // nothing listens there any more
	err = Webhook{URL: secret}.Post(context.Background(), "hello", "", "")
	if err == nil || strings.Contains(err.Error(), "not-to-be-shown") || strings.Contains(err.Error(), "127.0.0.1") && strings.Contains(err.Error(), "/services/") {
		t.Fatalf("got %v, want a failure that doesn't quote the webhook", err)
	}
}
