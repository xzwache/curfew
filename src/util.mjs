// @ts-check
// Small dependency-free helpers: duration parsing/formatting + tiny git wrapper.

import { execFileSync } from 'node:child_process'

/**
 * Parse a human duration like "8h", "90m", "45s", "1h30m" into milliseconds.
 * @param {string|number} v
 * @returns {number} milliseconds
 */
export function parseDuration(v) {
  if (typeof v === 'number') return v
  if (v == null) throw new Error('duration is empty')
  const s = String(v).trim().toLowerCase()
  if (/^\d+$/.test(s)) return Number(s) * 1000 // bare number => seconds
  const re = /(\d+(?:\.\d+)?)\s*(ms|s|m|h|d)/g
  let m
  let ms = 0
  let matched = false
  const unit = { ms: 1, s: 1e3, m: 6e4, h: 36e5, d: 864e5 }
  while ((m = re.exec(s))) {
    matched = true
    ms += Number(m[1]) * unit[/** @type {keyof unit} */ (m[2])]
  }
  if (!matched) throw new Error(`bad duration: "${v}"`)
  return ms
}

/**
 * Format milliseconds as a compact "1h02m", "45s" string.
 * @param {number} ms
 */
export function fmtDuration(ms) {
  if (ms < 0) ms = 0
  const s = Math.floor(ms / 1000)
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const sec = s % 60
  if (h) return `${h}h${String(m).padStart(2, '0')}m`
  if (m) return `${m}m${String(sec).padStart(2, '0')}s`
  return `${sec}s`
}

/** Run a git command, returning trimmed stdout or null on failure. */
export function git(args, cwd = process.cwd()) {
  try {
    return execFileSync('git', args, { cwd, encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim()
  } catch {
    return null
  }
}

/** True if cwd is inside a git work tree. */
export function isGitRepo(cwd = process.cwd()) {
  return git(['rev-parse', '--is-inside-work-tree'], cwd) === 'true'
}

/** Current HEAD sha (short), or null. */
export function headSha(cwd = process.cwd()) {
  return git(['rev-parse', '--short', 'HEAD'], cwd)
}

const C = {
  reset: '\x1b[0m', dim: '\x1b[2m', bold: '\x1b[1m',
  red: '\x1b[31m', green: '\x1b[32m', yellow: '\x1b[33m', cyan: '\x1b[36m',
}
export const color = process.stdout.isTTY
  ? C
  : Object.fromEntries(Object.keys(C).map((k) => [k, ''])) // no color when piped
