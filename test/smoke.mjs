// @ts-check
// Minimal, dependency-free smoke tests. Run: node test/smoke.mjs
import assert from 'node:assert'
import { parseDuration, fmtDuration } from '../src/util.mjs'

let pass = 0
const eq = (a, b, msg) => { assert.strictEqual(a, b, msg); pass++ }

// parseDuration
eq(parseDuration('45s'), 45_000, '45s')
eq(parseDuration('90m'), 90 * 60_000, '90m')
eq(parseDuration('8h'), 8 * 3_600_000, '8h')
eq(parseDuration('1h30m'), 90 * 60_000, '1h30m')
eq(parseDuration('2d'), 2 * 86_400_000, '2d')
eq(parseDuration('120'), 120_000, 'bare number => seconds')
eq(parseDuration(5000), 5000, 'number passthrough')
assert.throws(() => parseDuration('banana'), 'rejects garbage'); pass++

// fmtDuration
eq(fmtDuration(45_000), '45s', 'fmt 45s')
eq(fmtDuration(90 * 60_000), '1h30m', 'fmt 1h30m')
eq(fmtDuration(-100), '0s', 'fmt negative clamps')

console.log(`\x1b[32m✓ ${pass} assertions passed\x1b[0m`)
