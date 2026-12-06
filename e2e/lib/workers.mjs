// How wide a run goes: a fixed width, 6 gates at once and 4 workers for each browser run
// set by the machine's slot, which already
// bounds how many heavy runs share the box. It was read from the 1-minute load, which the
// proof itself raises: at load 30 the 14-gate check ran 2 at once and page-tests got 1
// worker, 142 s against 31 s on 10. The load and the memory are still read, and printed, so a
// slow run says what the box was doing; a server's start budget still follows the load
// (startBudget). SKEIN_GATES and SKEIN_WORKERS set the widths by hand. Available is
// what the system can hand out without paging: on macOS vm_stat's free, inactive, speculative
// and purgeable pages (os.freemem counts free pages alone, a few hundred MB on a busy Mac); on
// Linux MemAvailable. Every tier sizes itself here: make check's page tests, verify's smoke
// set and journeys, and parity's shards.
//
//   import { workers } from '../lib/workers.mjs'; const n = workers('parity')

import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'

/** How many gates scripts/gates runs at once, and how many workers a browser run takes. */
export const GATE_WIDTH = 6
export const BROWSER_WORKERS = 4

/** Bytes the system can hand out now without paging. */
export function available() {
    try {
        if (process.platform === 'darwin') {
            const out = execFileSync('vm_stat', { encoding: 'utf8' })
            const size = +(out.match(/page size of (\d+) bytes/)?.[1] ?? 4096)
            const pages = (k) => +(out.match(new RegExp(`Pages ${k}:\\s+(\\d+)`))?.[1] ?? 0)
            return (
                (pages('free') + pages('inactive') + pages('speculative') + pages('purgeable')) *
                size
            )
        }
        const m = fs.readFileSync('/proc/meminfo', 'utf8').match(/MemAvailable:\s+(\d+) kB/)
        if (m) return +m[1] * 1024
    } catch {
        /* the fallback below */
    }
    return os.freemem()
}

/**
 * How many browser workers a run of at most max jobs takes: BROWSER_WORKERS, or max when it
 * is fewer, at least one. The cores, the load and the memory are read only to be said.
 * SKEIN_WORKERS sets it.
 */
export function workerCount(max = Infinity, { cores, load, avail, set } = {}) {
    cores ??= os.availableParallelism?.() ?? os.cpus().length
    load ??= os.loadavg()[0]
    avail ??= available()
    set ??= +(process.env['SKEIN_WORKERS'] ?? '')
    const why = `load ${load.toFixed(1)} on ${cores} cores, ${(avail / 2 ** 30).toFixed(1)} GB available`
    if (set > 0) return { n: set, why: `${why}, SKEIN_WORKERS` }
    return { n: Math.max(1, Math.min(BROWSER_WORKERS, max)), why: `fixed; ${why}` }
}

/** The worker count for a run, printed with how it was chosen. */
export function workers(what, max = Infinity) {
    const { n, why } = workerCount(max)
    // printed once: a test runner's workers load their config again
    if (process.env['TEST_WORKER_INDEX'] === undefined)
        console.log(`${what}: ${n} worker${n === 1 ? '' : 's'} (${why})`)
    return n
}

/** Runs each item through f, n at a time; the results in the items' order. */
export async function pool(items, n, f) {
    const out = new Array(items.length)
    let next = 0
    await Promise.all(
        Array.from({ length: Math.min(n, items.length) }, async () => {
            while (next < items.length) {
                const i = next++
                out[i] = await f(items[i], i)
            }
        }),
    )
    return out
}

/**
 * How many of make check's n gates run at once (scripts/gates): GATE_WIDTH, or n when
 * it is fewer. The cores, the load and the memory are read only to be said. SKEIN_GATES
 * overrides it.
 */
export function gateWidth(n, { cores, load, avail, set } = {}) {
    cores ??= os.availableParallelism?.() ?? os.cpus().length
    load ??= os.loadavg()[0]
    avail ??= available()
    set ??= +(process.env['SKEIN_GATES'] ?? '')
    if (set > 0) return { n: Math.min(set, n), why: 'SKEIN_GATES' }
    const w = Math.max(1, Math.min(n, GATE_WIDTH))
    return { n: w, why: `fixed; load ${load.toFixed(1)} on ${cores} cores, ${(avail / 2 ** 30).toFixed(1)} GB available` }
}

/**
 * What scripts/gates sizes before it starts any gate (X-197): its width, and the workers the
 * page tests take, both fixed, and one reading of the box to say beside them. The workers are
 * workerCount's, not the gate width; page-tests sizes itself the same way when run on its own.
 */
export function sizes(n, { cores, load, avail, gateSet, workerSet } = {}) {
    cores ??= os.availableParallelism?.() ?? os.cpus().length
    load ??= os.loadavg()[0]
    avail ??= available()
    const gates = gateWidth(n, { cores, load, avail, set: gateSet })
    const pages = workerCount(Infinity, { cores, load, avail, set: workerSet })
    return { gates: gates.n, workers: pages.n, gatesWhy: gates.why, workersWhy: pages.why }
}

/**
 * How long a server the browser runs start may take to come up: 15 s, and 2 s more for
 * each point the 1-minute load average stands over the core count, at most 60 s. A view that
 * started in 0.4 to 3.3 s at load 17 on 11 cores missed a flat 15 s once, and the retake of the
 * same tree passed, so the limit follows the load and a run that misses it says so, with the
 * load, instead of reading as a failed journey.
 */
export function startBudget({ cores, load } = {}) {
    cores ??= os.availableParallelism?.() ?? os.cpus().length
    load ??= os.loadavg()[0]
    const ms = Math.min(60_000, 15_000 + Math.max(0, Math.ceil(load - cores)) * 2_000)
    return { ms, load, why: `${ms / 1000} s at load ${load.toFixed(1)} on ${cores} cores` }
}
