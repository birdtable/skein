// A held slot whose holder could not be read is one unread line in the machine tile, its reason
// in the words; slots not read at all are one line in their place; none is no line (#396, V-9).

import assert from 'node:assert/strict'
import { test } from 'node:test'

import { slotsUnread } from '../src/lib/slots.ts'

test('a held slot whose holder could not be read is an unread line, with why in its words', () => {
    const why = "its holder's note could not be read"
    const got = slotsUnread({ unreadSlots: [{ queue: 'heavy-test', slot: 1, why }] }).map(String)
    assert.equal(got.length, 1)
    assert.match(
        got[0],
        /heavy-test slot 1: CPU time <span class="ur">unread<\/span> \(its holder&#39;s note could not be read\)/,
    )
    assert.doesNotMatch(got[0], /data-tip/)
    assert.deepEqual(slotsUnread({ unreadSlots: [] }), [])
    assert.deepEqual(slotsUnread({}), [])
})

test('slots not read at all are one line in place of the slots', () => {
    const got = slotsUnread({ unreadSlots: [{ queue: 'heavy-test', slot: 1, why: 'x' }] }, [
        { what: 'the job slots', source: 'machine', why: 'permission denied' },
    ]).map(String)
    assert.equal(got.length, 1)
    assert.match(got[0], /heavy-job slots: <span class="ur">unread<\/span> \(permission denied\)/)
})
