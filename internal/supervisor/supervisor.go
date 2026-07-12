// Package supervisor runs a command under a set of guards, optionally in a
// restart loop, and persists enough state to resume after its own restart.
package supervisor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/xzwache/curfew/internal/clock"
	"github.com/xzwache/curfew/internal/costs"
	"github.com/xzwache/curfew/internal/gitctl"
	"github.com/xzwache/curfew/internal/guard"
	"github.com/xzwache/curfew/internal/state"
)

type Config struct {
	Command []string

	ForDuration time.Duration
	Loop        bool
	MaxRuns     int
	CrashWindow time.Duration

	PollInterval time.Duration
	GracePeriod  time.Duration

	Snapshot bool
	Rollback bool

	Guards []guard.Guard
	Cost   costs.Reader
	Git    gitctl.Controller
	Store  state.Store
	Clock  clock.Clock
	Log    *slog.Logger
	Out    io.Writer
}

type Result struct {
	Runs       int
	HaltReason string
	Clean      bool // true when the run finished on its own terms, not a tripped guard
}

type Supervisor struct {
	Config
	lastCommitSHA string
	lastCommitAt  time.Time
}

func New(c Config) *Supervisor {
	if c.Clock == nil {
		c.Clock = clock.Real{}
	}
	if c.Out == nil {
		c.Out = os.Stdout
	}
	if c.Log == nil {
		c.Log = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	if c.PollInterval <= 0 {
		c.PollInterval = 5 * time.Second
	}
	if c.GracePeriod <= 0 {
		c.GracePeriod = 5 * time.Second
	}
	if c.CrashWindow <= 0 {
		c.CrashWindow = time.Minute
	}
	// A deadline is only meaningful with ForDuration, and forgetting to wire the
	// guard would silently drop the tool's core promise — so own it here.
	if c.ForDuration > 0 && !hasDeadlineGuard(c.Guards) {
		c.Guards = append(c.Guards, guard.Deadline{})
	}
	return &Supervisor{Config: c}
}

func hasDeadlineGuard(guards []guard.Guard) bool {
	for _, g := range guards {
		if _, ok := g.(guard.Deadline); ok {
			return true
		}
	}
	return false
}

func (s *Supervisor) Run(ctx context.Context) (Result, error) {
	st, resumed, err := s.loadOrInit()
	if err != nil {
		return Result{}, err
	}

	if s.Snapshot && st.SnapshotRef == "" && s.Git != nil && s.Git.IsRepo() {
		ref := "curfew/snapshot-" + st.RunID
		if err := s.Git.Snapshot(ref); err == nil {
			st.SnapshotRef = ref
			s.printf("snapshot tagged %s", ref)
			s.Log.Info("snapshot", "ref", ref)
		}
	}

	s.banner(st, resumed)
	s.Log.Info("start", "command", s.Command, "resumed", resumed)

	haltReason, clean := s.loop(ctx, &st)

	st.Status = state.StatusHalted
	if clean {
		st.Status = state.StatusDone
	}
	st.HaltReason = haltReason
	_ = s.Store.Save(st)

	if clean {
		s.printf("done — %s (%d run(s))", haltReason, st.Runs)
	} else {
		s.printf("halt — %s (%d run(s))", haltReason, st.Runs)
	}
	s.Log.Info("halt", "reason", haltReason, "runs", st.Runs, "clean", clean)

	if !clean && s.Rollback && st.SnapshotRef != "" && s.Git != nil && s.Git.IsRepo() {
		if err := s.Git.Rollback(st.SnapshotRef); err != nil {
			s.printf("rollback failed: %v", err)
		} else {
			s.printf("rolled back to %s", st.SnapshotRef)
			s.Log.Info("rollback", "ref", st.SnapshotRef)
		}
	}

	return Result{Runs: st.Runs, HaltReason: haltReason, Clean: clean}, nil
}

func (s *Supervisor) loop(ctx context.Context, st *state.State) (reason string, clean bool) {
	for {
		if s.MaxRuns > 0 && st.Runs >= s.MaxRuns {
			return fmt.Sprintf("max-runs (%d) reached", s.MaxRuns), true
		}
		if r, trip := guard.FirstTrip(s.Guards, s.observe(st)); trip {
			return r, false
		}

		st.Runs++
		_ = s.Store.Save(*st)
		s.printf("run #%d: %s", st.Runs, strings.Join(s.Command, " "))

		code, killed, dur, startErr := s.runOnce(ctx, st)
		if startErr != nil {
			return fmt.Sprintf("cannot start command: %v", startErr), false
		}
		s.Log.Info("run_exit", "run", st.Runs, "code", code, "ms", dur.Milliseconds())

		if killed != "" {
			return killed, false
		}

		if code == 0 {
			st.ConsecutiveFast = 0
			s.printf("run #%d ok (%s)", st.Runs, dur.Round(time.Millisecond))
			if !s.Loop {
				return "command succeeded", true
			}
		} else {
			if dur < s.CrashWindow {
				st.ConsecutiveFast++
			} else {
				st.ConsecutiveFast = 0
			}
			s.printf("run #%d exit %d (%s)", st.Runs, code, dur.Round(time.Millisecond))
			if r, trip := guard.FirstTrip(s.Guards, s.observe(st)); trip {
				return r, false
			}
			if !s.Loop {
				return fmt.Sprintf("command failed (exit %d)", code), false
			}
			b := backoff(st.ConsecutiveFast)
			s.printf("backing off %s", b)
			s.Clock.Sleep(b)
		}
		_ = s.Store.Save(*st)
	}
}

// runOnce spawns the command and watches it. It returns the exit code on a
// natural exit, or a non-empty killed reason if a guard or cancellation forced
// termination.
func (s *Supervisor) runOnce(ctx context.Context, st *state.State) (code int, killed string, dur time.Duration, startErr error) {
	cmd := exec.Command(s.Command[0], s.Command[1:]...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = os.Stdout, os.Stderr, os.Stdin

	start := s.Clock.Now()
	if err := cmd.Start(); err != nil {
		return 0, "", 0, err
	}
	s.trackCommitStart()

	var exitCode int32
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		atomic.StoreInt32(&exitCode, int32(cmd.ProcessState.ExitCode()))
		close(exited)
	}()

	ticker := time.NewTicker(s.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-exited:
			return int(atomic.LoadInt32(&exitCode)), "", s.Clock.Now().Sub(start), nil

		case <-ctx.Done():
			s.terminate(cmd, exited)
			<-exited
			return int(atomic.LoadInt32(&exitCode)), "interrupted", s.Clock.Now().Sub(start), nil

		case <-ticker.C:
			s.trackCommitTick()
			if r, trip := guard.FirstTrip(s.Guards, s.observe(st)); trip {
				s.printf("%s — terminating run #%d", r, st.Runs)
				s.terminate(cmd, exited)
				<-exited
				return int(atomic.LoadInt32(&exitCode)), r, s.Clock.Now().Sub(start), nil
			}
		}
	}
}

