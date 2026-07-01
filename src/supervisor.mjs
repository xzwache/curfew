// @ts-check
// The supervisor: run a command (optionally in a restart loop) under guardrails.

import { spawn } from 'node:child_process'
import { appendFileSync, readFileSync } from 'node:fs'
import { fmtDuration, git, isGitRepo, headSha, color as c } from './util.mjs'

/**
 * @typedef {Object} Options
 * @property {string[]} command      command + args to run
 * @property {number}   [deadline]   wall-clock budget in ms (kill + halt when hit)
 * @property {boolean}  [loop]       restart the command after each exit
 * @property {number}   [maxRuns]    stop after this many runs
 * @property {number}   [crashLoop]  halt after this many fast consecutive failures
 * @property {number}   [crashWindow] ms; a failure faster than this counts toward crash-loop
 * @property {number}   [stall]      ms; halt if no new git commit within this window
 * @property {number}   [budget]     USD cost cap
 * @property {string}   [costFile]   file whose contents are the cumulative USD spend
 * @property {boolean}  [snapshot]   tag current git state before running
 * @property {'rollback'|'keep'} [onHalt] what to do with git state when halting
 * @property {string}   [log]        append JSONL run events here
 * @property {number}   [poll]       ms between guard polls (default 5000)
 */

/** @param {Options} opt */
export async function supervise(opt) {
  const started = Date.now()
  const window = opt.crashWindow ?? 60_000
  const poll = opt.poll ?? 5_000
  const inGit = isGitRepo()
  let snapRef = null

  /** @param {string} event @param {object} [extra] */
  const record = (event, extra = {}) => {
    const line = { t: new Date(started + (Date.now() - started)).toISOString(), event, ...extra }
    if (opt.log) { try { appendFileSync(opt.log, JSON.stringify(line) + '\n') } catch {} }
  }

  if (opt.snapshot && inGit) {
    snapRef = `curfew/snapshot-${headSha() ?? 'head'}`
    git(['tag', '-f', snapRef])
    say(`${c.dim}snapshot${c.reset} tagged ${c.cyan}${snapRef}${c.reset} @ ${headSha()}`)
    record('snapshot', { ref: snapRef, sha: headSha() })
  }

  let runs = 0
  let consecutiveFastFails = 0
  let lastCommit = inGit ? git(['rev-parse', 'HEAD']) : null
  let lastProgressAt = Date.now()
  /** @type {string|null} */
  let haltReason = null

  say(`${c.bold}curfew${c.reset} watching: ${c.cyan}${opt.command.join(' ')}${c.reset}`)
  if (opt.deadline) say(`  ⏰ curfew in ${c.yellow}${fmtDuration(opt.deadline)}${c.reset}`)
  if (opt.budget) say(`  💸 budget ${c.yellow}$${opt.budget}${c.reset}` + (opt.costFile ? ` (from ${opt.costFile})` : ''))
  if (opt.crashLoop) say(`  🔁 crash-loop halt at ${c.yellow}${opt.crashLoop}${c.reset} fast fails`)
  if (opt.stall) say(`  😴 stall halt after ${c.yellow}${fmtDuration(opt.stall)}${c.reset} with no commit`)

  record('start', { command: opt.command, opt: redact(opt) })

  while (!haltReason) {
    if (opt.maxRuns && runs >= opt.maxRuns) { haltReason = `max-runs (${opt.maxRuns}) reached`; break }

    runs++
    const runStart = Date.now()
    say(`\n${c.dim}── run #${runs} ──${c.reset}`)
    record('run_start', { run: runs })

    const timeLeft = opt.deadline ? opt.deadline - (Date.now() - started) : Infinity
    if (timeLeft <= 0) { haltReason = 'curfew (deadline) reached'; break }

    const child = spawn(opt.command[0], opt.command.slice(1), { stdio: 'inherit' })

    // Guard poller: checks deadline / budget / stall and kills the child if breached.
    const guard = setInterval(() => {
      const elapsed = Date.now() - started
      if (opt.deadline && elapsed >= opt.deadline) return kill('curfew (deadline) reached')

      if (opt.budget != null) {
        const spent = readCost(opt.costFile)
        if (spent != null && spent >= opt.budget) return kill(`budget exceeded ($${spent.toFixed(2)} ≥ $${opt.budget})`)
      }

      if (opt.stall && inGit) {
        const head = git(['rev-parse', 'HEAD'])
        if (head !== lastCommit) { lastCommit = head; lastProgressAt = Date.now() }
        else if (Date.now() - lastProgressAt >= opt.stall) return kill(`stalled ${fmtDuration(opt.stall)} with no commit`)
      }

      renderStatus({ opt, started, runs, spent: readCost(opt.costFile) })
    }, poll)

    /** @param {string} reason */
    function kill(reason) {
      haltReason = reason
      clearInterval(guard)
      child.kill('SIGTERM')
      setTimeout(() => child.kill('SIGKILL'), 5_000).unref()
    }

    const code = await new Promise((res) => child.on('exit', (c2) => res(c2 ?? 1)))
    clearInterval(guard)
    const dur = Date.now() - runStart
    record('run_exit', { run: runs, code, ms: dur })

    if (haltReason) break

    if (code === 0) {
      consecutiveFastFails = 0
      lastProgressAt = Date.now()
      say(`${c.green}✓${c.reset} run #${runs} ok ${c.dim}(${fmtDuration(dur)})${c.reset}`)
      if (!opt.loop) { haltReason = 'command succeeded (no --loop)'; break }
    } else {
      if (dur < window) consecutiveFastFails++
      else consecutiveFastFails = 0
      say(`${c.red}✗${c.reset} run #${runs} exit ${code} ${c.dim}(${fmtDuration(dur)}, ${consecutiveFastFails} fast-fail streak)${c.reset}`)
      if (opt.crashLoop && consecutiveFastFails >= opt.crashLoop) {
        haltReason = `crash-loop: ${consecutiveFastFails} failures under ${fmtDuration(window)}`
        break
      }
      if (!opt.loop) { haltReason = `command failed (exit ${code})`; break }
      const backoff = Math.min(30_000, 1000 * 2 ** Math.min(consecutiveFastFails, 5))
      say(`${c.dim}backing off ${fmtDuration(backoff)}…${c.reset}`)
      await sleep(backoff)
    }
  }

  const clean = /succeeded|max-runs/.test(haltReason ?? '')
  if (clean) say(`\n${c.bold}${c.green}☀ good morning${c.reset} — ${haltReason} · ${runs} run(s)`)
  else say(`\n${c.bold}${c.yellow}curfew halt:${c.reset} ${haltReason} · ${runs} run(s)`)
  record('halt', { reason: haltReason, runs, clean })

  if (snapRef && opt.onHalt === 'rollback' && inGit) {
    const dirty = git(['status', '--porcelain'])
    if (dirty) {
      say(`${c.dim}rolling back working tree to ${snapRef}…${c.reset}`)
      git(['stash', 'push', '-u', '-m', `curfew-rollback-${Date.now()}`])
    }
    git(['reset', '--hard', snapRef])
    say(`${c.green}↩ rolled back${c.reset} to snapshot ${c.cyan}${snapRef}${c.reset}`)
    record('rollback', { ref: snapRef })
  }

  return { runs, haltReason, snapRef }
}

