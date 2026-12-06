// make test: a server whose port is taken between the pick and the bind is started on
// another, and never reads the one that took it.
//   node --test lib/free-port.test.mjs

import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { dirname, join, resolve } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { freePort, onFreePort, serve } from './free-port.mjs'

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '../..')

// someone else's server on a free port, answering what the reference's would
async function squatter() {
    const s = createServer((_, res) => res.writeHead(200).end('not ours'))
    await new Promise((r) => s.listen(0, '127.0.0.1', r))
    return s
}

const reference = (port) =>
    serve(process.execPath, [join(ROOT, 'e2e/parity/serve.mjs'), join(ROOT, 'site'), String(port)], {
        up: /^serving /m,
        check: async () => (await fetch(`http://127.0.0.1:${port}/test/reference/view.html`)).ok,
    })

test('a port taken between the pick and the bind is picked again', async () => {
    const held = await squatter()
    const taken = held.address().port
    const picked = []
    const pick = async () => {
        const p = picked.length ? await freePort() : taken
        picked.push(p)
        return p
    }
    const ref = await onFreePort(reference, { pick })
    try {
        assert.deepEqual(picked.length, 2, `picked ${picked}`)
        assert.notEqual(ref.port, taken)
        const res = await fetch(`http://127.0.0.1:${ref.port}/test/reference/view.html`)
        assert.ok(res.ok)
        assert.notEqual(await res.text(), 'not ours')
    } finally {
        ref.child.kill()
        held.close()
    }
})

test('a named port that is taken is refused, not read', async () => {
    const held = await squatter()
    try {
        await assert.rejects(
            onFreePort(reference, { tries: 1, pick: async () => held.address().port }),
            /no free port held in 1 tries.*EADDRINUSE/s,
        )
    } finally {
        held.close()
    }
})

test('a server that never comes up fails as a start timeout, with the load it had', async () => {
    const budget = { ms: 300, why: '0.3 s at load 17.0 on 11 cores' }
    await assert.rejects(
        serve(process.execPath, ['-e', 'setInterval(() => {}, 1000)'], { up: /never said/, budget }),
        /did not come up in 0\.3 s at load 17\.0 on 11 cores: a start timeout, not a failed test/,
    )
})

test('a server that comes up says in how long, for the run to print against its budget', async () => {
    const budget = { ms: 5000, why: '5 s at load 1.0 on 11 cores' }
    const up = await serve(process.execPath, ['-e', 'console.log("ready"); setInterval(() => {}, 1000)'], { up: /ready/, budget })
    try {
        assert.ok(Number.isFinite(up.startMs) && up.startMs >= 0 && up.startMs < budget.ms, `startMs ${up.startMs}`)
        assert.equal(up.budget, budget)
    } finally {
        up.child.kill()
    }
})
