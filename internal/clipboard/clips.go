// Package clipboard stores local clipboard history.
package clipboard

import (
	"bytes"
	"cyberman-command-center/internal/securefile"
	"encoding/json"
	"fmt"
	"io"
	"os"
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

// Load secures an existing history file (0600, parent 0700) before
// reading it and fails safely if it cannot. A missing file starts
// empty. Malformed/trailing JSON is an error, not silent data loss.
func Load(path string) (*Store, error) {
	if err := securefile.SecureExisting(path); err != nil {
		return nil, fmt.Errorf("secure clipboard history: %w", err)
	}
	cs := &Store{path: path}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cs, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return cs, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&cs.entries); err != nil {
		return nil, fmt.Errorf("decode clipboard history: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("decode clipboard history: trailing data")
	}
	if len(cs.entries) > MaxClips {
		cs.entries = cs.entries[:MaxClips]
	}
	return cs, nil
}

// Add is transactional: the candidate history is persisted first
// and memory is swapped only after the write succeeds, so a failed
// write never leaves memory ahead of disk.
func (cs *Store) Add(text, source string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if len([]rune(text)) > 4000 {
		text = string([]rune(text)[:4000])
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if len(cs.entries) > 0 && cs.entries[0].Text == text {
		return nil // dedupe consecutive
	}
	candidate := make([]Entry, 0, len(cs.entries)+1)
	candidate = append(candidate, Entry{Text: text, Source: source, At: time.Now().UnixMilli()})
	candidate = append(candidate, cs.entries...)
	if len(candidate) > MaxClips {
		candidate = candidate[:MaxClips]
	}
	if err := cs.saveEntries(candidate); err != nil {
		return err
	}
	cs.entries = candidate
	return nil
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

// Clear is transactional like Add: disk first, then memory.
func (cs *Store) Clear() error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	candidate := []Entry{}
	if err := cs.saveEntries(candidate); err != nil {
		return err
	}
	cs.entries = candidate
	return nil
}

func (cs *Store) saveEntries(entries []Entry) error {
	if entries == nil {
		entries = []Entry{}
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("encode clipboard history: %w", err)
	}
	if err := securefile.AtomicWrite(cs.path, data); err != nil {
		return fmt.Errorf("save clipboard history: %w", err)
	}
	return nil
}
