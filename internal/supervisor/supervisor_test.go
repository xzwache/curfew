package supervisor

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xzwache/curfew/internal/clock"
	"github.com/xzwache/curfew/internal/state"
)

type noGit struct{}

func (noGit) IsRepo() bool               { return false }
func (noGit) HeadCommit() (string, bool) { return "", false }
func (noGit) Snapshot(string) error      { return nil }
func (noGit) Rollback(string) error      { return nil }

func newStore(t *testing.T) state.FileStore {
	return state.FileStore{Path: filepath.Join(t.TempDir(), "state.json")}
}

func TestBackoff(t *testing.T) {
	cases := map[int]time.Duration{
		0: time.Second, 1: 2 * time.Second, 2: 4 * time.Second,
		3: 8 * time.Second, 4: 16 * time.Second, 5: 30 * time.Second, 9: 30 * time.Second,
	}
	for n, want := range cases {
		if got := backoff(n); got != want {
			t.Errorf("backoff(%d) = %s, want %s", n, got, want)
		}
	}
}

// Driven by a fake clock, the backoff between failed runs is deterministic:
// three fast failures under a max-runs cap sleep 2s + 4s + 8s before halting.
func TestBackoffTimingWithFakeClock(t *testing.T) {
	fake := clock.NewFake(time.Unix(0, 0).UTC())
	cfg := Config{
		Command:      []string{"false"},
		Loop:         true,
		MaxRuns:      3,
		CrashWindow:  time.Minute, // instant fake-clock runs count as fast
		PollInterval: 10 * time.Millisecond,
		Store:        newStore(t),
		Git:          noGit{},
		Clock:        fake,
		Out:          io.Discard,
	}
	res, err := New(cfg).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Runs != 3 || !res.Clean {
		t.Fatalf("got (runs=%d, clean=%v), want (3, true)", res.Runs, res.Clean)
	}
	if slept := fake.Now().Sub(time.Unix(0, 0).UTC()); slept != 14*time.Second {
		t.Fatalf("total backoff = %s, want 14s (2s+4s+8s)", slept)
	}
}

func TestSingleRunOutcomes(t *testing.T) {
	tests := []struct {
		name    string
		command []string
		clean   bool
		reason  string
	}{
		{"success", []string{"true"}, true, "command succeeded"},
		{"failure without loop", []string{"false"}, false, "command failed (exit 1)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{Command: tt.command, Store: newStore(t), Git: noGit{}, Out: io.Discard, PollInterval: 10 * time.Millisecond}
			res, err := New(cfg).Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if res.Clean != tt.clean || res.HaltReason != tt.reason {
				t.Fatalf("got (clean=%v, %q), want (clean=%v, %q)", res.Clean, res.HaltReason, tt.clean, tt.reason)
			}
		})
	}
}

// The money test: curfew persisted two runs, then died. A fresh supervisor
// pointed at the same state file must resume the count, not start over.
func TestResumesFromPersistedState(t *testing.T) {
	store := newStore(t)
	if err := store.Save(state.State{
		RunID: "seed", StartedAt: time.Now(), Runs: 2, Status: state.StatusRunning,
	}); err != nil {
		t.Fatal(err)
	}

	cfg := Config{Command: []string{"true"}, Store: store, Git: noGit{}, Out: io.Discard, PollInterval: 10 * time.Millisecond}
	res, err := New(cfg).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Runs != 3 {
		t.Fatalf("resumed run count = %d, want 3 (2 persisted + 1 new)", res.Runs)
	}

	final, _, _ := store.Load()
	if final.Status != state.StatusDone {
		t.Fatalf("final status = %q, want done", final.Status)
	}
}

// A guard that trips mid-run must terminate a still-running child.
func TestGuardTerminatesRunningChild(t *testing.T) {
	cfg := Config{
		Command:      []string{"sleep", "30"},
		ForDuration:  80 * time.Millisecond,
		PollInterval: 20 * time.Millisecond,
		GracePeriod:  time.Second,
		Store:        newStore(t),
		Git:          noGit{},
		Out:          io.Discard,
	}
	start := time.Now()
	res, err := New(cfg).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("took %s; the child was not terminated promptly", elapsed)
	}
	if res.Clean || !strings.Contains(res.HaltReason, "curfew reached") {
		t.Fatalf("got (clean=%v, %q), want a deadline halt", res.Clean, res.HaltReason)
	}
}

// A child that ignores SIGTERM must still be stopped via SIGKILL after grace.
func TestEscalatesToSIGKILL(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "sigterm-seen")
	// Trap TERM (write a marker, keep running), so only SIGKILL can end it.
	script := fmt.Sprintf("trap 'echo x >> %s' TERM; while true; do sleep 0.05; done", marker)

	cfg := Config{
		Command:      []string{"sh", "-c", script},
		ForDuration:  50 * time.Millisecond,
		PollInterval: 20 * time.Millisecond,
		GracePeriod:  150 * time.Millisecond,
		Store:        newStore(t),
		Git:          noGit{},
		Out:          io.Discard,
	}
	start := time.Now()
	if _, err := New(cfg).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("took %s; SIGKILL escalation did not fire", elapsed)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("SIGTERM was never delivered before escalation: %v", err)
	}
}
