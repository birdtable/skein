// A held slot whose holder could not be read is one quiet unread line under the strip, with
// why; none is no line (#396).

import assert from 'node:assert/strict'
import { test } from 'node:test'

import { slotsUnread } from '../src/lib/slots.ts'

test('a held slot whose holder could not be read is an unread line, with why', () => {
    const why = "its holder's note could not be read"
    const got = String(slotsUnread({ unreadSlots: [{ queue: 'heavy-test', slot: 1, why }] }))
    assert.match(got, /class="ur"/)
    assert.match(got, /heavy-test slot 1: CPU time unread \(its holder&#39;s note could not be read\)/)
    assert.equal(String(slotsUnread({ unreadSlots: [] })), '')
    assert.equal(String(slotsUnread({})), '')
})
