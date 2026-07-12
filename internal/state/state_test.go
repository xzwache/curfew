package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadMissing(t *testing.T) {
	s := FileStore{Path: filepath.Join(t.TempDir(), "state.json")}
	_, exists, err := s.Load()
	if err != nil {
		t.Fatalf("Load on missing file: %v", err)
	}
	if exists {
		t.Fatal("reported a missing file as existing")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := FileStore{Path: filepath.Join(dir, "nested", "state.json")} // also exercises MkdirAll

	want := State{
		RunID:           "abc123",
		StartedAt:       time.Now().Truncate(time.Second),
		Runs:            4,
		ConsecutiveFast: 2,
		SnapshotRef:     "curfew/snapshot-abc123",
		Status:          StatusRunning,
	}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, exists, err := s.Load()
	if err != nil || !exists {
		t.Fatalf("Load after Save: exists=%v err=%v", exists, err)
	}
	if got.Runs != want.Runs || got.ConsecutiveFast != want.ConsecutiveFast ||
		got.RunID != want.RunID || got.SnapshotRef != want.SnapshotRef || got.Status != want.Status {
		t.Fatalf("round trip mismatch:\n got  %+v\n want %+v", got, want)
	}
}

// A repeated Save must overwrite atomically and never leave a temp file behind,
// so a reader always sees a complete state document.
func TestSaveIsAtomicAndLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	s := FileStore{Path: filepath.Join(dir, "state.json")}

	for i := 0; i < 20; i++ {
		if err := s.Save(State{RunID: "r", Runs: i, Status: StatusRunning}); err != nil {
			t.Fatal(err)
		}
		got, _, err := s.Load()
		if err != nil {
			t.Fatalf("Load saw a corrupt/partial file at iteration %d: %v", i, err)
		}
		if got.Runs != i {
			t.Fatalf("Runs = %d, want %d", got.Runs, i)
		}
	}

	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".curfew-state-") {
			t.Fatalf("leftover temp file: %s", e.Name())
		}
	}
}
