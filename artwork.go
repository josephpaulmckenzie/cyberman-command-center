package main

// Album-art fallback chain, same pattern as lyrics. When
// Pandora/MediaSession gives title+artist but no art (the UI checks
// embedded art first — step 1), Command Center looks server-side:
//   2. iTunes Search API (free, no key), artwork upscaled 600x600
//   3. MusicBrainz recording search + Cover Art Archive front cover
//   4. Deezer public search API album cover
// Only title/artist/album leave the Mac. Hits and misses are cached
// per track (misses expire after 10 minutes so a later play can
// retry), uncached lookups are spaced ~3s apart (iTunes ~20/min,
// MusicBrainz 1/s guidance), and if every source misses the honest
// Cyberman placeholder stays.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

var artworkUA = "CybermanCommandCenter/" + ccVersion + " (personal home dashboard)"

type artworkResult struct {
	Found   bool   `json:"found"`
	URL     string `json:"url,omitempty"`
	Source  string `json:"source,omitempty"`
	Message string `json:"message,omitempty"`
}

type artCandidate struct {
	artist, title, album string
	durationSec          int
	artURL               string
}

type cacheEntry struct {
	res     artworkResult
	expires time.Time
}

type artworkClient struct {
	itunesBase string
	mbBase     string
	caaBase    string
	deezerBase string
	hc         *http.Client
	mu         sync.Mutex
	cache      map[string]cacheEntry
	last       time.Time
	now        func() time.Time
}

func newArtworkClient() *artworkClient {
	return &artworkClient{
		itunesBase: "https://itunes.apple.com",
		mbBase:     "https://musicbrainz.org",
		caaBase:    "https://coverartarchive.org",
		deezerBase: "https://api.deezer.com",
		hc:         &http.Client{Timeout: 8 * time.Second},
		cache:      map[string]cacheEntry{},
		now:        time.Now,
	}
}

func artworkKey(title, artist, album string) string {
	return strings.ToLower(strings.TrimSpace(artist)) + "|" +
		strings.ToLower(strings.TrimSpace(title)) + "|" +
		strings.ToLower(strings.TrimSpace(album))
}

// upscaleArtwork swaps the iTunes 100x100 size token for 600x600;
// URLs without the token are returned unchanged (honest fallback).
func upscaleArtwork(u string) string {
	if strings.Contains(u, "100x100") {
		return strings.Replace(u, "100x100", "600x600", 1)
	}
	return u
}

func normText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' {
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// pickCandidate scores candidates from any source; a match needs
// both artist and title to line up reasonably, album/duration
// break ties. Wrong artist/title never shows its art.
func pickCandidate(cands []artCandidate, title, artist, album string, durationSec int) (artCandidate, bool) {
	nt, na, nal := normText(title), normText(artist), normText(album)
	best := -1
	bestScore := 0
	for i, tr := range cands {
		if tr.artURL == "" {
			continue
		}
		score := 0
		ta, tt := normText(tr.artist), normText(tr.title)
		switch {
		case ta == na:
			score += 40
		case ta != "" && (strings.Contains(ta, na) || strings.Contains(na, ta)):
			score += 25
		default:
			continue
		}
		switch {
		case tt == nt:
			score += 40
		case tt != "" && (strings.Contains(tt, nt) || strings.Contains(nt, tt)):
			score += 25
		default:
			continue
		}
		if nal != "" && normText(tr.album) == nal {
			score += 10
		}
		if durationSec > 0 && tr.durationSec > 0 {
			diff := tr.durationSec - durationSec
			if diff < 0 {
				diff = -diff
			}
			if diff <= 2 {
				score += 10
			} else if diff <= 10 {
				score += 4
			}
		}
		if score > bestScore {
			bestScore = score
			best = i
		}
	}
	if best < 0 || bestScore < 50 {
		return artCandidate{}, false
	}
	return cands[best], true
}

