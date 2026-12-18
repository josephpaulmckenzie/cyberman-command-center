package music

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUpscaleArtwork(t *testing.T) {
	in := "https://is1-ssl.mzstatic.com/image/thumb/Music/abc/100x100bb.jpg"
	want := "https://is1-ssl.mzstatic.com/image/thumb/Music/abc/600x600bb.jpg"
	if got := upscaleArtwork(in); got != want {
		t.Fatalf("upscale = %q want %q", got, want)
	}
	plain := "https://example.com/art.jpg"
	if got := upscaleArtwork(plain); got != plain {
		t.Fatalf("no-token URL changed: %q", got)
	}
}

func TestPickArtworkTrack(t *testing.T) {
	tracks := []artCandidate{
		{artist: "Someone Else", title: "Like a Rolling Stone", artURL: "a"},
		{artist: "Bob Dylan", title: "Like a Rolling Stone (Live)", album: "Live 1966", durationSec: 500, artURL: "b"},
		{artist: "Bob Dylan", title: "Like a Rolling Stone", album: "Highway 61 Revisited", durationSec: 369, artURL: "c"},
		{artist: "Bob Dylan", title: "Tangled Up in Blue", artURL: "d"},
	}
	tr, ok := pickCandidate(tracks, "Like a Rolling Stone", "Bob Dylan", "Highway 61 Revisited", 369)
	if !ok || tr.artURL != "c" {
		t.Fatalf("picked %+v ok=%v, want studio album match", tr, ok)
	}
	if _, ok := pickCandidate(tracks, "Unknown Song", "Bob Dylan", "", 0); ok {
		t.Fatal("wrong title must not match")
	}
	if _, ok := pickCandidate(tracks, "Like a Rolling Stone", "Nobody", "", 0); ok {
		t.Fatal("wrong artist must not match")
	}
	if _, ok := pickCandidate(nil, "x", "y", "", 0); ok {
		t.Fatal("empty results must not match")
	}
}

func TestArtworkLookupCacheAndRateLimit(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/search" || r.URL.Query().Get("entity") != "song" {
			t.Errorf("bad iTunes query: %s", r.URL.String())
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
			{"artistName": "Bob Dylan", "trackName": "Like a Rolling Stone",
				"collectionName":  "Highway 61 Revisited",
				"artworkUrl100":   "https://is1-ssl.mzstatic.com/image/thumb/x/100x100bb.jpg",
				"trackTimeMillis": 369000},
		}})
	}))
	defer srv.Close()
	c := NewArtworkClient()
	c.itunesBase = srv.URL
	c.mbBase, c.caaBase, c.deezerBase = srv.URL, srv.URL, srv.URL
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }

	res := c.Lookup("Like a Rolling Stone", "Bob Dylan", "Highway 61 Revisited", 369)
	if !res.Found || !strings.Contains(res.URL, "600x600") {
		t.Fatalf("lookup = %+v", res)
	}
	// Cache: same track, no second network call even inside rate window.
	res2 := c.Lookup("Like a Rolling Stone", "Bob Dylan", "Highway 61 Revisited", 369)
	if !res2.Found || calls != 1 {
		t.Fatalf("cache miss: %+v calls=%d", res2, calls)
	}
	// Different track inside 3s window: rate-limited, no network.
	res3 := c.Lookup("Tangled Up in Blue", "Bob Dylan", "", 0)
	if res3.Found || calls != 1 || !strings.Contains(res3.Message, "rate-limited") {
		t.Fatalf("rate limit = %+v calls=%d", res3, calls)
	}
	// Missing metadata: honest message, no network.
	if res := c.Lookup("", "Bob Dylan", "", 0); res.Found || calls != 1 {
		t.Fatalf("missing title = %+v calls=%d", res, calls)
	}
}
