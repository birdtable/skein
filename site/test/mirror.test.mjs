// The round trip the page makes on ?demo=1: the reference's world, answered in the contract's
// shapes (src/lib/source/demo.ts), and taken back into the design's form (src/lib/mirror.ts),
// is the world the reference draws from, field for field. A field lost on the way would draw
// differently from the approved design; make parity shows where, this says which field.

import assert from 'node:assert/strict'
import { test } from 'node:test'

import { world } from '../src/lib/source/demo-world.ts'
import { demo } from '../src/lib/source/demo.ts'
import { mirror } from '../src/lib/mirror.ts'
import { setNow } from '../src/lib/time.ts'
import { keyShown } from '../src/lib/key.ts'
import { readFileSync } from 'node:fs'

// the same random numbers for the world the test keeps and the one the source makes
const seeded = () => {
    let t = 20261021
    Math.random = () => {
        t = (t + 0x6d2b79f5) >>> 0
        let r = Math.imul(t ^ (t >>> 15), 1 | t)
        r = (r + Math.imul(r ^ (r >>> 7), 61 | r)) ^ r
        return ((r ^ (r >>> 14)) >>> 0) / 4294967296
    }
}
const NOWM = 30 * 1440
const hooks = {
    xOf: () => null,
    past: () => false,
    T: () => NOWM,
    visible: () => null,
    W: () => 60,
    liveEnd: () => NOWM,
}
const q = new URLSearchParams()
q.set('project', 'northwind')
seeded()
// visible as the reference's present() has it: the state last reported, and an agent that isn't
// running is a line in its box, not a bird, unless it is a lead, the hub or the steward
const OFF = new Set(['exited', 'queued', 'paused', 'notstarted', 'done'])
const present = (a) => {
    const s = a.life ? w.stateAt(a, NOWM) : a.s
    return s !== null && (['lead', 'hub', 'oversight'].includes(a.role) || a.big || !OFF.has(s))
}
const w = world(q, { ...hooks, visible: (id) => present(w.byId[id]) })
seeded()
const src = demo('northwind', new URLSearchParams(), hooks)
const at = (m) => w.NOWDATE.getTime() + (m - NOWM) * 60000

setNow(src.now(), () => src.now())
const end = NOWM
const from = end - 60
const [home, snap, timeline, msgs, win, s24, s30, cap] = await Promise.all([
    src.home(),
    src.snapshot(null),
    src.timeline(),
    src.activity(at(0), src.now() + 60000),
    src.activity(at(from), at(end)),
    src.samples(at(from), at(end), 24),
    src.samples(at(from), at(end), 30),
    src.capacity('mini64'),
])
const m = mirror({
    project: 'northwind',
    home,
    snap,
    timeline,
    msgs,
    win,
    samples: [s24, s30],
    cap,
    nowMs: src.now(),
    loadedAt: src.now(),
})
const byId = Object.fromEntries(m.A.map((a) => [a.id, a]))
const near = (a, b) => Math.abs(a - b) < 1e-6

test('every agent comes back with what the design draws of it', () => {
    assert.deepEqual(
        m.A.map((a) => a.id),
        w.A.map((a) => a.id),
    )
    const FIELDS =
        'n role team up s ctx lim cmp ticket model wt ttl kind throw big ask stand start queue hold crash'.split(
            ' ',
        )
    for (const a of w.A) {
        const b = byId[a.id]
        for (const f of FIELDS)
            assert.deepEqual(b[f], a[f] ?? (f === 'acct' ? '—' : undefined), `${a.id}.${f}`)
        assert.equal(b.acct, a.acct, `${a.id}.acct`)
        assert.equal(b.sid, a.sid ?? '—', `${a.id}.sid`)
        assert.deepEqual(b.plan, a.plan, `${a.id}.plan`)
        assert.deepEqual([...b.hctx], [...a.hctx], `${a.id}.hctx`)
        if (a.life) continue
        assert.deepEqual(b.hist, a.hist, `${a.id}.hist`)
        assert.deepEqual(b.step, a.step, `${a.id}.step`)
        if (a.step) assert.equal(b.stepSince, a.stepSince, `${a.id}.stepSince`)
        if (a.s === 'idle' || a.s === 'waiting') assert.equal(b.since, a.since, `${a.id}.since`)
        if (['exited', 'crashed', 'done'].includes(a.s)) assert.equal(b.at, a.at, `${a.id}.at`)
        assert.ok(near(b.w, a.w) && near(b.rr, a.rr), `${a.id} tokens`)
    }
})

