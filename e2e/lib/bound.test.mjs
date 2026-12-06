// make test: a browser that stops answering makes its case unread and is launched again, and
// the run goes on.
//   node --test lib/bound.test.mjs

import assert from 'node:assert/strict'
import { test } from 'node:test'
import { Unanswered, engines, guarded, within } from './bound.mjs'

// a stand-in browser: each context's close answers, or never does
const browser = (id, closes = true) => ({
    id,
    closed: false,
    newContext: async () => ({ close: () => (closes ? Promise.resolve() : new Promise(() => {})) }),
    close() {
        this.closed = true
        return Promise.resolve()
    },
})

test('a call past its bound is Unanswered', async () => {
    await assert.rejects(within(new Promise(() => {}), 20, 'a context close'), (e) => e instanceof Unanswered && /a context close did not answer/.test(e.message))
    assert.equal(await within(Promise.resolve(7), 20, 'x'), 7)
})

test('a close that never answers makes the case unread, the browser is launched again, and the next case runs', async () => {
    const launched = []
    const eng = engines(async (n) => {
        const b = browser(`${n}-${launched.length}`, launched.length > 0)
        launched.push(b)
        return b
    }, 20)
    const unread = []
    const run = async (b) => {
        const ctx = await within(b.newContext(), 20, 'newContext')
        await within(ctx.close(), 20, 'a context close')
    }
    await guarded({ engine: 'webkit', tag: 'webkit-project-390x844-light' }, eng, run, unread)
    assert.deepEqual(unread.map((u) => u.case), ['webkit-project-390x844-light'])
    assert.match(unread[0].why, /a context close did not answer/)
    await guarded({ engine: 'webkit', tag: 'webkit-project-390x844-dark' }, eng, run, unread)
    assert.equal(unread.length, 1, 'the case on the new browser is read')
    assert.equal(launched.length, 2)
    await new Promise((r) => setTimeout(r, 5))
    assert.ok(launched[0].closed, 'the stale browser is told to close')
})

test('the cases one stall cuts off are unread, and the browser is launched again once', async () => {
    let n = 0
    const eng = engines(async () => (n++, browser(n, false)), 20)
    const unread = []
    let release
    const held = new Promise((r) => (release = r))
    // one case stalls on its close; another, on the same browser, fails once the browser is replaced
    const stalls = guarded({ engine: 'chromium', tag: 'a' }, eng, async (b) => within((await b.newContext()).close(), 20, 'a context close'), unread)
    const cut = guarded({ engine: 'chromium', tag: 'b' }, eng, async () => {
        await held
        throw new Error('Target page, context or browser has been closed')
    }, unread)
    await stalls
    release()
    await cut
    assert.deepEqual(unread.map((u) => u.case).sort(), ['a', 'b'])
    assert.match(unread.find((u) => u.case === 'b').why, /launched again under it/)
    assert.equal(n, 2, 'one relaunch for one stall')
})

test("a case's own failure on a browser that answers is thrown, not unread", async () => {
    const eng = engines(async () => browser(1), 20)
    const unread = []
    await assert.rejects(guarded({ engine: 'chromium', tag: 'x' }, eng, async () => { throw new Error('the checker threw') }, unread), /the checker threw/)
    assert.equal(unread.length, 0)
})
