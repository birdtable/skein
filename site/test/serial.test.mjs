// The page asks its server one re-read at a time (#153): changes that come while one reads are
// read once after it, never side by side, and a hidden tab reads nothing until it is shown.

import assert from 'node:assert/strict'
import { test } from 'node:test'

import { serial } from '../src/lib/serial.ts'

const tick = () => new Promise((r) => setTimeout(r, 0))

test('changes while a read is out are read once after it', async () => {
    let out = 0,
        most = 0
    const ran = []
    const ends = []
    const s = serial(
        (v) => {
            ran.push(v)
            out++
            most = Math.max(most, out)
            return new Promise((r) => ends.push(() => (out--, r())))
        },
        () => 0,
        () => false,
    )
    s.ask(1)
    for (let i = 2; i <= 40; i++) s.ask(i)
    assert.deepEqual(ran, [1])
    ends.shift()()
    await tick()
    await tick()
    assert.deepEqual(ran, [1, 40], 'the 39 that came while it read are one read, of the newest')
    ends.shift()()
    await tick()
    assert.equal(most, 1, 'never two reads at once')
})

test('a read waits out the gap since the last began', async () => {
    let t = 0
    const ran = []
    const s = serial(
        async (v) => void ran.push(v),
        () => 30,
        () => false,
        () => t,
    )
    s.ask('a')
    await tick()
    t = 5
    s.ask('b')
    await tick()
    assert.deepEqual(ran, ['a'])
    t = 40
    await new Promise((r) => setTimeout(r, 40))
    assert.deepEqual(ran, ['a', 'b'])
})

test('a hidden tab reads nothing until it is shown, then once', async () => {
    let hidden = true
    const ran = []
    const s = serial(
        async (v) => void ran.push(v),
        () => 0,
        () => hidden,
    )
    for (let i = 0; i < 10; i++) s.ask(i)
    await tick()
    assert.deepEqual(ran, [])
    hidden = false
    s.kick()
    await tick()
    assert.deepEqual(ran, [9])
})

test('a read that fails does not stop the next', async () => {
    const ran = []
    const s = serial(
        async (v) => {
            ran.push(v)
            if (v === 1) throw new Error('503')
        },
        () => 0,
        () => false,
    )
    s.ask(1)
    s.ask(2)
    await tick()
    await tick()
    await tick()
    assert.deepEqual(ran, [1, 2])
})