test('the tables beside the agents come back whole', () => {
    for (const k of [
        'ASG',
        'CARD',
        'SUBS',
        'SHELLS',
        'WF',
        'PORTS',
        'LANES',
        'HISTEV',
        'PAUSES',
        'GAPS',
        'PROFILES',
    ]) {
        const want = JSON.parse(JSON.stringify(k === 'LANES' ? w.LANES : w[k]))
        assert.deepEqual(JSON.parse(JSON.stringify(m[k])), want, k)
    }
    const owns = Object.fromEntries(Object.entries(w.OWNS).filter(([id]) => byId[id]))
    assert.deepEqual(m.OWNS, owns, 'OWNS')
    const ann = JSON.parse(JSON.stringify(w.ANN, (k, v) => (v === Infinity ? null : v)))
    assert.deepEqual(
        JSON.parse(JSON.stringify(m.ANN, (k, v) => (v === Infinity ? null : v))),
        ann,
        'ANN',
    )
    assert.deepEqual(m.MACHINE, w.MACHINE)
    assert.deepEqual(
        m.ACCTS.map(({ raw, ...x }) => x),
        w.ACCTS.map((x) => ({
            n: x.n,
            h5: x.h5,
            wk: x.wk,
            r5: x.r5,
            rw: x.rw,
            active: !!x.active,
            // the scoped week the answer says binds comes back as the design's own (#3384)
            sc: x.sc,
        })),
    )
    assert.deepEqual(
        m.OUT.map((o) => [o.id, o.n, o.kind, o.wt, o.sid, o.project]),
        w.OUT.map((o) => [o.id, o.n, o.kind, o.wt, o.sid, o.project]),
    )
})

test('every message comes back, in order, with its provenance and its cost', () => {
    assert.equal(m.MSG.length, w.MSG.length)
    w.MSG.forEach((x, i) => {
        const y = m.MSG[i]
        assert.deepEqual(
            [y.m, y.t, y.f, y.to, y.s, y.x, !!y.side, !!y.out, y.cost, y.pv],
            [x.m, x.t, x.f, x.to, x.s, x.x, !!x.side, !!x.out, x.cost, w.pvOf(x)],
            `message ${i}`,
        )
    })
})

test("the window's MCP calls, tokens and samples are the reference's own", () => {
    for (const a of w.A) {
        const want = w.mcpIn(a.id, from, end)
        assert.deepEqual(m.MCPWIN[a.id] ?? [], JSON.parse(JSON.stringify(want)), `${a.id} mcp`)
        for (const n of [24, 30])
            for (let i = 0; i < n; i++) {
                const p = Math.round(from + ((end - from) * i) / (n - 1))
                const r = w.resAt(a, p)
                const s = m.SAMPLES[a.id].get(p)
                assert.deepEqual([s.cpu, s.mem, s.n], [r.cpu, r.mem, r.n], `${a.id} sample at ${p}`)
                assert.deepEqual(
                    s.procs.map((x) => [x.name, x.kind, x.mem, x.cpu, x.children]),
                    r.procs.map((x) => [x.name, x.kind, x.mem, x.cpu, x.children]),
                )
            }
    }
    assert.deepEqual(
        m.DUPS,
        JSON.parse(
            JSON.stringify(w.mcpDup().map(({ n, count, mb, save }) => ({ n, count, mb, save }))),
        ),
    )
})

test("the home's projects, needs and planner are the reference's", () => {
    const ps = w.projects()
    assert.deepEqual(
        m.PROJECTS.map((p) => [
            p.id,
            p.phase,
            p.total,
            p.run,
            p.work,
            p.needs,
            p.failed,
            p.spark,
            p.acct,
            p.mem,
            p.memP95,
            p.cpu,
            p.last,
        ]),
        ps.map((p) => [
            p.id,
            p.phase,
            p.total,
            p.run,
            p.work,
            p.needs,
            p.failed,
            p.spark,
            p.acct,
            p.mem,
            p.memP95,
            p.cpu,
            p.last,
        ]),
    )
    const rs = w.roleStats()
    for (const [k, v] of Object.entries(rs)) assert.deepEqual(m.ROLES[k], v, `role ${k}`)
})

