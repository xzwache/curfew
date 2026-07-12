# curfew

**A bedtime for your autonomous agents.**

You tell your agent *"good night, have fun"* and go to sleep. `curfew` makes sure it's **home safe by morning** — under budget, not crash-looping, nothing broken.

```bash
curfew run --for 8h --loop --crash-loop 3 --snapshot --rollback -- codex exec "refactor auth"
```

It wraps *any* long-running or looping command — a coding agent, an overnight loop, a bot fleet — and enforces the guardrails you'd wish you had at 3am. A single static Go binary, no runtime dependencies.

## Why

Overnight agent runs don't fail because the model is dumb. They fail because **nothing knows when to stop**: the agent crash-loops on one error and burns $40, drifts off-objective long after progress stalled, and leaves a broken tree to untangle over coffee. `curfew` is the governor — it doesn't do the work, it makes sure the work comes home safe.

## Install

```bash
go install github.com/xzwache/curfew/cmd/curfew@latest
```

Requires Go 1.25+. Prebuilt binaries and `brew install` are on the roadmap.

## Guardrails

| Flag | Behavior |
|------|----------|
| `--for 8h` | Hard curfew — terminates the child and halts at the wall-clock deadline. |
| `--budget 5` + `--cost-file <path>` | Halts when cumulative spend (a number your agent writes to a file) hits the cap. |
| `--loop` | Restart after each exit, with exponential backoff on failures. |
| `--crash-loop 3` | Halt after N *fast* consecutive failures — a runaway loop, not honest retries. |
| `--stall 20m` | Halt if no new git commit lands in the window — spinning, not shipping. |
| `--max-runs 50` | Stop after N iterations. |
| `--snapshot` | Tag the current git HEAD before running. |
| `--rollback` | On halt, reset the working tree to that snapshot (dirty changes are stashed first). |
| `--log runs.jsonl` | Append JSONL run events (`start` / `run_exit` / `halt` / `rollback`). |

A tripped guardrail exits non-zero so CI and wrapper scripts notice; a clean finish exits 0.

## Crash-recovery

`curfew` persists supervision state atomically to `.curfew/state.json`. If curfew itself is killed mid-run — machine reboots, terminal closes — restarting the same command **resumes the run count, deadline, and snapshot** instead of starting over. Point it at a different `--state` file to supervise several runs independently.

## Configuration

Flags can come from a JSON file; explicit flags override it. Pass `--config path.json`, or drop a `curfew.json` in the working directory:

```json
{
  "for": "8h",
  "loop": true,
  "crashLoop": 3,
  "stall": "20m",
  "budget": 10,
  "costFile": ".agent/cost.txt",
  "snapshot": true,
  "rollback": true,
  "log": "runs.jsonl"
}
```

## How it works

`curfew` spawns the command with inherited stdio and polls its guards on an interval (`--poll`, default 5s). When a guard trips it sends `SIGTERM`, then escalates to `SIGKILL` after a grace period (`--grace`). Failure timing drives crash-loop detection: a failure faster than `--crash-window` (default 60s) counts toward the streak; a slow failure resets it, because slow failures are usually real work, not a loop. Budget reads fail open — an unreadable cost file never kills a run.

## License

MIT
