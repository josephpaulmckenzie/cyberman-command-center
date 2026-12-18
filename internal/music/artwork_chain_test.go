package music

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Fixture servers for the artwork chain: iTunes -> MusicBrainz +
// Cover Art Archive -> Deezer. No live network.
type artStubs struct {
	calls map[string]*int32
}

func newArtStubs(t *testing.T, itunesHit, mbHit, deezerHit bool) (*ArtworkClient, *artStubs) {
	t.Helper()
	st := &artStubs{calls: map[string]*int32{}}
	for _, k := range []string{"itunes", "mb", "caa", "deezer"} {
		var n int32
		st.calls[k] = &n
	}
	serve := func(key string, payload any, check func(*http.Request)) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(st.calls[key], 1)
			if check != nil {
				check(r)
			}
			_ = json.NewEncoder(w).Encode(payload)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	itunesPayload := map[string]any{"results": []any{}}
	if itunesHit {
		itunesPayload = map[string]any{"results": []map[string]any{
			{"artistName": "Bob Dylan", "trackName": "Like a Rolling Stone",
				"collectionName":  "Highway 61 Revisited",
				"artworkUrl100":   "https://is1-ssl.mzstatic.com/image/thumb/x/100x100bb.jpg",
				"trackTimeMillis": 369000},
		}}
	}
	itunes := serve("itunes", itunesPayload, func(r *http.Request) {
		if r.URL.Query().Get("entity") != "song" {
			t.Errorf("bad iTunes query: %s", r.URL.String())
		}
	})
	mbPayload := map[string]any{"recordings": []any{}}
	if mbHit {
		mbPayload = map[string]any{"recordings": []map[string]any{
			{"title": "Like a Rolling Stone", "length": 369000,
				"artist-credit": []map[string]any{{"name": "Bob Dylan"}},
				"releases": []map[string]any{
					{"id": "rel-noart", "title": "Some Compilation"},
					{"id": "rel-hwy61", "title": "Highway 61 Revisited"},
				}},
		}}
	}
	mb := serve("mb", mbPayload, func(r *http.Request) {
		if !strings.Contains(r.Header.Get("User-Agent"), "CybermanCommandCenter") {
			t.Errorf("MusicBrainz needs a proper User-Agent, got %q", r.Header.Get("User-Agent"))
		}
		if !strings.Contains(r.URL.Query().Get("query"), "recording:") {
			t.Errorf("bad MB query: %s", r.URL.String())
		}
	})
	caa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(st.calls["caa"], 1)
		if strings.HasSuffix(r.URL.Path, "rel-hwy61") {
			_ = json.NewEncoder(w).Encode(map[string]any{"images": []map[string]any{
				{"front": false, "image": "https://caa/back.jpg"},
				{"front": true, "image": "https://caa/front-full.jpg",
					"thumbnails": map[string]string{"500": "https://caa/front-500.jpg"}},
			}})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(caa.Close)
	deezerPayload := map[string]any{"data": []any{}}
	if deezerHit {
		deezerPayload = map[string]any{"data": []map[string]any{
			{"title": "Like a Rolling Stone", "duration": 369,
				"artist": map[string]any{"name": "Bob Dylan"},
				"album":  map[string]any{"title": "Highway 61 Revisited", "cover_xl": "https://deezer/cover_xl.jpg"}},
		}}
	}
	deezer := serve("deezer", deezerPayload, nil)

	c := NewArtworkClient()
	c.itunesBase, c.mbBase, c.caaBase, c.deezerBase = itunes.URL, mb.URL, caa.URL, deezer.URL
	return c, st
}

func TestArtworkChainOrder(t *testing.T) {
	now := time.Unix(1000, 0)
	// iTunes hit: later sources never called, URL upscaled.
	c, st := newArtStubs(t, true, true, true)
	c.now = func() time.Time { return now }
	res := c.Lookup("Like a Rolling Stone", "Bob Dylan", "Highway 61 Revisited", 369)
	if !res.Found || res.Source != "iTunes" || !strings.Contains(res.URL, "600x600") {
		t.Fatalf("itunes step = %+v", res)
	}
	if *st.calls["mb"] != 0 || *st.calls["deezer"] != 0 {
		t.Fatalf("chain continued after iTunes hit: mb=%d deezer=%d", *st.calls["mb"], *st.calls["deezer"])
	}
	// iTunes miss -> MusicBrainz/CAA hit (album release preferred,
	// front thumbnail), Deezer never called.
	c, st = newArtStubs(t, false, true, true)
	c.now = func() time.Time { return now }
	res = c.Lookup("Like a Rolling Stone", "Bob Dylan", "Highway 61 Revisited", 369)
	if !res.Found || res.Source != "MusicBrainz/Cover Art Archive" || res.URL != "https://caa/front-500.jpg" {
		t.Fatalf("mb step = %+v", res)
	}
	if *st.calls["deezer"] != 0 {
		t.Fatal("chain continued after MusicBrainz hit")
	}
	// iTunes + MB miss -> Deezer hit.
	c, st = newArtStubs(t, false, false, true)
	c.now = func() time.Time { return now }
	res = c.Lookup("Like a Rolling Stone", "Bob Dylan", "", 369)
	if !res.Found || res.Source != "Deezer" || res.URL != "https://deezer/cover_xl.jpg" {
		t.Fatalf("deezer step = %+v", res)
	}
}

func TestArtworkAllMissCacheAndTTL(t *testing.T) {
	c, st := newArtStubs(t, false, false, false)
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	res := c.Lookup("Obscure Song", "Obscure Artist", "", 0)
	if res.Found || !strings.Contains(res.Message, "No album art found") {
		t.Fatalf("all-miss = %+v", res)
	}
	if total := *st.calls["itunes"] + *st.calls["mb"] + *st.calls["deezer"]; total != 3 {
		t.Fatalf("expected one call per source, got %d", total)
	}
	// Miss is cached: immediate retry makes no network calls.
	res = c.Lookup("Obscure Song", "Obscure Artist", "", 0)
	if res.Found || *st.calls["itunes"] != 1 {
		t.Fatalf("miss not cached: %+v itunes=%d", res, *st.calls["itunes"])
	}
	// After miss TTL (10m) it retries the chain.
	now = now.Add(11 * time.Minute)
	res = c.Lookup("Obscure Song", "Obscure Artist", "", 0)
	if res.Found || *st.calls["itunes"] != 2 {
		t.Fatalf("miss TTL retry failed: %+v itunes=%d", res, *st.calls["itunes"])
	}
}
