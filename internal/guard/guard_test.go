package guard

import (
	"strings"
	"testing"
	"time"
)

var base = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func TestGuards(t *testing.T) {
	tests := []struct {
		name  string
		guard Guard
		state RunState
		trip  bool
	}{
		{"deadline: before", Deadline{}, RunState{Now: base, Deadline: base.Add(time.Minute)}, false},
		{"deadline: exactly at edge", Deadline{}, RunState{Now: base.Add(time.Minute), StartedAt: base, Deadline: base.Add(time.Minute)}, true},
		{"deadline: past", Deadline{}, RunState{Now: base.Add(2 * time.Minute), StartedAt: base, Deadline: base.Add(time.Minute)}, true},
		{"deadline: unset never trips", Deadline{}, RunState{Now: base}, false},

		{"crash-loop: below threshold", CrashLoop{Threshold: 3}, RunState{ConsecutiveFast: 2}, false},
		{"crash-loop: at threshold", CrashLoop{Threshold: 3}, RunState{ConsecutiveFast: 3}, true},
		{"crash-loop: disabled", CrashLoop{Threshold: 0}, RunState{ConsecutiveFast: 9}, false},

		{"stall: below window", Stall{Window: time.Minute}, RunState{Now: base.Add(30 * time.Second), LastCommitAt: base}, false},
		{"stall: exactly at window", Stall{Window: time.Minute}, RunState{Now: base.Add(time.Minute), LastCommitAt: base}, true},
		{"stall: no commit tracked", Stall{Window: time.Minute}, RunState{Now: base.Add(time.Hour)}, false},
		{"stall: disabled", Stall{Window: 0}, RunState{Now: base.Add(time.Hour), LastCommitAt: base}, false},

		{"budget: under cap", Budget{Cap: 5}, RunState{Cost: 4.99, CostKnown: true}, false},
		{"budget: at cap", Budget{Cap: 5}, RunState{Cost: 5, CostKnown: true}, true},
		{"budget: over cap", Budget{Cap: 5}, RunState{Cost: 7, CostKnown: true}, true},
		{"budget: unknown cost fails open", Budget{Cap: 5}, RunState{Cost: 99, CostKnown: false}, false},
		{"budget: disabled", Budget{Cap: 0}, RunState{Cost: 99, CostKnown: true}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			trip, reason := tt.guard.Check(tt.state)
			if trip != tt.trip {
				t.Fatalf("Check() trip = %v, want %v", trip, tt.trip)
			}
			if trip && reason == "" {
				t.Fatal("tripped guard returned an empty reason")
			}
		})
	}
}

func TestFirstTrip(t *testing.T) {
	guards := []Guard{Deadline{}, Budget{Cap: 5}}
	s := RunState{Now: base, Deadline: base.Add(-time.Second), StartedAt: base, Cost: 9, CostKnown: true}
	reason, trip := FirstTrip(guards, s)
	if !trip {
		t.Fatal("expected a trip")
	}
	if want := "curfew reached"; !strings.Contains(reason, want) {
		t.Fatalf("reason = %q, want it to mention %q (deadline is first in order)", reason, want)
	}
}
