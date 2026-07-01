#!/usr/bin/env node
// @ts-check
// curfew — a bedtime for your autonomous agents.
// Wrap any long-running / looping command with guardrails so it comes home safe.

import { readFileSync, existsSync } from 'node:fs'
import { supervise } from './supervisor.mjs'
import { parseDuration, color as c } from './util.mjs'

const HELP = `${c.bold}curfew${c.reset} — a bedtime for your autonomous agents

${c.bold}USAGE${c.reset}
  curfew [options] -- <command...>

${c.bold}GUARDRAILS${c.reset}
  --for <dur>          hard curfew: kill & halt after this wall-clock time (e.g. 8h, 90m)
  --budget <usd>       halt when spend reaches this (needs --cost-file)
  --cost-file <path>   file holding cumulative USD spend (bare number or {"cost":n})
  --loop               restart the command after each exit (agent loops)
  --max-runs <n>       stop after n runs
  --crash-loop <n>     halt after n consecutive fast failures
  --crash-window <dur> a failure faster than this counts as "fast" (default 60s)
  --stall <dur>        halt if no new git commit within this window (needs a git repo)

${c.bold}SAFETY NET${c.reset}
  --snapshot           tag current git HEAD before running
  --rollback           on halt, hard-reset the working tree back to the snapshot
  --log <path>         append JSONL run events (start/exit/halt/rollback)

${c.bold}CONFIG${c.reset}
  --config <path>      load defaults from a JSON file (flags override); default: ./curfew.json
  -h, --help           show this
  -v, --version        print version

${c.bold}EXAMPLES${c.reset}
  ${c.dim}# overnight coding agent: 8h curfew, stop 3 crash-loops, snapshot + rollback${c.reset}
  curfew --for 8h --loop --crash-loop 3 --snapshot --rollback -- gnhf "refactor auth"

  ${c.dim}# cap an agent at \$5, watching a cost log it writes${c.reset}
  curfew --budget 5 --cost-file .agent/cost.txt -- codex exec "migrate to esm"

  ${c.dim}# supervise a trading-bot fleet: halt if it stalls 20m with no commit${c.reset}
  curfew --for 10h --loop --stall 20m --log runs.jsonl -- ./launch-fleet.sh
`

const pkg = JSON.parse(readFileSync(new URL('../package.json', import.meta.url), 'utf8'))

function parseArgs(argv) {
  const dd = argv.indexOf('--')
  const flags = dd === -1 ? argv : argv.slice(0, dd)
  const command = dd === -1 ? [] : argv.slice(dd + 1)
  /** @type {Record<string, any>} */
  const o = {}
  for (let i = 0; i < flags.length; i++) {
    const a = flags[i]
    const next = () => flags[++i]
    switch (a) {
      case '-h': case '--help': o.help = true; break
      case '-v': case '--version': o.version = true; break
      case '--for': case '--deadline': o.for = next(); break
      case '--budget': o.budget = Number(next()); break
      case '--cost-file': o.costFile = next(); break
      case '--loop': o.loop = true; break
      case '--max-runs': o.maxRuns = Number(next()); break
      case '--crash-loop': o.crashLoop = Number(next()); break
      case '--crash-window': o.crashWindow = next(); break
      case '--stall': o.stall = next(); break
      case '--snapshot': o.snapshot = true; break
      case '--rollback': o.rollback = true; break
      case '--log': o.log = next(); break
      case '--poll': o.poll = next(); break
      case '--config': o.config = next(); break
      default:
        if (a.startsWith('-')) fail(`unknown flag: ${a}`)
    }
  }
  return { o, command }
}

function fail(msg) {
  process.stderr.write(`${c.red}curfew: ${msg}${c.reset}\n`)
  process.exit(2)
}

async function main() {
  const { o, command } = parseArgs(process.argv.slice(2))
  if (o.help) { process.stdout.write(HELP); return }
  if (o.version) { process.stdout.write(pkg.version + '\n'); return }

  // Merge config file (flags win).
  const configPath = o.config ?? 'curfew.json'
  let cfg = {}
  if (o.config || existsSync(configPath)) {
    try { cfg = JSON.parse(readFileSync(configPath, 'utf8')) }
    catch (e) { fail(`bad config ${configPath}: ${e.message}`) }
  }
  const g = (k) => (o[k] !== undefined ? o[k] : cfg[k])

  if (command.length === 0) fail('no command — put it after `--` (see `curfew --help`)')

  /** @type {import('./supervisor.mjs').Options} */
  const opt = {
    command,
    loop: !!g('loop'),
    maxRuns: g('maxRuns'),
    crashLoop: g('crashLoop'),
    budget: g('budget'),
    costFile: g('costFile'),
    log: g('log'),
    snapshot: !!g('snapshot'),
    onHalt: g('rollback') ? 'rollback' : 'keep',
  }
  const dur = (k, dst) => { const v = g(k); if (v !== undefined && v !== null) opt[dst] = parseDuration(v) }
  dur('for', 'deadline')
  dur('crashWindow', 'crashWindow')
  dur('stall', 'stall')
  dur('poll', 'poll')

  if (opt.budget != null && !opt.costFile)
    process.stderr.write(`${c.yellow}curfew: --budget set but no --cost-file; budget won't be enforced${c.reset}\n`)

  const { haltReason } = await supervise(opt)
  // Exit 0 on a clean finish; non-zero when a guardrail tripped so CI / callers notice.
  const clean = /succeeded|max-runs/.test(haltReason ?? '')
  process.exit(clean ? 0 : 1)
}

main().catch((e) => fail(e?.stack || String(e)))