func (c *artworkClient) getJSON(rawURL string, out any) bool {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", artworkUA)
	req.Header.Set("Accept", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return json.Unmarshal(data, out) == nil
}

// --- source 2: iTunes Search ---

type itunesTrack struct {
	ArtistName     string `json:"artistName"`
	TrackName      string `json:"trackName"`
	CollectionName string `json:"collectionName"`
	ArtworkURL100  string `json:"artworkUrl100"`
	TrackTimeMs    int64  `json:"trackTimeMillis"`
}

func (c *artworkClient) fromITunes(title, artist, album string, durationSec int) (string, bool) {
	q := url.Values{
		"term":   {artist + " " + title},
		"media":  {"music"},
		"entity": {"song"},
		"limit":  {"5"},
	}
	var payload struct {
		Results []itunesTrack `json:"results"`
	}
	if !c.getJSON(c.itunesBase+"/search?"+q.Encode(), &payload) {
		return "", false
	}
	cands := make([]artCandidate, 0, len(payload.Results))
	for _, tr := range payload.Results {
		cands = append(cands, artCandidate{
			artist: tr.ArtistName, title: tr.TrackName, album: tr.CollectionName,
			durationSec: int(tr.TrackTimeMs / 1000), artURL: upscaleArtwork(tr.ArtworkURL100),
		})
	}
	if best, ok := pickCandidate(cands, title, artist, album, durationSec); ok {
		return best.artURL, true
	}
	return "", false
}

// --- source 3: MusicBrainz + Cover Art Archive ---

type mbRecording struct {
	Title        string `json:"title"`
	LengthMs     int64  `json:"length"`
	ArtistCredit []struct {
		Name string `json:"name"`
	} `json:"artist-credit"`
	Releases []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	} `json:"releases"`
}

func (c *artworkClient) fromMusicBrainz(title, artist, album string, durationSec int) (string, bool) {
	strip := func(s string) string { return strings.ReplaceAll(s, `"`, "") }
	query := `recording:"` + strip(title) + `" AND artist:"` + strip(artist) + `"`
	q := url.Values{"query": {query}, "fmt": {"json"}, "limit": {"5"}}
	var payload struct {
		Recordings []mbRecording `json:"recordings"`
	}
	if !c.getJSON(c.mbBase+"/ws/2/recording/?"+q.Encode(), &payload) {
		return "", false
	}
	// Score recordings (art URL unknown until CAA answers, so use a
	// placeholder URL for scoring, then walk releases best-first).
	type scored struct {
		rec   mbRecording
		score int
	}
	var ranked []scored
	for _, rec := range payload.Recordings {
		name := ""
		if len(rec.ArtistCredit) > 0 {
			name = rec.ArtistCredit[0].Name
		}
		cand := artCandidate{artist: name, title: rec.Title,
			durationSec: int(rec.LengthMs / 1000), artURL: "x"}
		if _, ok := pickCandidate([]artCandidate{cand}, title, artist, "", durationSec); !ok {
			continue
		}
		score := 0
		if normText(rec.Title) == normText(title) {
			score += 40
		}
		for _, rel := range rec.Releases {
			if album != "" && normText(rel.Title) == normText(album) {
				score += 10
			}
		}
		ranked = append(ranked, scored{rec, score})
	}
	// Stable insertion sort, best first (tiny n).
	for i := 1; i < len(ranked); i++ {
		for k := i; k > 0 && ranked[k].score > ranked[k-1].score; k-- {
			ranked[k], ranked[k-1] = ranked[k-1], ranked[k]
		}
	}
	for _, r := range ranked {
		// Prefer the release whose title matches the album.
		releases := r.rec.Releases
		for i, rel := range releases {
			if album != "" && normText(rel.Title) == normText(album) && i != 0 {
				releases[0], releases[i] = releases[i], releases[0]
				break
			}
		}
		for _, rel := range releases {
			if rel.ID == "" {
				continue
			}
			if u, ok := c.coverArt(rel.ID); ok {
				return u, true
			}
		}
	}
	return "", false
}

