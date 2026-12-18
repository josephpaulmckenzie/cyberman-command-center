package app

import (
	"net/http"

	"cyberman-command-center/internal/music"
	"strconv"
	"strings"
)

func (s *server) handleLyrics(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	title := strings.TrimSpace(q.Get("title"))
	artist := strings.TrimSpace(q.Get("artist"))
	if title == "" || artist == "" {
		writeJSON(w, 200, map[string]any{"ok": true, "lyrics": music.LyricsResult{
			Found: false, Message: "No track playing — nothing to look up."}})
		return
	}
	durationSec, _ := strconv.ParseFloat(q.Get("duration"), 64)
	if s.lyrics == nil {
		s.lyrics = music.NewLyricsClient()
	}
	res := s.lyrics.Fetch(title, artist, strings.TrimSpace(q.Get("album")), durationSec)
	writeJSON(w, 200, map[string]any{"ok": true, "lyrics": res})
}

func (s *server) handleArtwork(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	dur, _ := strconv.Atoi(q.Get("duration"))
	res := s.artwork.Lookup(q.Get("title"), q.Get("artist"), q.Get("album"), dur)
	writeJSON(w, 200, map[string]any{"ok": true, "artwork": res})
}
