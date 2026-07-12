// Package state persists supervision progress so a curfew process that is
// killed mid-run can be restarted and resume from where it left off.
package state

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

type Status string

const (
	StatusRunning Status = "running"
	StatusHalted  Status = "halted"
	StatusDone    Status = "done"
)

type State struct {
	RunID           string    `json:"run_id"`
	StartedAt       time.Time `json:"started_at"`
	Deadline        time.Time `json:"deadline,omitempty"`
	Runs            int       `json:"runs"`
	ConsecutiveFast int       `json:"consecutive_fast"`
	SnapshotRef     string    `json:"snapshot_ref,omitempty"`
	Status          Status    `json:"status"`
	HaltReason      string    `json:"halt_reason,omitempty"`
}

type Store interface {
	Load() (State, bool, error)
	Save(State) error
}

type FileStore struct{ Path string }

func (s FileStore) Load() (State, bool, error) {
	raw, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, err
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return State{}, false, err
	}
	return st, true, nil
}

// Save writes to a temp file in the same directory and renames it over the
// target. rename(2) is atomic, so a crash mid-write leaves either the old file
// or the new one intact — never a truncated one.
func (s FileStore) Save(st State) error {
	if dir := filepath.Dir(s.Path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.Path), ".curfew-state-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.Path)
}
