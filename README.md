# curfew

**A bedtime for your autonomous agents.**

You tell your agent *"good night, have fun"* and go to sleep. `curfew` makes sure it's **home safe by morning** — under budget, not crash-looping, nothing broken.

```bash
curfew --for 8h --loop --crash-loop 3 --snapshot --rollback -- codex exec "refactor auth"
```

Wraps *any* long-running or looping command — a coding agent, an overnight loop, a bot fleet — and enforces the guardrails you'd wish you had at 3am. Agent-agnostic. Zero dependencies. Nothing to compile.

---

## Why

Overnight agent runs don't fail because the model is dumb. They fail because **nothing knows when to stop**:

- it crash-loops on the same error 200 times and burns $40
- it drifts off-objective an hour after real progress stopped
- it leaves a broken tree and a 600-message transcript to untangle over coffee

`curfew` is the governor. It doesn't do the work — it makes sure the work *comes home safe*.

> `gnhf` tells your agent **good night, have fun.**
> `curfew` makes sure it's **back before dawn.**

## Install

```bash
npm i -g curfew        # or: npx curfew --help
```

Needs Node ≥ 18. That's it — no build step, no runtime deps.

## Quickstart

```bash
# Overnight coding agent: 8h curfew, halt after 3 crash-loops,
# snapshot git first and auto-rollback the tree if it halts dirty.
curfew --for 8h --loop --crash-loop 3 --snapshot --rollback -- gnhf "port the API to ESM"

# Cap an agent at $5, reading a cost log it writes as it goes.
curfew --budget 5 --cost-file .agent/cost.txt -- codex exec "migrate tests"

# Supervise a bot fleet: 10h curfew, halt if it stalls 20m with no git commit.
curfew --for 10h --loop --stall 20m --log runs.jsonl -- ./launch-fleet.sh
```

Put your defaults in `curfew.json` and just run `curfew -- <cmd>`:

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

## The guardrails

| Flag | What it does |
|------|--------------|
| `--for <8h\|90m>` | Hard curfew. Kills the child and halts at the wall-clock deadline. |
| `--budget <usd>` + `--cost-file` | Halts when cumulative spend (a number your agent writes to a file) hits the cap. |
| `--loop` | Restart after each exit, with exponential backoff on failures. |
| `--crash-loop <n>` | Halt after `n` *fast* consecutive failures (a runaway loop, not honest retries). |
| `--stall <20m>` | Halt if no new git commit lands in the window — i.e. it's spinning, not shipping. |
| `--max-runs <n>` | Stop after `n` iterations. |
| `--snapshot` | Tag the current git HEAD before starting. |
| `--rollback` | On halt, hard-reset the working tree back to that snapshot (dirty changes stashed first). |
| `--log <path>` | Append JSONL run events (`start`/`run_exit`/`halt`/`rollback`) for a clean morning-after audit. |

A guardrail trip exits non-zero, so CI and wrapper scripts notice. A clean finish prints `☀ good morning` and exits 0.

## Two ways to use it

**1. The CLI** (this repo) — external enforcement around *any* command. Works with Claude Code, Codex, Copilot CLI, your own shell loops, a trading-bot fleet — anything with an exit code.

**2. The Claude Code skill** (`skill/curfew/`) — teaches Claude to set *its own* curfew during unattended runs: agree limits up front, keep a runbook instead of thrashing, trip its own crash-loop / no-progress / scope guardrails, and leave a one-screen morning report. Drop it in your skills dir:

```bash
cp -r skill/curfew ~/.claude/skills/curfew
```

Then Claude self-governs whenever you say *"work on this overnight"* — and the CLI backstops everything else.

## How it works

`curfew` spawns your command with inherited stdio and polls a set of guards on an interval (`--poll`, default 5s). When a guard trips it `SIGTERM`s the child (then `SIGKILL` after a grace period), records the reason, optionally rolls back git, and exits. Failure timing drives crash-loop detection: a failure faster than `--crash-window` (default 60s) counts toward the streak; a slow failure resets it, because slow failures are usually real work, not a loop.

No daemon, no config server, no telemetry. ~300 lines of plain Node.

## Roadmap

- [ ] Cost adapters for Claude Code / Codex usage output (auto `--cost-file`)
- [ ] Webhook / desktop notification on halt (`--notify`)
- [ ] `curfew report runs.jsonl` — pretty morning-after summary
- [ ] Per-guard hooks (`--on-crash-loop <cmd>`)

## License

MIT
