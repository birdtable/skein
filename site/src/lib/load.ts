import { arr } from './html'
// What the page reads, and when: everything once at the start, the window's answers when the
// window or T moves (moment), and everything that changes on each change the source reports.
// Each answer goes through mirror.ts into world.ts; an answer older than one already applied is
// dropped, so a slow read never draws over a newer one.

import type { Source } from './sources'
import { open } from './sources'
import type * as C from './types'
import { V, got } from './state'
import { mclock, msOf, setNow, toM } from './time'
import { mirror, update, windowOf, type Answers } from './mirror'
import { HOME, byId, setPart, setWorld, type World } from './world'
import { liveEnd, visible } from './common'
import { W } from './traffic'
import { again, forget } from './again'

export { backoff } from './again'

let src: Source
/** The source the page reads (reread.ts). */
export const source = (): Source => src
/** The answers the page holds (reread.ts). */
export const ans: Answers = {
    project: '',
    home: null,
    registry: null,
    snap: null,
    timeline: null,
    msgs: null,
    win: null,
    samples: [],
    cap: null,
    nowMs: 0,
    loadedAt: 0,
    details: {},
}
/** Why each read failed, by what was read; empty when all were read. */
export const errors: Record<string, string> = {}
export const quiet = <T>(what: string, p: Promise<T>): Promise<T | null> =>
    p.then(
        (v) => {
            delete errors[what]
            return v
        },
        (e: unknown) => {
            errors[what] = e instanceof Error ? e.message : String(e)
            return null
        },
    )

/** What a request that came after the first view brought, by name: the page applies it. */
let late: (what: string) => void = () => {}
export const onLate = (f: (what: string) => void): void => {
    late = f
}
// one request of the first view's: its state in got, the 10-second note, the answer kept
function ask<T>(what: string, run: () => Promise<T>, keep: (v: T) => void): Promise<void> {
    got[what] = 'pending'
    const slow = setTimeout(() => {
        if (got[what] !== 'pending') return
        got[what] = 'slow'
        late(what)
    }, 10000)
    return run().then(
        (v) => {
            clearTimeout(slow)
            keep(v)
            got[what] = 'ok'
            forget(what)
        },
        (e: unknown) => {
            clearTimeout(slow)
            got[what] = e instanceof Error ? e.message : String(e)
            again(what, retry)
        },
    )
}
const RUNS: Record<string, () => Promise<void>> = {}

/** Opens the source and asks for everything the first view draws, each request on its own.
 *  It returns when the page's own answer is in (the home's, or the project's snapshot), or,
 *  on the example data, when all are; the rest arrive through onLate. */
export async function first(): Promise<void> {
    src = open(V.root, V.project, V.demo ? V.query : null, {
        xOf: (id) => byId[id]?.x ?? null,
        past: () => V.past,
        T: () => V.scrubM,
        visible: (id) => (byId[id]?.g ? visible(byId[id]) : (null as unknown as boolean)),
        W: () => W(),
        liveEnd: () => liveEnd(),
    })
    const now = src.now()
    setNow(now, () => src.now())
    ans.project = V.project
    ans.demo = V.demo
    ans.loadedAt = now
    RUNS['home'] = () =>
        ask(
            'home',
            () => src.home(),
            (v) => (ans.home = v),
        )
    if (!V.project)
        RUNS['registry'] = () =>
            ask(
                'registry',
                () => src.registry(),
                (v) => (ans.registry = v),
            )
    RUNS['capacity'] = () =>
        ask(
            'capacity',
            () => src.capacity(V.demo ? V.profile : profile),
            (v) => (ans.cap = v),
        )
    if (V.project) {
        RUNS['snapshot'] = () =>
            ask(
                'snapshot',
                () => src.snapshot(null),
                (v) => (ans.snap = v),
            )
        RUNS['timeline'] = () =>
            ask(
                'timeline',
                () => src.timeline(),
                (v) => (ans.timeline = v),
            )
        RUNS['msgs'] = () =>
            ask(
                'msgs',
                () => src.activity(msOf(0), src.now() + 60000),
                (v) => (ans.msgs = v),
            )
        RUNS['window'] = () =>
            ask(
                'window',
                () => windowed(true),
                (v) => Object.assign(ans, v),
            )
    }
    const runs = Object.fromEntries(Object.entries(RUNS).map(([k, f]) => [k, f()]))
    const anchor = V.project ? 'snapshot' : 'home'
    // the registry's names are drawn the moment they are in, before the home's own answer
    if (!V.demo && runs['registry']) void runs['registry'].then(() => late('registry'))
    if (V.demo) await Promise.all(Object.values(runs))
    else await runs[anchor]
    ans.nowMs = src.now()
    setWorld(mirror(ans))
    if (!V.demo)
        for (const [k, p] of Object.entries(runs))
            if (k !== anchor && k !== 'registry')
                void p.then(() => {
                    ans.nowMs = src.now()
                    late(k)
                })
}

