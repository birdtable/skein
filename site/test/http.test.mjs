// The page's requests to its server (#153): one per URL in flight, and none to a route the
// server answered is not its contract's.

import assert from 'node:assert/strict'
import { test } from 'node:test'

import { http } from '../src/lib/source/http.ts'

globalThis.location = { href: 'http://box/' }
const answer = (status, body) => ({
    ok: status < 400,
    status,
    statusText: status === 404 ? 'Not Found' : 'OK',
    json: async () => body,
    text: async () => JSON.stringify(body),
})

test('a second ask while the first is out shares its answer', async () => {
    const asked = []
    let open
    globalThis.fetch = (u) => {
        asked.push(String(u))
        return new Promise((r) => (open = () => r(answer(200, { agents: [] }))))
    }
    const s = http('', 'acme')
    const a = s.snapshot(null),
        b = s.snapshot(null)
    assert.equal(asked.length, 1)
    open()
    assert.deepEqual(await a, await b)
    s.snapshot(null)
    assert.equal(asked.length, 2, 'once answered, the next ask is a new request')
})

test('a route that is not served is asked once', async () => {
    const asked = []
    globalThis.fetch = async (u) => {
        asked.push(String(u))
        return answer(404, {
            error: "/api/v1/p/acme/samples is not a route of the view's contract",
        })
    }
    const s = http('', 'acme')
    for (let i = 0; i < 5; i++)
        await assert.rejects(
            s.samples(0, 60000 * (i + 1), 24),
            /^Error: 404 Not Found: .*not a route/,
        )
    assert.equal(asked.length, 1)
})

test('a project that is not served is asked again', async () => {
    const asked = []
    globalThis.fetch = async (u) => {
        asked.push(String(u))
        return answer(404, { error: 'no project called acme' })
    }
    const s = http('', 'acme')
    await assert.rejects(s.snapshot(null))
    await assert.rejects(s.snapshot(null))
    assert.equal(asked.length, 2)
})

test('every request the source makes is under api/v1/, the stream too', async () => {
    const asked = []
    globalThis.fetch = async (u) => {
        asked.push(new URL(String(u)).pathname)
        return answer(200, {})
    }
    globalThis.EventSource = class {
        constructor(u) {
            asked.push(new URL(String(u)).pathname)
        }
        addEventListener() {}
        close() {}
    }
    const s = http('', 'acme')
    await Promise.all([
        s.home(),
        s.registry(),
        s.snapshot(null),
        s.timeline(),
        s.activity(0, 60000),
        s.samples(0, 60000, 24),
        s.agent('hub', 0, 60000),
        s.capacity(''),
    ])
    s.events(
        () => {},
        () => {},
    )()
    assert.equal(asked.length, 9)
    for (const p of asked) assert.match(p, /^\/api\/v1\//, `${p} is not under /api/v1/`)
})