/** @param {{opt:Options,started:number,runs:number,spent:number|null}} s */
function renderStatus({ opt, started, runs, spent }) {
  const elapsed = Date.now() - started
  const parts = [`${c.cyan}curfew${c.reset}`, `run ${runs}`, `up ${fmtDuration(elapsed)}`]
  if (opt.deadline) parts.push(`${c.yellow}${fmtDuration(opt.deadline - elapsed)} left${c.reset}`)
  if (opt.budget != null && spent != null) parts.push(`$${spent.toFixed(2)}/$${opt.budget}`)
  process.stderr.write(`\r${c.dim}⏱ ${parts.join(' · ')}${c.reset}   `)
}

function readCost(file) {
  if (!file) return null
  try {
    const raw = readFileSync(file, 'utf8').trim()
    // accept a bare number or the last number/JSON {"cost":x} in the file
    const asJson = tryJson(raw)
    if (asJson && typeof asJson.cost === 'number') return asJson.cost
    const n = Number(raw.split(/\s+/).pop())
    return Number.isFinite(n) ? n : null
  } catch { return null }
}
function tryJson(s) { try { return JSON.parse(s) } catch { return null } }
function redact(o) { const { command, ...rest } = o; return rest }
function say(s) { process.stdout.write(s + '\n') }
function sleep(ms) { return new Promise((r) => setTimeout(r, ms)) }
