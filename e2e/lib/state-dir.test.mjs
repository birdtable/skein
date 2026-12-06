// make test: the stand-in's state folder is removed after the binary has closed its index, a
// binary that ignores the end is killed after its wait, and a dead run's folder is swept.
//   node --test lib/state-dir.test.mjs

import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { existsSync, mkdirSync, mkdtempSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { closeDown, makeState, sweepStale } from './state-dir.mjs'

const base = () => mkdtempSync(join(tmpdir(), 'state-dir-test-'))
const ready = (child) => new Promise((r) => child.stdout.once('data', r))
const program = (src) => spawn(process.execPath, ['-e', src], { stdio: ['ignore', 'pipe', 'inherit'] })

test('a binary that writes its index as it closes leaves no folder', async () => {
    const b = base()
    const dir = makeState(b)
    // writes into dir 200 ms after it is told to end, as a closing index does
    const child = program(`
        const fs = require('fs')
        process.on('SIGTERM', () => setTimeout(() => { fs.writeFileSync(${JSON.stringify(join(dir, 'index.db-wal'))}, 'x'); process.exit(0) }, 200))
        console.log('up'); setInterval(() => {}, 1000)`)
    await ready(child)
    await closeDown(child, dir, 5000)
    assert.deepEqual(readdirSync(b), [])
    rmSync(b, { recursive: true })
})

test('a binary that ignores the end is killed after its wait, and the folder goes', async () => {
    const b = base()
    const dir = makeState(b)
    const child = program(`process.on('SIGTERM', () => {}); console.log('up'); setInterval(() => {}, 1000)`)
    await ready(child)
    const at = Date.now()
    await closeDown(child, dir, 300)
    assert.ok(Date.now() - at < 4000)
    assert.equal(existsSync(dir), false)
    rmSync(b, { recursive: true })
})

test("the sweep removes a dead run's folder and leaves a live one's", () => {
    const b = base()
    const mine = makeState(b)
    const dead = join(b, 'skein-stand-in-2147483646-abc123')
    mkdirSync(dead)
    writeFileSync(join(dead, 'index.db'), 'x')
    mkdirSync(join(b, 'other-folder'))
    assert.deepEqual(sweepStale(b), ['skein-stand-in-2147483646-abc123'])
    assert.deepEqual(readdirSync(b).sort(), ['other-folder', mine.slice(b.length + 1)].sort())
    rmSync(b, { recursive: true })
})
