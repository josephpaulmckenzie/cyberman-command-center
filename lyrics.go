package main

// Lyrics for the music player via LRCLIB (free, no API key):
//   GET https://lrclib.net/api/get?artist_name=&track_name=&album_name=&duration=
//   fallback GET https://lrclib.net/api/search?track_name=&artist_name=
// Only title/artist/album/duration leave the Mac. Results are cached
// per track; 404/429 are handled honestly ("no lyrics found" /
// "lyrics service busy"), never faked.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type lyricLine struct {
	AtMs int64  `json:"atMs"`
	Text string `json:"text"`
}

var lrcStamp = regexp.MustCompile(`\[(\d+):(\d{2})(?:[.:](\d{1,3}))?\]`)

// parseLRC turns synced LRC text into timed lines. Handles multiple
// timestamps per line and ignores metadata tags ([ar:...] etc.).
func parseLRC(s string) []lyricLine {
	var out []lyricLine
	for _, raw := range strings.Split(s, "\n") {
		stamps := lrcStamp.FindAllStringSubmatchIndex(raw, -1)
		if len(stamps) == 0 {
			continue
		}
		text := strings.TrimSpace(lrcStamp.ReplaceAllString(raw, ""))
		for _, m := range stamps {
			min, _ := strconv.Atoi(raw[m[2]:m[3]])
			sec, _ := strconv.Atoi(raw[m[4]:m[5]])
			ms := int64(min*60_000 + sec*1000)
			if m[6] >= 0 {
				frac := raw[m[6]:m[7]]
				v, _ := strconv.Atoi(frac)
				switch len(frac) {
				case 1:
					ms += int64(v * 100)
				case 2:
					ms += int64(v * 10)
				default:
					ms += int64(v)
				}
			}
			out = append(out, lyricLine{AtMs: ms, Text: text})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AtMs < out[j].AtMs })
	return out
}

type lrclibTrack struct {
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	AlbumName    string  `json:"albumName"`
	Duration     float64 `json:"duration"`
	PlainLyrics  string  `json:"plainLyrics"`
	SyncedLyrics string  `json:"syncedLyrics"`
	Instrumental bool    `json:"instrumental"`
}

// pickBestSearch chooses the search result whose duration is closest
// to the playing track (within 15s when duration is known); -1 if
// nothing plausible.
func pickBestSearch(results []lrclibTrack, durationSec float64) int {
	best, bestDiff := -1, 1e18
	for i, r := range results {
		if r.PlainLyrics == "" && r.SyncedLyrics == "" && !r.Instrumental {
			continue
		}
		diff := 0.0
		if durationSec > 0 && r.Duration > 0 {
			diff = durationSec - r.Duration
			if diff < 0 {
				diff = -diff
			}
			if diff > 15 {
				continue
			}
		}
		if diff < bestDiff {
			best, bestDiff = i, diff
		}
	}
	return best
}

type lyricsResult struct {
	Found   bool        `json:"found"`
	Plain   string      `json:"plain,omitempty"`
	Synced  []lyricLine `json:"synced,omitempty"`
	Source  string      `json:"source,omitempty"`
	Message string      `json:"message,omitempty"`
}

type lyricsClient struct {
	base string
	hc   *http.Client
	mu   sync.Mutex
	// cache key: title|artist|album|durationSec(rounded)
	cache map[string]lyricsResult
}

func newLyricsClient() *lyricsClient {
	return &lyricsClient{
		base:  "https://lrclib.net",
		hc:    &http.Client{Timeout: 10 * time.Second},
		cache: map[string]lyricsResult{},
	}
}

func (c *lyricsClient) get(path string, out any) (int, error) {
	req, err := http.NewRequest(http.MethodGet, c.base+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent",
		"CybermanCommandCenter/1.3 (personal use)")
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return resp.StatusCode, err
	}
	return resp.StatusCode, nil
}

func trackToResult(t lrclibTrack, source string) lyricsResult {
	if t.Instrumental {
		return lyricsResult{Found: true, Source: source,
			Message: "Instrumental track — no lyrics."}
	}
	res := lyricsResult{Found: true, Plain: t.PlainLyrics, Source: source}
	if t.SyncedLyrics != "" {
		res.Synced = parseLRC(t.SyncedLyrics)
	}
	if res.Plain == "" && len(res.Synced) == 0 {
		return lyricsResult{Found: false, Message: "No lyrics found for this track."}
	}
	return res
}

func (c *lyricsClient) fetch(title, artist, album string, durationSec float64) lyricsResult {
	key := strings.ToLower(strings.Join([]string{
		title, artist, album,
		strconv.Itoa(int(durationSec + 0.5)),
	}, "|"))
	c.mu.Lock()
	if hit, ok := c.cache[key]; ok {
		c.mu.Unlock()
		return hit
	}
	c.mu.Unlock()

	res := c.fetchUncached(title, artist, album, durationSec)
	// Cache hits and honest misses; don't cache transient errors.
	if res.Found || res.Message == "No lyrics found for this track." {
		c.mu.Lock()
		c.cache[key] = res
		c.mu.Unlock()
	}
	return res
}

func (c *lyricsClient) fetchUncached(title, artist, album string, durationSec float64) lyricsResult {
	q := url.Values{}
	q.Set("track_name", title)
	q.Set("artist_name", artist)
	if album != "" {
		q.Set("album_name", album)
	}
	if durationSec > 0 {
		q.Set("duration", strconv.Itoa(int(durationSec+0.5)))
	}
	var track lrclibTrack
	code, err := c.get("/api/get?"+q.Encode(), &track)
	if err == nil && code == http.StatusOK {
		return trackToResult(track, "lrclib")
	}
	if code == http.StatusTooManyRequests {
		return lyricsResult{Found: false,
			Message: "Lyrics service is busy (rate limited) — try again in a bit."}
	}
	// Fallback: search, pick best duration match.
	sq := url.Values{}
	sq.Set("track_name", title)
	sq.Set("artist_name", artist)
	var results []lrclibTrack
	code, err = c.get("/api/search?"+sq.Encode(), &results)
	if err != nil {
		return lyricsResult{Found: false,
			Message: fmt.Sprintf("Lyrics lookup failed (%v).", err)}
	}
	if code == http.StatusTooManyRequests {
		return lyricsResult{Found: false,
			Message: "Lyrics service is busy (rate limited) — try again in a bit."}
	}
	if code != http.StatusOK || len(results) == 0 {
		return lyricsResult{Found: false,
			Message: "No lyrics found for this track."}
	}
	if idx := pickBestSearch(results, durationSec); idx >= 0 {
		return trackToResult(results[idx], "lrclib search")
	}
	return lyricsResult{Found: false,
		Message: "No lyrics found for this track."}
}

func (s *server) handleLyrics(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	title := strings.TrimSpace(q.Get("title"))
	artist := strings.TrimSpace(q.Get("artist"))
	if title == "" || artist == "" {
		writeJSON(w, 200, map[string]any{"ok": true, "lyrics": lyricsResult{
			Found: false, Message: "No track playing — nothing to look up."}})
		return
	}
	durationSec, _ := strconv.ParseFloat(q.Get("duration"), 64)
	if s.lyrics == nil {
		s.lyrics = newLyricsClient()
	}
	res := s.lyrics.fetch(title, artist, strings.TrimSpace(q.Get("album")), durationSec)
	writeJSON(w, 200, map[string]any{"ok": true, "lyrics": res})
}
