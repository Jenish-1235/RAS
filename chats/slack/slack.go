// Package slack tells a chat channel what RAS has to say, through an
// incoming webhook: Slack's, or any chat that takes the same format, such
// as Mattermost.
package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// timeout is how long one message may take. A chat that is slow or down
// must never hold up what tells it.
const timeout = 10 * time.Second

// Webhook is a channel's incoming webhook. Whoever has its address can
// post to the channel, so it is kept like a token: it is in no error this
// package returns.
type Webhook struct {
	URL    string
	Client *http.Client // http.DefaultClient when nil
}

// escape makes text safe to show: the three characters Slack reads as
// markup stand for themselves.
var escape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// Post sends one message. link, when given, is where to read more, and
// label is what the link is called.
func (w Webhook) Post(ctx context.Context, text, link, label string) error {
	text = escape.Replace(text)
	if link != "" {
		text += fmt.Sprintf("  <%s|%s>", link, escape.Replace(label))
	}
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		return errors.New("the chat's webhook isn't an address")
	}
	req.Header.Set("Content-Type", "application/json")
	client := w.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		// The client's error quotes the address it called. Only what went
		// wrong is passed on.
		var called *url.Error
		if errors.As(err, &called) {
			err = called.Err
		}
		return fmt.Errorf("tell the chat: %w", err)
	}
	defer res.Body.Close()
	said, _ := io.ReadAll(io.LimitReader(res.Body, 256))
	switch status := res.StatusCode; {
	case status/100 == 2:
		return nil
	case status/100 == 4 && status != http.StatusTooManyRequests && status != http.StatusRequestTimeout:
		return &Refused{Status: status, Said: strings.TrimSpace(string(said))}
	}
	return fmt.Errorf("tell the chat: it answered %d: %s", res.StatusCode, strings.TrimSpace(string(said)))
}

// Refused is the chat saying it will never take this message, as it is:
// sent again, it would be refused again. A chat that is busy or down is
// not refusing.
type Refused struct {
	Status int
	Said   string
}

func (r *Refused) Error() string {
	return fmt.Sprintf("tell the chat: it refused the message with %d: %s", r.Status, r.Said)
}
