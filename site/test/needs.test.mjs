// The overview's needs take the project's own from the snapshot: an item that names no agent,
// the notices to you that do not get through, drawn as the server words it.

import assert from 'node:assert/strict'
import { test } from 'node:test'

import { ownNeeds } from '../src/lib/own-needs.ts'

test("the project's own needs are the snapshot's items that name no agent, as the server words them", () => {
    const headline = 'Notices to you are not getting through'
    const what =
        '3 since 22:41. The last try, at 23:05: ntfy at https://box.example.com/skein answered 502 Bad Gateway.'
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
    assert.deepEqual(ownNeeds(snap), [{ k: 'attn', s: 'waiting', b: headline, t: what }])
    assert.deepEqual(ownNeeds(null), [])
    assert.deepEqual(ownNeeds({}), [])
})