// A context whose limit nobody read (0) is unread, so no share of it is drawn: the
// second live trial's page said "Close to compaction: hub Infinity%" from a used count
// over a limit of 0.
test('a context with no limit read is unread, never a share', () => {
    const one = structuredClone(snap)
    const g = one.agents.find((a) => a.context?.used != null)
    assert.ok(g, 'the demo has an agent with a context read')
    g.context.limit = 0
    const m0 = mirror({
        project: 'northwind',
        home,
        snap: one,
        timeline,
        msgs,
        win,
        samples: [s24, s30],
        cap,
        nowMs: src.now(),
        loadedAt: src.now(),
    })
    const a = m0.A.find((x) => x.id === g.name)
    assert.equal(a.ctxU, true, `${g.name}.ctxU`)
    assert.equal(byId[a.id].ctxU, undefined, 'the same agent with its limit read is read')
})

// The designer's pass found the page said "e2e exited · since undefined" for an
// agent the snapshot served with no since. A time not served is left out, and an idle agent's
// minutes are unread, never 0.
test('a since the snapshot did not serve is no time at all', () => {
    const one = structuredClone(snap)
    const ex = one.agents.find((a) => a.state === 'exited'),
        idle = one.agents.find((a) => a.state === 'idle')
    assert.ok(ex && idle, 'the demo has an exited agent and an idle one')
    ex.since = null
    idle.since = null
    const m0 = mirror({
        project: 'northwind',
        home,
        snap: one,
        timeline,
        msgs,
        win,
        samples: [s24, s30],
        cap,
        nowMs: src.now(),
        loadedAt: src.now(),
    })
    assert.equal(m0.A.find((x) => x.id === ex.name).at, undefined, `${ex.name}.at`)
    assert.equal(m0.A.find((x) => x.id === idle.name).since, undefined, `${idle.name}.since`)
})

// The snapshot's now runs 20 s a tick, so a since 35 min 40 s ago was rounded to 36 min,
// where the reference, and the page for every other state, counts whole minutes: 35.
test('a since counts whole minutes, as the reference does', () => {
    const one = structuredClone(snap)
    const gs = one.agents.filter((a) => ['idle', 'waiting', 'queued'].includes(a.state))
    assert.ok(gs.length, 'the demo has an idle, waiting or queued agent')
    for (const g of gs) g.since = new Date(src.now() - (35 * 60 + 40) * 1000).toISOString()
    const m0 = mirror({
        project: 'northwind',
        home,
        snap: one,
        timeline,
        msgs,
        win,
        samples: [s24, s30],
        cap,
        nowMs: src.now(),
        loadedAt: src.now(),
    })
    for (const g of gs) assert.equal(m0.A.find((x) => x.id === g.name).since, 35, `${g.name}.since`)
})

// the window as the page reads it (traffic.ts's inWin): the minutes after from up to end
const within = (lo, hi) => (x) => x.m <= hi && x.m > lo

test('the Traffic key shows only beside a message the window holds (#180 item 1)', () => {
    const first = Math.min(...m.MSG.map((x) => x.m))
    assert.ok(m.MSG.some(within(from, end)), "the demo's last hour holds no message to draw")
    assert.equal(
        keyShown(true, m.MSG, within(from, end)),
        true,
        'demo: messages on over a window with one',
    )
    assert.equal(keyShown(false, m.MSG, within(from, end)), false, 'demo: messages off')
    assert.equal(
        keyShown(true, m.MSG, within(first - 60, first - 1)),
        false,
        'demo: a window before the first message',
    )
    // a real answer whose window holds no message, or whose activity could not be read
    for (const [what, activity] of [
        ['no message', { ...win, messages: [] }],
        ['activity unread', null],
    ]) {
        const real = mirror({
            project: 'northwind',
            home,
            snap,
            timeline,
            msgs: activity,
            win: activity,
            samples: [s24, s30],
            cap,
            nowMs: src.now(),
            loadedAt: src.now(),
        })
        assert.equal(keyShown(true, real.MSG, within(from, end)), false, `real mode, ${what}`)
    }
    // the page sets the key through the rule alone: list.ts cannot load outside a page
    const list = readFileSync(new URL('../src/lib/list.ts', import.meta.url), 'utf8')
    assert.match(
        list,
        /\.hidden = !keyShown\(V\.showMsgs, MSG, inWin\)/,
        'list.ts sets the key by keyShown',
    )
    assert.doesNotMatch(list, /'tkey'\)\.hidden/, 'list.ts sets the key some other way too')
})
