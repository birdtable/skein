// make test: how many of make check's gates run at once, and how many browser
// workers a run takes: a fixed width, never the load.
//   node --test lib/workers.test.mjs

import assert from 'node:assert/strict'
import { test } from 'node:test'
import { BROWSER_WORKERS, GATE_WIDTH, gateWidth, sizes, startBudget, workerCount } from './workers.mjs'

const GB = 2 ** 30

// At load 30 the 14-gate check ran 2 at once and page-tests got 1 worker, 142 s
// against 31 s on 10. The width is fixed, 6 gates and 4 workers a browser run; the load and
// the memory are only said.
test('the width is the same at load 0 and load 30, whatever the memory', () => {
    for (const box of [
        { cores: 11, avail: 32 * GB },
        { cores: 16, avail: 6 * GB },
        { cores: 15, avail: GB },
    ]) {
        for (const load of [0, 30]) {
            assert.equal(gateWidth(14, { ...box, load, set: 0 }).n, GATE_WIDTH)
            assert.equal(workerCount(60, { ...box, load, set: 0 }).n, BROWSER_WORKERS)
            const got = sizes(14, { ...box, load, gateSet: 0, workerSet: 0 })
            assert.deepEqual([got.gates, got.workers], [GATE_WIDTH, BROWSER_WORKERS])
        }
    }
    assert.deepEqual([GATE_WIDTH, BROWSER_WORKERS], [6, 4])
})

test('a run of fewer gates or jobs than the width takes only those', () => {
    assert.equal(gateWidth(3, { cores: 16, load: 0, avail: 32 * GB, set: 0 }).n, 3)
    assert.equal(workerCount(2, { cores: 16, load: 0, avail: 32 * GB, set: 0 }).n, 2)
    assert.equal(workerCount(0, { cores: 16, load: 0, avail: 32 * GB, set: 0 }).n, 1)
})

test('SKEIN_GATES sets it, up to the number of gates', () => {
    assert.deepEqual(gateWidth(12, { cores: 11, load: 20, avail: GB, set: 7 }), { n: 7, why: 'SKEIN_GATES' })
    assert.equal(gateWidth(3, { set: 7 }).n, 3)
})

test('it says it is fixed, and what the box was doing', () => {
    assert.equal(gateWidth(12, { cores: 11, load: 20, avail: 4.25 * GB, set: 0 }).why, 'fixed; load 20.0 on 11 cores, 4.3 GB available')
})

test('SKEIN_WORKERS sets the workers, and says so', () => {
    assert.deepEqual(workerCount(60, { cores: 11, load: 20, avail: GB, set: 2 }), {
        n: 2,
        why: 'load 20.0 on 11 cores, 1.0 GB available, SKEIN_WORKERS',
    })
})

test('the workers line says the load', () => {
    assert.equal(workerCount(60, { cores: 11, load: 4.25, avail: 6.6 * GB, set: 0 }).why, 'fixed; load 4.3 on 11 cores, 6.6 GB available')
})

test('a server gets 15 s on a box whose cores are not all busy', () => {
    assert.equal(startBudget({ cores: 11, load: 3 }).ms, 15_000)
    assert.equal(startBudget({ cores: 11, load: 11 }).ms, 15_000)
})

test('it gets 2 s more for each load point over the cores, at most 60 s', () => {
    // load 16.5 on 11 cores missed the flat 15 s
    assert.equal(startBudget({ cores: 11, load: 16.5 }).ms, 27_000)
    assert.equal(startBudget({ cores: 11, load: 60 }).ms, 60_000)
})

test('the budget says what it was, at what load', () => {
    assert.equal(startBudget({ cores: 11, load: 16.5 }).why, '27 s at load 16.5 on 11 cores')
})

test('the page tests get workerCount\'s answer, not the gate width', () => {
    const got = sizes(12, { cores: 16, load: 2, avail: 19 * GB, gateSet: 0, workerSet: 0 })
    assert.equal(got.gates, GATE_WIDTH)
    assert.equal(got.workers, workerCount(Infinity, { cores: 16, load: 2, avail: 19 * GB, set: 0 }).n)
    assert.notEqual(got.workers, got.gates)
})
