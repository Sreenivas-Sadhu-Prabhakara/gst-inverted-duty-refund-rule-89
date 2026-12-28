package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/gst-inverted-duty-refund-rule-89/internal/refund"
)

// Data is everything the tool keeps: the operator's settings, the claims
// being prepared, and the append-only record of filed claims.
type Data struct {
	Version   int             `json:"version"`
	Settings  refund.Settings `json:"settings"`
	Claims    []refund.Claim  `json:"claims"`
	Record    refund.Record   `json:"record"`
	NextClaim int             `json:"nextClaim"`
}

func newData() *Data {
	return &Data{Version: 1, Settings: refund.DefaultSettings(), Claims: []refund.Claim{}, Record: refund.Record{Events: []refund.Event{}}}
}

// normalise fills what an older or hand-edited file may leave out.
func (d *Data) normalise() {
	if d.Claims == nil {
		d.Claims = []refund.Claim{}
	}
	if d.Record.Events == nil {
		d.Record.Events = []refund.Event{}
	}
	if d.Settings.TimeLimitYears <= 0 || d.Settings.FinalOrderDays <= 0 {
		d.Settings = refund.DefaultSettings()
	}
	for i := range d.Claims {
		if d.Claims[i].Inward == nil {
			d.Claims[i].Inward = []refund.Inward{}
		}
		if d.Claims[i].Outward == nil {
			d.Claims[i].Outward = []refund.Outward{}
		}
	}
}

// Store keeps the data in memory and in one JSON file on disk. Writes go to a
// temporary file beside it that is then renamed over the old one, so a crash
// leaves the previous good file, never half of a new one.
type Store struct {
	mu   sync.RWMutex
	path string
	data *Data
}

// OpenStore loads the data file, or starts empty if there is none. It refuses
// an empty or unreadable file rather than opening it as a new, empty one.
func OpenStore(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: abs, data: newData()}
	raw, err := os.ReadFile(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", abs, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start again", abs)
	}
	loaded := &Data{}
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON (cut off or damaged?): %w. Put your backup copy in its place; the tool will not open it as empty", abs, err)
	}
	// null, {} or another program's JSON parses too: opened as empty, the first save would overwrite it.
	strict := json.NewDecoder(bytes.NewReader(raw))
	strict.DisallowUnknownFields()
	if err := strict.Decode(&Data{}); err != nil || loaded.Version == 0 {
		return nil, fmt.Errorf("the data file %s does not look like this tool's data (no version, or fields it does not know). Check the -data path; the tool will not open it as empty or write over it", abs)
	}
	loaded.normalise()
	s.data = loaded
	return s, nil
}

// Path is where the data file lives.
func (s *Store) Path() string { return s.path }

// Read runs fn under a read lock. fn must not keep or change what it is given.
func (s *Store) Read(fn func(d *Data)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.data)
}

// Write runs fn on a copy, saves the copy, and only then makes it current.
// If fn or the save fails, memory and disk both keep what they had.
func (s *Store) Write(fn func(d *Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.data)
	if err != nil {
		return fmt.Errorf("could not copy the data: %w", err)
	}
	next := newData()
	if err := json.Unmarshal(raw, next); err != nil {
		return fmt.Errorf("could not copy the data: %w", err)
	}
	next.normalise()
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.data = next
	return nil
}

func (s *Store) save(d *Data) error {
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the data: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	name := tmp.Name()
	defer os.Remove(name) // harmless once renamed
	// Supplier GSTINs and the business's tax figures: readable by the owner only.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", name, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", name, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", name, err)
	}
	if err := os.Rename(name, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
