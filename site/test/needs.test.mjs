// The overview's needs take the project's own from the snapshot: an item that names no agent,
// the notices to you that do not get through, drawn as the server words it, and while those
// can't be read, that they are unread and why (R5). Each opens nothing.

import assert from 'node:assert/strict'
import { test } from 'node:test'

import { ownNeeds, stalledNeeds } from '../src/lib/own-needs.ts'

test("the project's own needs are the snapshot's items that name no agent, as the server words them", () => {
    const headline = 'Notices to you are not getting through'
    const what = '3 since 22:41. The last try, at 23:05: the ntfy channel answered 502 Bad Gateway.'
    const snap = {
        needsYou: [
            { project: 'acme', kind: 'notices', headline, what },
            {
                project: 'acme',
                kind: 'waiting',
                agent: 'builder-2',
                headline: 'Waiting on you',
                what: 'a question',
            },
        ],
    }
    assert.deepEqual(ownNeeds(snap), [{ k: 'attn', s: 'waiting', b: headline, t: what, own: true }])
    assert.deepEqual(ownNeeds(null), [])
    assert.deepEqual(ownNeeds({}), [])
})

test('notices to you that could not be read are said to be unread, with why', () => {
    const why = 'skein-engine did not answer: refused'
    const snap = {
        needsYou: [],
        unread: [
            { what: 'notices to you', source: 'engine', why },
            { what: 'accounts', source: 'cswap', why: 'no file' },
        ],
    }
    assert.deepEqual(ownNeeds(snap), [
        {
            k: 'attn',
            s: 'unknown',
            b: 'Whether notices reach you is unread',
            t: why,
            own: true,
            unread: why,
        },
    ])
})

test("a stalled slot is the holder's need on the project page, its name before the server's headline", () => {
    const snap = {
        needsYou: [
            {
                project: 'acme',
                kind: 'stalled',
                agent: 'builder-2',
                headline: 'heavy-test run has stalled',
                what: 'No CPU time for 42m. Nothing waits behind it. Nothing was ended: it or its lead decides.',
            },
            { project: 'acme', kind: 'notices', headline: 'Notices', what: 'x' },
        ],
    }
    assert.deepEqual(stalledNeeds(snap), [
        {
            agent: 'builder-2',
            b: "builder-2's heavy-test run has stalled",
            t: 'No CPU time for 42m. Nothing waits behind it. Nothing was ended: it or its lead decides.',
        },
    ])
    assert.deepEqual(stalledNeeds(null), [])
})
