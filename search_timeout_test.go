package main

import (
	"strings"
	"testing"
	"time"
)

func TestSearchTimeoutNotifiesWithMagnetButtonAfterRestart(t *testing.T) {
	r := setup(t)
	if err := r.bot.handle(msg("/movie Film")); err != nil {
		t.Fatal(err)
	}
	r.action(t, "pick")
	r.action(t, "add")
	deadline := time.Unix(r.bot.state.Requests[0].SearchDeadline, 0)
	if remaining := time.Until(deadline); remaining > searchTimeout || remaining < searchTimeout-time.Minute {
		t.Fatalf("unexpected search deadline: %v remaining", remaining)
	}
	if err := r.bot.active(70); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.messages[len(r.messages)-1], "waiting for the automatic search") {
		t.Fatal(r.messages)
	}
	restart := func() {
		t.Helper()
		r.bot = newBot(r.bot.cfg, r.server.Client())
		if err := r.bot.load(); err != nil {
			t.Fatal(err)
		}
	}
	restart()
	r.calls, r.messages = nil, nil
	if err := r.bot.pollSearchTimeouts(deadline.Add(-time.Second)); err != nil || len(r.calls) != 0 {
		t.Fatalf("timeout checked too early: %v %v", err, r.calls)
	}
	if err := r.bot.pollSearchTimeouts(deadline); err != nil {
		t.Fatal(err)
	}
	if len(r.messages) != 1 || !strings.Contains(r.messages[0], "Search timed out for #1 Film") || len(r.added) != 1 {
		t.Fatalf("expected one alert and no ARR changes: %v %v", r.messages, r.added)
	}
	alert := r.telegramBodies[len(r.telegramBodies)-1]
	button := maps(alert["reply_markup"].(map[string]any)["inline_keyboard"].([]any)[0])[0]
	if alert["chat_id"] != float64(70) || button["callback_data"] != "magnet:1" {
		t.Fatal(alert)
	}
	restart()
	if err := r.bot.pollSearchTimeouts(deadline.Add(time.Minute)); err != nil || len(r.messages) != 1 {
		t.Fatalf("duplicate timeout alert: %v %v", err, r.messages)
	}
	if err := r.bot.active(70); err != nil || !strings.Contains(r.messages[len(r.messages)-1], "search timed out") {
		t.Fatalf("timeout not shown in Downloads: %v %v", err, r.messages)
	}
	if err := r.bot.handle(Update{Callback: &Callback{ID: "callback", From: User{ID: 7}, Message: *msg("").Message, Data: button["callback_data"].(string)}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.messages[len(r.messages)-1], "Send the magnet link for #1 Film") {
		t.Fatal(r.messages)
	}
	if err := r.bot.handle(msg(testMagnet)); err != nil || !strings.Contains(r.messages[len(r.messages)-1], "Download this manually selected torrent") {
		t.Fatalf("magnet fallback did not open confirmation: %v %v", err, r.messages)
	}
}

func TestSearchTimeoutSkipsRequestsWithDownloads(t *testing.T) {
	for _, state := range []string{"downloading", "pending", "imported", "manual", "cancelled", "legacy"} {
		t.Run(state, func(t *testing.T) {
			r := setup(t)
			movieRequest(r)
			req := &r.bot.state.Requests[0]
			req.SearchDeadline = 100
			row := r.queueMovie[0]
			r.queueMovie = nil
			switch state {
			case "downloading":
				r.queueMovie = []map[string]any{row}
			case "pending":
				r.queueMovie = []map[string]any{{"movieId": 81, "status": "delay"}}
			case "imported":
				r.movieDetail = map[string]any{"hasFile": true}
			case "manual":
				req.ManualHash = "abcd"
			case "cancelled":
				req.Cancelled = true
			case "legacy":
				req.SearchDeadline = 0
			}
			if err := r.bot.pollSearchTimeouts(time.Unix(100, 0)); err != nil || len(r.messages) != 0 {
				t.Fatalf("unexpected timeout alert: %v %v", err, r.messages)
			}
			if req.SearchTimedOut || (state != "cancelled" && req.SearchDeadline != 0) {
				t.Fatal(*req)
			}
		})
	}
}

func TestSearchTimeoutRetriesAndMatchesRequestedSeason(t *testing.T) {
	r := setup(t)
	seriesRequest(r)
	r.queueSeries[0]["episode"] = map[string]any{"seasonNumber": 1}
	req := &r.bot.state.Requests[0]
	req.SearchDeadline = 100
	now := time.Unix(100, 0)
	r.failQueue = true
	if err := r.bot.pollSearchTimeouts(now); err == nil || len(r.messages) != 0 || req.SearchDeadline != 100 {
		t.Fatalf("ARR failure should not be treated as an empty queue: %v %v", err, r.messages)
	}
	r.failQueue, r.failSend = false, true
	if err := r.bot.pollSearchTimeouts(now); err == nil || req.SearchDeadline != 100 || req.SearchTimedOut {
		t.Fatalf("failed Telegram send should remain retryable: %v %+v", err, *req)
	}
	r.failSend = false
	if err := r.bot.pollSearchTimeouts(now); err != nil || len(r.messages) != 1 || !req.SearchTimedOut {
		t.Fatalf("a different season should not block timeout: %v %v", err, r.messages)
	}
}

func TestRerequestResetsSearchDeadline(t *testing.T) {
	for _, languages := range []bool{false, true} {
		r := setup(t)
		if languages {
			r.bot.cfg.BazarrURL, r.bot.cfg.BazarrKey = r.server.URL, "bazarr-secret"
		}
		movieRequest(r)
		r.bot.state.Requests[0].SearchTimedOut = true
		if err := r.bot.recordRequest(RequestRecord{Kind: "movie", ItemID: 81, Chat: 70, SearchDeadline: 200, Language: "original"}); err != nil {
			t.Fatal(err)
		}
		if reqs := r.bot.state.Requests; len(reqs) != 1 || reqs[0].SearchDeadline != 200 || reqs[0].SearchTimedOut {
			t.Fatalf("retry should replace the timeout on the same request: %+v", reqs)
		}
	}
}
