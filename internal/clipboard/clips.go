// Package clipboard stores local clipboard history.
package clipboard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Local clipboard history for clips passing through Command Center.
// (Phone-side history lives in CybermanWatch v1.8; sync is a v1.9 phone-API item.)
type Entry struct {
	Text   string `json:"text"`
	Source string `json:"source"` // mac | phone | command-center
	At     int64  `json:"at"`     // epoch ms
}

type Store struct {
	mu      sync.Mutex
	path    string
	entries []Entry
}

const MaxClips = 50

func Load(path string) *Store {
	cs := &Store{path: path}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &cs.entries)
	}
	return cs
}

func (cs *Store) Add(text, source string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if len([]rune(text)) > 4000 {
		text = string([]rune(text)[:4000])
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if len(cs.entries) > 0 && cs.entries[0].Text == text {
		return // dedupe consecutive
	}
	cs.entries = append([]Entry{{Text: text, Source: source, At: time.Now().UnixMilli()}}, cs.entries...)
	if len(cs.entries) > MaxClips {
		cs.entries = cs.entries[:MaxClips]
	}
	cs.saveLocked()
}

func (cs *Store) List(query string, limit int) []Entry {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(query))
	out := []Entry{}
	for _, e := range cs.entries {
		if q == "" || strings.Contains(strings.ToLower(e.Text), q) {
			out = append(out, e)
		}
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (cs *Store) Clear() {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.entries = nil
	cs.saveLocked()
}

func (cs *Store) saveLocked() {
	_ = os.MkdirAll(filepath.Dir(cs.path), 0o700)
	data, _ := json.Marshal(cs.entries)
	_ = os.WriteFile(cs.path, data, 0o600)
}