// terminate asks the child to stop with SIGTERM, then escalates to SIGKILL if
// it hasn't exited within the grace period.
func (s *Supervisor) terminate(cmd *exec.Cmd, exited <-chan struct{}) {
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-exited:
	case <-time.After(s.GracePeriod):
		_ = cmd.Process.Kill()
	}
}

func (s *Supervisor) observe(st *state.State) guard.RunState {
	cost, known := 0.0, false
	if s.Cost != nil {
		cost, known = s.Cost.Read()
	}
	return guard.RunState{
		Now:             s.Clock.Now(),
		StartedAt:       st.StartedAt,
		Deadline:        st.Deadline,
		Runs:            st.Runs,
		ConsecutiveFast: st.ConsecutiveFast,
		LastCommitAt:    s.lastCommitAt,
		Cost:            cost,
		CostKnown:       known,
	}
}

func (s *Supervisor) trackCommitStart() {
	s.lastCommitAt = time.Time{}
	if s.Git == nil {
		return
	}
	if sha, ok := s.Git.HeadCommit(); ok {
		s.lastCommitSHA = sha
		s.lastCommitAt = s.Clock.Now()
	}
}

func (s *Supervisor) trackCommitTick() {
	if s.Git == nil || s.lastCommitAt.IsZero() {
		return
	}
	if sha, ok := s.Git.HeadCommit(); ok && sha != s.lastCommitSHA {
		s.lastCommitSHA = sha
		s.lastCommitAt = s.Clock.Now()
	}
}

func (s *Supervisor) loadOrInit() (state.State, bool, error) {
	st, exists, err := s.Store.Load()
	if err != nil {
		return state.State{}, false, err
	}
	if exists && st.Status == state.StatusRunning {
		return st, true, nil
	}
	now := s.Clock.Now()
	st = state.State{
		RunID:     newRunID(),
		StartedAt: now,
		Status:    state.StatusRunning,
	}
	if s.ForDuration > 0 {
		st.Deadline = now.Add(s.ForDuration)
	}
	return st, false, nil
}

func (s *Supervisor) banner(st state.State, resumed bool) {
	if resumed {
		s.printf("curfew resuming (run #%d) — %s", st.Runs, strings.Join(s.Command, " "))
	} else {
		s.printf("curfew watching — %s", strings.Join(s.Command, " "))
	}
	if !st.Deadline.IsZero() {
		s.printf("  deadline in %s", st.Deadline.Sub(s.Clock.Now()).Round(time.Second))
	}
}

func (s *Supervisor) printf(format string, a ...any) {
	fmt.Fprintf(s.Out, format+"\n", a...)
}

// backoff doubles per consecutive fast failure — 1s, 2s, 4s, 8s, 16s — capped at 30s.
func backoff(consecutiveFast int) time.Duration {
	p := consecutiveFast
	if p < 0 {
		p = 0
	}
	if p > 5 {
		p = 5
	}
	d := time.Duration(1<<p) * time.Second
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	return d
}

func newRunID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
