package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// fileConfig mirrors the run flags; every field is optional so a partial file
// only overrides what it sets. Explicit flags always win over the file.
type fileConfig struct {
	For         *string  `json:"for"`
	Budget      *float64 `json:"budget"`
	CostFile    *string  `json:"costFile"`
	Loop        *bool    `json:"loop"`
	MaxRuns     *int     `json:"maxRuns"`
	CrashLoop   *int     `json:"crashLoop"`
	CrashWindow *string  `json:"crashWindow"`
	Stall       *string  `json:"stall"`
	Snapshot    *bool    `json:"snapshot"`
	Rollback    *bool    `json:"rollback"`
	Log         *string  `json:"log"`
	State       *string  `json:"state"`
	Poll        *string  `json:"poll"`
	Grace       *string  `json:"grace"`
}

func loadFileConfig(path string) (*fileConfig, error) {
	if path == "" {
		if _, err := os.Stat("curfew.json"); err == nil {
			path = "curfew.json"
		} else {
			return nil, nil
		}
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("config %q not found", path)
	}
	if err != nil {
		return nil, err
	}
	var fc fileConfig
	if err := json.Unmarshal(raw, &fc); err != nil {
		return nil, fmt.Errorf("config %q: %w", path, err)
	}
	return &fc, nil
}

// merge applies file values only for flags the user did not set on the command line.
func merge(cmd *cobra.Command, f *flags, fc *fileConfig) {
	if fc == nil {
		return
	}
	set := func(name string, apply func()) {
		if !cmd.Flags().Changed(name) {
			apply()
		}
	}
	if fc.For != nil {
		set("for", func() { f.forDur = *fc.For })
	}
	if fc.Budget != nil {
		set("budget", func() { f.budget = *fc.Budget })
	}
	if fc.CostFile != nil {
		set("cost-file", func() { f.costFile = *fc.CostFile })
	}
	if fc.Loop != nil {
		set("loop", func() { f.loop = *fc.Loop })
	}
	if fc.MaxRuns != nil {
		set("max-runs", func() { f.maxRuns = *fc.MaxRuns })
	}
	if fc.CrashLoop != nil {
		set("crash-loop", func() { f.crashLoop = *fc.CrashLoop })
	}
	if fc.CrashWindow != nil {
		set("crash-window", func() { f.crashWindow = *fc.CrashWindow })
	}
	if fc.Stall != nil {
		set("stall", func() { f.stall = *fc.Stall })
	}
	if fc.Snapshot != nil {
		set("snapshot", func() { f.snapshot = *fc.Snapshot })
	}
	if fc.Rollback != nil {
		set("rollback", func() { f.rollback = *fc.Rollback })
	}
	if fc.Log != nil {
		set("log", func() { f.logPath = *fc.Log })
	}
	if fc.State != nil {
		set("state", func() { f.statePath = *fc.State })
	}
	if fc.Poll != nil {
		set("poll", func() { f.poll = *fc.Poll })
	}
	if fc.Grace != nil {
		set("grace", func() { f.grace = *fc.Grace })
	}
}

func durString(f *flags, name string) string {
	switch name {
	case "for":
		return f.forDur
	case "crash-window":
		return f.crashWindow
	case "poll":
		return f.poll
	case "grace":
		return f.grace
	}
	return ""
}

// parseDuration accepts Go durations (8h, 90m, 1h30m), a bare number as
// seconds, and a leading day component (2d, 1d6h) that time.ParseDuration lacks.
func parseDuration(s string) (time.Duration, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return 0, fmt.Errorf("empty duration")
	}
	var total time.Duration
	if i := strings.IndexByte(s, 'd'); i >= 0 {
		days, err := strconv.Atoi(s[:i])
		if err != nil {
			return 0, fmt.Errorf("bad duration %q", s)
		}
		total += time.Duration(days) * 24 * time.Hour
		s = s[i+1:]
	}
	if s == "" {
		return total, nil
	}
	if n, err := strconv.Atoi(s); err == nil {
		return total + time.Duration(n)*time.Second, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("bad duration %q", s)
	}
	return total + d, nil
}
