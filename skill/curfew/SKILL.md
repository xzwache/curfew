---
name: curfew
description: Self-impose a bedtime on long autonomous runs. Use when the user asks you to work unattended, run "overnight", "for a while", "until it's done", or in a loop — anything where you'll iterate many times without a human watching. Sets a spend/iteration/time budget up front and stops cleanly at the limit instead of grinding forever.
---

# curfew — know when to stop

When you're told to work unattended ("go work on this overnight", "keep iterating until it passes", "have fun"), the failure mode is not *bad work* — it's **not knowing when to quit**: crash-looping on the same error, burning budget re-deriving context, or drifting off-objective long after real progress stopped. This skill makes you set your own curfew before you start, and honor it.

## 1. Agree the curfew before the first iteration

Establish limits explicitly. If the user gave them, echo them back. If not, propose defaults and proceed (don't block on a reply for an unattended run):

- **Iteration cap** — max focused changes (default: 20)
- **Time budget** — wall-clock (default: whatever the user implied, else 2h)
- **Stop conditions** — the objective is met, OR the same failure repeats 3× in a row, OR you make no measurable progress for 3 iterations
- **Blast radius** — files/dirs you may touch; everything else is off-limits

Write these to `.curfew/plan.md` so a resumed session inherits them.

## 2. Keep a runbook, not a memory

Before each iteration, read `.curfew/notes.md`. After each iteration, append 3 lines:

```
## iter N — <one-line goal>
did: <what changed>  ·  result: <pass/fail + signal>  ·  next: <smallest next step>
```

This is your context between iterations — cheaper and more reliable than re-reading the whole tree every time. Commit on each green iteration so every step is reviewable and revertible.

## 3. Trip your own guardrails

Halt and write a summary the moment ANY fires — do not push past them:

- **Crash-loop**: same command fails ~3× with the same error → stop and report the blocker. Do not keep retrying variations of a broken approach.
- **No-progress**: 3 iterations with no test/metric/objective movement → stop. Thrash ≠ progress.
- **Budget**: iteration or time cap reached → stop at a clean, committed state.
- **Scope breach**: the fix wants a file outside the agreed blast radius → stop and ask.
- **Destructive/irreversible**: force-push, history rewrite, prod/external side effects, mass deletes → stop and ask, even mid-run.

## 4. Leave a clean morning

On halt (any reason), write `.curfew/report.md`:

- **Reason** you stopped (objective met / cap hit / blocked)
- **What shipped** — commits, with one line each
- **What's left** — the smallest next step to resume
- **Blockers** — anything that needs a human

The goal: the user wakes to a clean branch of small reviewed commits and a one-screen report — not a 400-message transcript and a broken tree.

## Pairs with the CLI

For non-Claude loops (Codex, shell fleets, your own scripts), the `curfew` CLI enforces the same limits from the outside:

```
curfew run --for 8h --loop --crash-loop 3 --snapshot --rollback -- <your agent command>
```

Same idea, external enforcement: hard deadline, crash-loop halt, git snapshot + auto-rollback.
