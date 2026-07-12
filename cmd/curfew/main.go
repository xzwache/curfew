// Command curfew supervises a long-running or looping command under guardrails:
// a wall-clock deadline, a spend cap, crash-loop and stall detection, plus an
// optional git snapshot it can roll back to on halt.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/xzwache/curfew/internal/costs"
	"github.com/xzwache/curfew/internal/gitctl"
	"github.com/xzwache/curfew/internal/guard"
	"github.com/xzwache/curfew/internal/state"
	"github.com/xzwache/curfew/internal/supervisor"
)

var version = "dev"

func main() {
	if err := rootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "curfew:", err)
		os.Exit(2)
	}
}

func rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:          "curfew",
		Short:        "Supervise autonomous agents under guardrails",
		Version:      version,
		SilenceUsage: true,
	}
	root.AddCommand(runCmd())
	return root
}

type flags struct {
	forDur      string
	budget      float64
	costFile    string
	loop        bool
	maxRuns     int
	crashLoop   int
	crashWindow string
	stall       string
	snapshot    bool
	rollback    bool
	logPath     string
	statePath   string
	poll        string
	grace       string
	configPath  string
}

func runCmd() *cobra.Command {
	var f flags
	cmd := &cobra.Command{
		Use:   "run [flags] -- command [args...]",
		Short: "Run a command under curfew",
		Example: "  curfew run --for 8h --loop --crash-loop 3 --snapshot --rollback -- codex exec \"refactor\"\n" +
			"  curfew run --budget 5 --cost-file .agent/cost.txt -- claude -p \"migrate tests\"",
		RunE: func(cmd *cobra.Command, args []string) error {
			command := commandAfterDash(cmd, args)
			if len(command) == 0 {
				return fmt.Errorf("no command; put it after `--` (see `curfew run --help`)")
			}
			cfg, err := buildConfig(cmd, &f, command)
			if err != nil {
				return err
			}
			return execute(cfg)
		},
	}

	fs := cmd.Flags()
	fs.StringVar(&f.forDur, "for", "", "wall-clock deadline, e.g. 8h or 90m")
	fs.Float64Var(&f.budget, "budget", 0, "halt when cost reaches this (needs --cost-file)")
	fs.StringVar(&f.costFile, "cost-file", "", "file holding cumulative spend (bare number or {\"cost\":n})")
	fs.BoolVar(&f.loop, "loop", false, "restart the command after each exit")
	fs.IntVar(&f.maxRuns, "max-runs", 0, "stop after this many runs")
	fs.IntVar(&f.crashLoop, "crash-loop", 0, "halt after this many consecutive fast failures")
	fs.StringVar(&f.crashWindow, "crash-window", "60s", "a failure faster than this counts toward the crash loop")
	fs.StringVar(&f.stall, "stall", "", "halt if no new git commit within this window")
	fs.BoolVar(&f.snapshot, "snapshot", false, "tag the current git HEAD before running")
	fs.BoolVar(&f.rollback, "rollback", false, "on halt, reset the working tree to the snapshot")
	fs.StringVar(&f.logPath, "log", "", "append JSONL run events to this file")
	fs.StringVar(&f.statePath, "state", ".curfew/state.json", "path for resumable supervision state")
	fs.StringVar(&f.poll, "poll", "5s", "guard poll interval")
	fs.StringVar(&f.grace, "grace", "5s", "SIGTERM-to-SIGKILL grace period")
	fs.StringVar(&f.configPath, "config", "", "load defaults from a JSON file (flags override)")
	return cmd
}

// commandAfterDash returns the args that followed `--`.
func commandAfterDash(cmd *cobra.Command, args []string) []string {
	if n := cmd.ArgsLenAtDash(); n >= 0 {
		return args[n:]
	}
	return nil
}

func execute(cfg supervisor.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	res, err := supervisor.New(cfg).Run(ctx)
	if err != nil {
		return err
	}
	if !res.Clean {
		os.Exit(1)
	}
	return nil
}

func buildConfig(cmd *cobra.Command, f *flags, command []string) (supervisor.Config, error) {
	fc, err := loadFileConfig(f.configPath)
	if err != nil {
		return supervisor.Config{}, err
	}
	merge(cmd, f, fc)

	cfg := supervisor.Config{
		Command:  command,
		Loop:     f.loop,
		MaxRuns:  f.maxRuns,
		Snapshot: f.snapshot,
		Rollback: f.rollback,
		Cost:     costReader(f.costFile),
		Git:      gitctl.Git{},
		Store:    state.FileStore{Path: f.statePath},
	}

	for name, dst := range map[string]*time.Duration{
		"for": &cfg.ForDuration, "crash-window": &cfg.CrashWindow,
		"poll": &cfg.PollInterval, "grace": &cfg.GracePeriod,
	} {
		raw := durString(f, name)
		if raw == "" {
			continue
		}
		d, err := parseDuration(raw)
		if err != nil {
			return supervisor.Config{}, fmt.Errorf("--%s: %w", name, err)
		}
		*dst = d
	}

	cfg.Guards = buildGuards(f)

	if f.budget > 0 && f.costFile == "" {
		fmt.Fprintln(os.Stderr, "curfew: --budget set without --cost-file; budget will not be enforced")
	}

	logger, err := openLogger(f.logPath)
	if err != nil {
		return supervisor.Config{}, err
	}
	cfg.Log = logger

	return cfg, nil
}

// buildGuards assembles the opt-in guards; the deadline guard is wired by the
// supervisor itself whenever a --for duration is set.
func buildGuards(f *flags) []guard.Guard {
	var guards []guard.Guard
	if f.budget > 0 {
		guards = append(guards, guard.Budget{Cap: f.budget})
	}
	if f.crashLoop > 0 {
		guards = append(guards, guard.CrashLoop{Threshold: f.crashLoop})
	}
	if f.stall != "" {
		if d, err := parseDuration(f.stall); err == nil {
			guards = append(guards, guard.Stall{Window: d})
		}
	}
	return guards
}

func costReader(path string) costs.Reader {
	if path == "" {
		return nil
	}
	return costs.FileReader{Path: path}
}

func openLogger(path string) (*slog.Logger, error) {
	if path == "" {
		return nil, nil
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return slog.New(slog.NewJSONHandler(file, nil)), nil
}