/** Asks again for what a region failed to read (its Retry). */
export function retry(what: string): void {
    const run = RUNS[what]
    if (!run) return
    forget(what, true)
    void run().then(() => {
        ans.nowMs = src.now()
        late(what)
    })
    late(what)
}
// the profile the real home's planner asks for: machine.toml's first until one is picked
let profile = ''
/** Asks the planner again for another of machine.toml's profiles. */
export function capacityFor(p: string): void {
    profile = p
    retry('capacity')
}
// what each request of the first view's moves of the world, when it comes in after it
const PARTS: Record<string, (keyof World)[]> = {
    home: ['ACCTS', 'PROJECTS', 'HOMENEEDS', 'CPUSERIES', 'MACHINE', 'RAWHOME'],
    capacity: ['ROLES', 'MIX', 'DUPS', 'RAWCAP', 'PROFILES'],
    msgs: ['MSG'],
    window: ['MCPWIN', 'TOKWIN', 'SAMPLES'],
}
/** Applies a request that came in after the first view: the tables it moves. */
export function applyLate(what: string): void {
    const keys = PARTS[what]
    if (!keys) return
    ans.nowMs = src.now()
    setPart(mirror(ans), keys)
}
/** The world again from every answer in, for an answer that changes who is drawn. */
export function rebuilt(): void {
    ans.nowMs = src.now()
    setWorld(mirror(ans))
}

// the answers for the window [T − W, T]: its MCP calls and tokens, and the samples the views draw
export async function windowed(strict = false): Promise<Pick<Answers, 'win' | 'samples'>> {
    const end = liveEnd()
    const from = Math.max(0, end - W())
    const q = <T>(what: string, p: Promise<T>): Promise<T | null> => (strict ? p : quiet(what, p))
    const [win, s24, s30] = await Promise.all([
        q('activity', src.activity(msOf(end - W()), msOf(end))),
        q('samples', src.samples(msOf(from), msOf(end), 24)),
        q('samples', src.samples(msOf(from), msOf(end), 30)),
    ])
    return { win, samples: [s24, s30].filter((s): s is C.Samples => !!s) }
}

let seq = 0
/** A new read: the newer of two reads is the one applied. */
export const bump = (): number => ++seq
/** Whether read n is still the newest. */
export const newest = (n: number): boolean => n === seq
let redraw: () => void = () => {}
let panelOnly: () => void = () => {}
/** What to call when an answer read after the first view has been applied: everything it
 *  can move, or, for a selection, only the panel and the list. */
export const onRedraw = (f: () => void, panel: () => void): void => {
    redraw = f
    panelOnly = panel
}

/** Reads what the window and T show: the window's answers, and in replay the moment's own. */
export async function moment(all = true): Promise<void> {
    if (!src || HOME || !V.project) return
    const n = bump()
    const at = V.past ? V.scrubM : null
    const [w, snap, det] = await Promise.all([
        windowed(),
        at != null ? quiet('snapshot', src.snapshot(msOf(at))) : Promise.resolve(null),
        detail(),
    ])
    if (!newest(n)) return
    Object.assign(ans, w)
    const part = { MCPWIN: {}, TOKWIN: {}, SAMPLES: {} } as World
    windowOf(ans, part)
    setPart(part, ['MCPWIN', 'TOKWIN', 'SAMPLES'])
    if (snap && V.past) pastOf(snap)
    if (det) logOf(det)
    if (all) redraw()
    else panelOnly()
}

// the agent the panel shows: its steps, and in replay its steps at T
export function detail(): Promise<C.AgentDetail | null> {
    const id = V.selected
    if (!id || !byId[id] || byId[id].out) return Promise.resolve(null)
    const end = liveEnd()
    return quiet('agent', src.agent(id, msOf(end - W()), msOf(end)))
}
export function logOf(d: C.AgentDetail): void {
    const a = byId[d.agent.name]
    if (!a) return
    if (!V.past) served(d)
    const steps = arr(d.steps).map((s) => ({
        t: mclock(toM(s.at) ?? 0),
        tool: s.tool,
        d: s.target ?? '',
        fresh: Date.parse(s.at) >= ans.loadedAt,
    }))
    if (V.past) a.pastLog = steps
    else {
        a.log = steps
        a.nowline = d.leftOff?.text
    }
}
// An agent's own answer, live: kept, and what it serves that the window's answers do not (its
// messages, MCP calls and processes) moved into the world the views draw from.
function served(d: C.AgentDetail): void {
    ;(ans.details ??= {})[d.agent.name] = d
    ans.nowMs = src.now()
    const next = mirror(ans)
    for (const n of next.A) {
        const a = byId[n.id]
        if (a && !a.life) update(a, n)
    }
    setPart(next, ['MSG', 'MCPWIN'])
}
// the moment at T: the step each working agent was on, its turns and its network
function pastOf(s: C.Snapshot): void {
    for (const g of arr(s.agents)) {
        const a = byId[g.name]
        if (!a) continue
        if (g.doing) a.step = [g.doing.tool, g.doing.target ?? '']
        a.histPast = g.turns
        a.net = g.netKBps ?? undefined
    }
}