func (c *artworkClient) coverArt(releaseID string) (string, bool) {
	var payload struct {
		Images []struct {
			Front      bool              `json:"front"`
			Image      string            `json:"image"`
			Thumbnails map[string]string `json:"thumbnails"`
		} `json:"images"`
	}
	if !c.getJSON(c.caaBase+"/release/"+url.PathEscape(releaseID), &payload) {
		return "", false
	}
	for _, img := range payload.Images {
		if !img.Front {
			continue
		}
		for _, size := range []string{"500", "large", "250", "small"} {
			if u := img.Thumbnails[size]; u != "" {
				return u, true
			}
		}
		if img.Image != "" {
			return img.Image, true
		}
	}
	return "", false
}

// --- source 4: Deezer public search ---

func (c *artworkClient) fromDeezer(title, artist, album string, durationSec int) (string, bool) {
	q := url.Values{"q": {artist + " " + title}, "limit": {"5"}}
	var payload struct {
		Data []struct {
			Title    string `json:"title"`
			Duration int    `json:"duration"`
			Artist   struct {
				Name string `json:"name"`
			} `json:"artist"`
			Album struct {
				Title    string `json:"title"`
				CoverXL  string `json:"cover_xl"`
				CoverBig string `json:"cover_big"`
				CoverMed string `json:"cover_medium"`
			} `json:"album"`
		} `json:"data"`
	}
	if !c.getJSON(c.deezerBase+"/search?"+q.Encode(), &payload) {
		return "", false
	}
	cands := make([]artCandidate, 0, len(payload.Data))
	for _, tr := range payload.Data {
		art := tr.Album.CoverXL
		if art == "" {
			art = tr.Album.CoverBig
		}
		if art == "" {
			art = tr.Album.CoverMed
		}
		cands = append(cands, artCandidate{
			artist: tr.Artist.Name, title: tr.Title, album: tr.Album.Title,
			durationSec: tr.Duration, artURL: art,
		})
	}
	if best, ok := pickCandidate(cands, title, artist, album, durationSec); ok {
		return best.artURL, true
	}
	return "", false
}

func (c *artworkClient) lookup(title, artist, album string, durationSec int) artworkResult {
	title, artist = strings.TrimSpace(title), strings.TrimSpace(artist)
	if title == "" || artist == "" {
		return artworkResult{Message: "No track metadata — art lookup needs title + artist."}
	}
	key := artworkKey(title, artist, album)
	c.mu.Lock()
	if hit, ok := c.cache[key]; ok && c.now().Before(hit.expires) {
		c.mu.Unlock()
		return hit.res
	}
	// Space uncached lookups ~3s apart (iTunes ~20/min guidance).
	if since := c.now().Sub(c.last); since < 3*time.Second && !c.last.IsZero() {
		c.mu.Unlock()
		return artworkResult{Message: "Art lookup rate-limited — placeholder for now."}
	}
	c.last = c.now()
	c.mu.Unlock()

	res := artworkResult{Message: "No album art found for this track."}
	chain := []struct {
		name string
		fn   func(string, string, string, int) (string, bool)
	}{
		{"iTunes", c.fromITunes},
		{"MusicBrainz/Cover Art Archive", c.fromMusicBrainz},
		{"Deezer", c.fromDeezer},
	}
	for _, src := range chain {
		if u, ok := src.fn(title, artist, album, durationSec); ok && u != "" {
			res = artworkResult{Found: true, URL: u, Source: src.name}
			break
		}
	}
	ttl := 10 * time.Minute // misses retry on a later play
	if res.Found {
		ttl = 24 * time.Hour
	}
	c.mu.Lock()
	if len(c.cache) > 200 {
		c.cache = map[string]cacheEntry{}
	}
	c.cache[key] = cacheEntry{res: res, expires: c.now().Add(ttl)}
	c.mu.Unlock()
	return res
}

func (s *server) handleArtwork(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	dur, _ := strconv.Atoi(q.Get("duration"))
	res := s.artwork.lookup(q.Get("title"), q.Get("artist"), q.Get("album"), dur)
	writeJSON(w, 200, map[string]any{"ok": true, "artwork": res})
}
