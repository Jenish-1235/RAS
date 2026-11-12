package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/chats/slack"
	"github.com/Jenish-1235/ras/internal/engine"
)

const (
	// tellEvery is how often the chat is told what happened since.
	tellEvery = 2 * time.Second
	// stale is how old news may be and still be told. A chat that was down
	// for a day is not sent a day of releases when it comes back.
	stale = time.Hour
)

// announce tells the chat the news recorded after the event numbered
// after, in order, and returns the number of the last one dealt with. It
// stops at the first message that can't be sent: that one is tried again
// next time, so nothing is told out of order. A message the chat refuses
// for good is passed over, or it would hold back all the news after it.
// link is where RAS is read.
func announce(ctx context.Context, e *engine.Engine, chat slack.Webhook, link string, after int64, now time.Time, logger *slog.Logger) int64 {
	for _, ev := range e.News(after) {
		if now.Sub(ev.At) < stale {
			text := ev.Summary
			if !strings.Contains(text, ev.Service) {
				text = ev.Service + ": " + text
			}
			var refused *slack.Refused
			if err := chat.Post(ctx, text, link, ev.Release); errors.As(err, &refused) {
				logger.Warn("the chat refused a message, which was passed over", "event", ev.Seq, "error", err)
			} else if err != nil {
				logger.Warn("the chat wasn't told", "event", ev.Seq, "error", err)
				return after
			}
		}
		after = ev.Seq
	}
	return after
}

// tell keeps the chat told until ctx ends. What was recorded before it
// started was told then, or is no longer news.
func tell(ctx context.Context, e *engine.Engine, chat slack.Webhook, link string, logger *slog.Logger) {
	told := e.Recorded()
	ticker := time.NewTicker(tellEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			told = announce(ctx, e, chat, link, told, now, logger)
		}
	}
}
