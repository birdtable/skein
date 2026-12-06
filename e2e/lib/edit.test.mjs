// make test: an answer the view refuses under load reaches the page as it came, and the next,
// which the page asks for again, is changed as the test asked.
//   node --test lib/edit.test.mjs

import assert from 'node:assert/strict'
import { test } from 'node:test'
import { editOne } from './edit.mjs'

// a route as Playwright hands one over: fetch answers the view's reply, fulfill records it
function route(status, body) {
    const reply = {
        status: () => status,
        ok: () => status >= 200 && status < 300,
        json: async () => JSON.parse(body),
    }
    const sent = []
    return { sent, reply, fetch: async () => reply, fulfill: async (o) => sent.push(o) }
}

test('a 503 then a 200: the 503 goes through as it came, the 200 is changed', async () => {
    const seen = []
    const change = (s) => {
        for (const a of s.agents) a.state = 'idle'
        seen.push(s)
    }
    const busy = route(503, '{"error":"the view is busy: try again in a second"}')
    await editOne(busy, change)
    assert.equal(seen.length, 0, 'the refusal was handed to the change')
    assert.deepEqual(busy.sent, [{ response: busy.reply }])

    const ok = route(200, '{"agents":[{"name":"hub","state":"working"}]}')
    await editOne(ok, change)
    assert.equal(seen.length, 1)
    assert.deepEqual(ok.sent, [
        { response: ok.reply, json: { agents: [{ name: 'hub', state: 'idle' }] } },
    ])
})

test('a refusal whose body is not JSON at all still goes through', async () => {
    const r = route(504, 'upstream timed out')
    await editOne(r, () => assert.fail('the change ran on a refusal'))
    assert.deepEqual(r.sent, [{ response: r.reply }])
})
