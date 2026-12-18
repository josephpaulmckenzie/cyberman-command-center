package music

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseLRC(t *testing.T) {
	lrc := "[ar:Some Artist]\n[ti:Song]\n" +
		"[00:12.34]First line\n" +
		"[00:15.5]Second line\n" +
		"[01:02.345][01:32.00]Repeated line\n" +
		"not a lyric line\n" +
		"[00:05.00]Early line\n"
	lines := parseLRC(lrc)
	if len(lines) != 5 {
		t.Fatalf("lines = %+v", lines)
	}
	if lines[0].AtMs != 5000 || lines[0].Text != "Early line" {
		t.Fatalf("sorted first = %+v", lines[0])
	}
	if lines[1].AtMs != 12340 {
		t.Fatalf("centiseconds = %+v", lines[1])
	}
	if lines[2].AtMs != 15500 {
		t.Fatalf("deciseconds = %+v", lines[2])
	}
	if lines[3].AtMs != 62345 || lines[4].AtMs != 92000 {
		t.Fatalf("multi-stamp = %+v %+v", lines[3], lines[4])
	}
	if parseLRC("plain text\nno stamps") != nil {
		t.Fatal("plain text should yield no synced lines")
	}
}

func TestPickBestSearch(t *testing.T) {
	results := []lrclibTrack{
		{TrackName: "Song", Duration: 240, PlainLyrics: "wrong version"},
		{TrackName: "Song", Duration: 182, PlainLyrics: "right version"},
		{TrackName: "Song", Duration: 181}, // no lyrics at all
	}
	if idx := pickBestSearch(results, 183); idx != 1 {
		t.Fatalf("best = %d", idx)
	}
	if idx := pickBestSearch(results, 600); idx != -1 {
		t.Fatalf("far duration should not match, got %d", idx)
	}
	if idx := pickBestSearch(nil, 183); idx != -1 {
		t.Fatalf("empty = %d", idx)
	}
}

func TestLyricsFetchAndCache(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			calls++
			switch r.URL.Path {
			case "/api/get":
				if r.URL.Query().Get("track_name") != "Blue Suede" {
					w.WriteHeader(404)
					return
				}
				_, _ = w.Write([]byte(`{"trackName":"Blue Suede",` +
					`"plainLyrics":"plain words",` +
					`"syncedLyrics":"[00:01.00]plain words"}`))
			case "/api/search":
				_, _ = w.Write([]byte(`[{"trackName":"Other",` +
					`"duration":100,"plainLyrics":"found by search"}]`))
			}
		}))
	defer srv.Close()
	c := NewLyricsClient()
	c.base = srv.URL
	res := c.Fetch("Blue Suede", "Someone", "", 100)
	if !res.Found || res.Plain != "plain words" || len(res.Synced) != 1 {
		t.Fatalf("get result = %+v", res)
	}
	// Cached: second fetch makes no new request.
	_ = c.Fetch("Blue Suede", "Someone", "", 100)
	if calls != 1 {
		t.Fatalf("cache miss, calls = %d", calls)
	}
	// 404 on get -> search fallback.
	res = c.Fetch("Missing", "Someone", "", 100)
	if !res.Found || !strings.Contains(res.Plain, "search") {
		t.Fatalf("search fallback = %+v", res)
	}
}

func TestLyricsRateLimited(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
		}))
	defer srv.Close()
	c := NewLyricsClient()
	c.base = srv.URL
	res := c.Fetch("Song", "Artist", "", 0)
	if res.Found || !strings.Contains(res.Message, "rate limited") {
		t.Fatalf("429 result = %+v", res)
	}
}
