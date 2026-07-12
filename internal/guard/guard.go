// Package guard holds the stop conditions the supervisor checks each tick.
// Guards are pure predicates over RunState; the supervisor owns all timing and
// process control, which keeps every guard trivially table-testable.
package guard

import (
	"fmt"
	"time"
)

// RunState is a snapshot the supervisor stamps before evaluating guards.
type RunState struct {
	Now       time.Time
	StartedAt time.Time
	Deadline  time.Time // zero = no deadline

	Runs            int
	ConsecutiveFast int // consecutive failures that exited faster than the crash window

	LastCommitAt time.Time // zero = unknown / not a git repo

	Cost      float64
	CostKnown bool
}

// Guard reports whether the run should stop and why.
type Guard interface {
	Name() string
	Check(RunState) (trip bool, reason string)
}

type Deadline struct{}

func (Deadline) Name() string { return "deadline" }

func (Deadline) Check(s RunState) (bool, string) {
	if s.Deadline.IsZero() || s.Now.Before(s.Deadline) {
		return false, ""
	}
	return true, fmt.Sprintf("curfew reached (ran %s)", s.Now.Sub(s.StartedAt).Round(time.Second))
}

type CrashLoop struct{ Threshold int }

func (CrashLoop) Name() string { return "crash-loop" }

func (g CrashLoop) Check(s RunState) (bool, string) {
	if g.Threshold <= 0 || s.ConsecutiveFast < g.Threshold {
		return false, ""
	}
	return true, fmt.Sprintf("crash-loop: %d fast failures in a row", s.ConsecutiveFast)
}

type Stall struct{ Window time.Duration }

func (Stall) Name() string { return "stall" }

func (g Stall) Check(s RunState) (bool, string) {
	if g.Window <= 0 || s.LastCommitAt.IsZero() {
		return false, ""
	}
	idle := s.Now.Sub(s.LastCommitAt)
	if idle < g.Window {
		return false, ""
	}
	return true, fmt.Sprintf("stalled %s with no commit", idle.Round(time.Second))
}

// Budget fails open: if the cost is unknown (missing/unreadable cost file) it
// never trips, so we don't kill a run over a bookkeeping gap.
type Budget struct{ Cap float64 }

func (Budget) Name() string { return "budget" }

func (g Budget) Check(s RunState) (bool, string) {
	if g.Cap <= 0 || !s.CostKnown || s.Cost < g.Cap {
		return false, ""
	}
	return true, fmt.Sprintf("budget exceeded ($%.2f >= $%.2f)", s.Cost, g.Cap)
}

// FirstTrip returns the reason of the first guard that trips, in order.
func FirstTrip(guards []Guard, s RunState) (string, bool) {
	for _, g := range guards {
		if trip, reason := g.Check(s); trip {
			return reason, true
		}
	}
	return "", false
}
