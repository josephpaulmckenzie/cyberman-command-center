// Package clipboard stores local clipboard history.
package clipboard

import (
	"encoding/json"
	"fmt"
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
	cs.entries = append([]Entry{{Text: text, Source: source, At: time.Now().UnixMilli()}}, cs.entries...)
	if len(cs.entries) > MaxClips {
		cs.entries = cs.entries[:MaxClips]
	}
	return cs.saveLocked()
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

func (cs *Store) Clear() error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.entries = nil
	return cs.saveLocked()
}

func (cs *Store) saveLocked() error {
	dir := filepath.Dir(cs.path)
	if err := os.MkdirAll(dir, 0o700); err != nil { return fmt.Errorf("create clipboard directory: %w", err) }
	if err := os.Chmod(dir, 0o700); err != nil { return fmt.Errorf("secure clipboard directory: %w", err) }
	data, err := json.Marshal(cs.entries)
	if err != nil { return fmt.Errorf("encode clipboard history: %w", err) }
	tmp, err := os.CreateTemp(dir, ".clips-*.tmp")
	if err != nil { return fmt.Errorf("create clipboard temp file: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil { _ = tmp.Close(); return fmt.Errorf("secure clipboard temp file: %w", err) }
	if _, err := tmp.Write(data); err != nil { _ = tmp.Close(); return fmt.Errorf("write clipboard history: %w", err) }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return fmt.Errorf("sync clipboard history: %w", err) }
	if err := tmp.Close(); err != nil { return fmt.Errorf("close clipboard history: %w", err) }
	if err := os.Rename(tmpName, cs.path); err != nil { return fmt.Errorf("replace clipboard history: %w", err) }
	if err := os.Chmod(cs.path, 0o600); err != nil { return fmt.Errorf("secure clipboard history: %w", err) }
	return nil
}
