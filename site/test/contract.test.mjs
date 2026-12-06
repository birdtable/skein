// The example data is the contract: every shape ?demo=1 answers holds only
// fields the golden files hold, under the same names, with the same kinds, so the page
// cannot be built on a field the server will never send.

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

import { demo } from '../src/lib/source/demo.ts'

// The fields Go leaves out when empty (omitempty) are in api.go and in no golden file.
const API = readFileSync(new URL('../../internal/app/query/shape/api.go', import.meta.url), 'utf8')
const OPTIONAL = new Set([...API.matchAll(/json:"([a-zA-Z]+),omitempty"/g)].map((m) => m[1]))
const golden = (n) =>
    JSON.parse(readFileSync(new URL(`./contract/${n}.json`, import.meta.url), 'utf8'))
const kind = (v) => (v === null ? 'null' : Array.isArray(v) ? 'array' : typeof v)

// every key of got is a key the golden has somewhere at the same path, and of a kind it may be
function within(got, want, path, out) {
    if (kind(got) === 'array') {
        const ws = kind(want) === 'array' ? want : []
        for (const g of got)
            within(g, ws.find((w) => kind(w) === 'object') ?? ws[0], path + '[]', out)
        return
    }
    if (kind(got) !== 'object' || want == null) return
    if (kind(want) !== 'object')
        return out.push(`${path} is an object, the contract has ${kind(want)}`)
    // a map (Bucket.states) is keyed by data, not by the contract
    if (path.endsWith('.states')) return
    for (const k of Object.keys(got)) {
        if (!(k in want) && OPTIONAL.has(k)) continue
        if (!(k in want)) out.push(`${path}.${k} is not in the contract`)
        else if (
            kind(want[k]) !== 'null' &&
            kind(got[k]) !== 'null' &&
            kind(got[k]) !== kind(want[k])
        )
            out.push(`${path}.${k} is ${kind(got[k])}, the contract has ${kind(want[k])}`)
        else within(got[k], want[k], path + '.' + k, out)
    }
}
// the goldens leave some optional keys out; their union over every sample is the contract
const union = (...vs) => vs.reduce((a, v) => merge(a, v), undefined)
function merge(a, b) {
    if (a === undefined) return b
    if (kind(a) === 'array' && kind(b) === 'array')
        return [union(...a, ...b)].filter((x) => x !== undefined)
    if (kind(a) === 'object' && kind(b) === 'object') {
        const o = { ...a }
        for (const k of Object.keys(b)) o[k] = k in a ? merge(a[k], b[k]) : b[k]
        return o
    }
    return a === null ? b : a
}

// the example data as the page opens it, with the page's hooks answering as at load
const NOWM = 30 * 1440
const hooks = {
    xOf: () => null,
    past: () => false,
    T: () => NOWM,
    visible: () => null,
    W: () => 60,
    liveEnd: () => NOWM,
}
const src = demo('northwind', new URLSearchParams(), hooks)
const now = src.now()
const H = 3600000
const agentShape = union(...golden('snapshot').agents, golden('agent').agent)
const cases = [
    ['home', () => src.home(), golden('home')],
    ['snapshot', () => src.snapshot(null), { ...golden('snapshot'), agents: [agentShape] }],
    [
        'snapshot in the past',
        () => src.snapshot(now - 20 * H),
        { ...golden('snapshot'), agents: [agentShape] },
    ],
    [
        'timeline',
        () => src.timeline(),
        {
            ...golden('timeline'),
            agents: golden('timeline').agents.map((t) => ({ ...t, agent: agentShape })),
        },
    ],
    ['activity', () => src.activity(now - 24 * H, now), golden('activity')],
    ['samples', () => src.samples(now - H, now, 24), golden('samples')],
    ['agent', () => src.agent('invs', now - H, now), { ...golden('agent'), agent: agentShape }],
    ['capacity', () => src.capacity('mini64'), golden('capacity')],
]
for (const [name, get, want] of cases)
    test(`the example ${name} holds only the contract's fields`, async () => {
        const out = []
        within(await get(), want, name, out)
        assert.deepEqual(out, [])
    })

test('the golden files are what this test reads: a planted field is caught', () => {
    const out = []
    within({ agents: [{ name: 'x', notInContract: 1 }] }, { agents: [agentShape] }, 's', out)
    assert.deepEqual(out, ['s.agents[].notInContract is not in the contract'])
})
