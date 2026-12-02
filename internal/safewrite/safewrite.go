// Package safewrite is the only way Glass Forge writes a file that does not
// belong to it (RTTClient.ini, Falcon BMS User.cfg, a key file…). Every
// write keeps a dated copy of the file as it was and a journal line, so that
// one click puts back a single file (Restore) or everything Glass Forge ever
// changed (UndoAll), as it was before Glass Forge touched it.
//
// Folder: <data>\backups\ — journal.json and the copies.
package safewrite

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Entry is one write.
type Entry struct {
	ID       string    `json:"id"`
	Time     time.Time `json:"time"`
	Target   string    `json:"target"`
	Backup   string    `json:"backup,omitempty"` // "" when the file did not exist
	Existed  bool      `json:"existed"`
	Reason   string    `json:"reason"`
	Restored bool      `json:"restored,omitempty"`
}

// Journal is the backup folder.
type Journal struct {
	mu      sync.Mutex
	dir     string
	entries []Entry
}

// Open loads the journal of dir.
func Open(dir string) (*Journal, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	j := &Journal{dir: dir}
	if b, err := os.ReadFile(j.path()); err == nil {
		if err := json.Unmarshal(b, &j.entries); err != nil {
			return nil, fmt.Errorf("backup journal: %w", err)
		}
	}
	return j, nil
}

func (j *Journal) path() string { return filepath.Join(j.dir, "journal.json") }

func (j *Journal) saveLocked() error {
	b, _ := json.MarshalIndent(j.entries, "", "  ")
	tmp := j.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, j.path())
}

var seq atomic.Uint32

// Write replaces target by data, after a copy of the current file. reason
// is shown to the user ("RTT layout from the screen editor").
func (j *Journal) Write(target string, data []byte, reason string) (Entry, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	target = filepath.Clean(target)
	e := Entry{ID: fmt.Sprintf("%s-%03d", time.Now().Format("20060102-150405"), seq.Add(1)%1000), Time: time.Now(), Target: target, Reason: reason}
	old, err := os.ReadFile(target)
	switch {
	case err == nil:
		e.Existed = true
		e.Backup = filepath.Join(j.dir, e.ID+"-"+filepath.Base(target))
		if err := os.WriteFile(e.Backup, old, 0o644); err != nil {
			return e, fmt.Errorf("backup of %s: %w", target, err)
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return e, err
	}
	if err := writeAtomic(target, data); err != nil {
		return e, err
	}
	j.entries = append(j.entries, e)
	log.Printf("safewrite: %s written (%s), copy %s", target, reason, e.Backup)
	return e, j.saveLocked()
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".glassforge-tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// Entries lists the writes, newest first.
func (j *Journal) Entries() []Entry {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]Entry, len(j.entries))
	for i, e := range j.entries {
		out[len(out)-1-i] = e
	}
	return out
}

// Restore puts the target of entry id back as it was before that write
// (and marks that write and the later ones on the same file as restored).
func (j *Journal) Restore(id string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	idx := -1
	for i, e := range j.entries {
		if e.ID == id {
			idx = i
		}
	}
	if idx < 0 {
		return fmt.Errorf("no write %s", id)
	}
	e := j.entries[idx]
	if err := j.putBackLocked(e); err != nil {
		return err
	}
	for i := idx; i < len(j.entries); i++ {
		if strings.EqualFold(j.entries[i].Target, e.Target) {
			j.entries[i].Restored = true
		}
	}
	return j.saveLocked()
}

func (j *Journal) putBackLocked(e Entry) error {
	if !e.Existed {
		if err := os.Remove(e.Target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		log.Printf("safewrite: %s removed (did not exist before Glass Forge)", e.Target)
		return nil
	}
	b, err := os.ReadFile(e.Backup)
	if err != nil {
		return fmt.Errorf("copy of %s: %w", e.Target, err)
	}
	if err := writeAtomic(e.Target, b); err != nil {
		return err
	}
	log.Printf("safewrite: %s restored from %s", e.Target, e.Backup)
	return nil
}

// UndoAll puts every file Glass Forge changed back as it was before the
// first change still active. It returns the files restored.
func (j *Journal) UndoAll() ([]string, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	first := map[string]int{}
	var order []string
	for i, e := range j.entries {
		k := strings.ToLower(e.Target)
		if e.Restored {
			continue
		}
		if _, ok := first[k]; !ok {
			first[k] = i
			order = append(order, k)
		}
	}
	var done []string
	var errs []error
	for _, k := range order {
		e := j.entries[first[k]]
		if err := j.putBackLocked(e); err != nil {
			errs = append(errs, err)
			continue
		}
		done = append(done, e.Target)
		for i := range j.entries {
			if strings.EqualFold(j.entries[i].Target, e.Target) {
				j.entries[i].Restored = true
			}
		}
	}
	if err := j.saveLocked(); err != nil {
		errs = append(errs, err)
	}
	return done, errors.Join(errs...)
}
