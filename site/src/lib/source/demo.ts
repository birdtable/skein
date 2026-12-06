// The example data as a source (?demo=1): the reference's world (demo-world.ts), answered in
// the contract's shapes, so the page runs the same code on it as on the server's answers.
// The world counts minutes from 30 days before its "now"; the contract is RFC 3339. What the
// world holds in the reference's own fields is put in the contract's fields here, and the
// page's mirror (mirror.ts) takes it back out; test/mirror.test.mjs holds the round trip to
// the world, and test/contract.test.mjs every shape to the golden files.

import type { Source } from '../sources'
import type * as C from '../types'
import { world, type Hooks } from './demo-world'
import { agentShapes } from './demo-agent'
import { timeShapes } from './demo-time'
import { homeShapes } from './demo-home'

/* The world is the reference's JavaScript, untyped. */
export type WA = any

export const WORD: Record<string, string> = {
    working: 'working',
    waiting: 'waiting on you',
    idle: 'idle',
    starting: 'starting',
    queued: 'queued',
    standing: 'standing down',
    held: 'held by you',
    asleep: 'asleep',
    exited: 'exited',
    crashed: 'stopped unexpectedly',
    done: 'done',
    unknown: 'unknown',
    notstarted: 'not started',
}
const WHY: Record<string, string> = {
    waiting: 'ask',
    idle: 'rest',
    standing: 'stand',
    starting: 'start',
    queued: 'queue',
    held: 'hold',
    crashed: 'crash',
}
const DOWS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']

/** What each shape builder reads: the world, the page's hooks and the world's units. */
export interface Ctx {
    w: WA
    hooks: Hooks
    iso: (m: number) => string
    toM: (t: number) => number
    nowM: () => number
    id: (name: string) => string
    why: (a: WA, s: string) => string | undefined
    weekly: (s: string) => string
}

export function demo(project: string, query: URLSearchParams, page: Hooks): Source {
    const q = new URLSearchParams(query)
    q.set('project', project)
    // the page knows which agents it shows; before it has drawn them, or on the home, which
    // draws none, the world does, by the page's own rule (present.ts): its state as last
    // reported, from its history where it lives and goes, and an agent that isn't running is a
    // line in its box, not a bird, unless it is a lead, the hub or the steward
    const OFF = new Set(['exited', 'queued', 'paused', 'notstarted', 'done'])
    const present = (a: WA): boolean => {
        const s = a.life ? w.stateAt(a, w.NOWM) : a.s
        const always = a.role === 'lead' || a.role === 'hub' || a.role === 'oversight' || a.big
        return s !== null && (always || !OFF.has(s))
    }
    const hooks: Hooks = {
        ...page,
        visible: (id) => page.visible(id) ?? present(w.byId[id]),
    }
    const w: WA = world(q, hooks)
    const NOWDATE: number = w.NOWDATE.getTime()
    const iso = (m: number): string => new Date(NOWDATE + (m - w.NOWM) * 60000).toISOString()
    const toM = (t: number): number => Math.round((t - NOWDATE) / 60000) + w.NOWM
    const nowM = (): number => Math.max(w.NOWM, w.mm(w.clock()))
    const id = (name: string): string =>
        name === 'operator' ? 'operator' : (w.byName[name]?.id ?? name)
    const why = (a: WA, s: string): string | undefined =>
        (WHY[s] ? a[WHY[s] as string] : undefined) || undefined
    const ok = <T>(f: () => T): Promise<T> => {
        try {
            return Promise.resolve(f())
        } catch (e) {
            return Promise.reject(e instanceof Error ? e : new Error(String(e)))
        }
    }
    // 'Tue 02:00' as the next such time after now
    const weekly = (s: string): string => {
        const [d, t] = s.split(' ')
        const [h, mi] = (t ?? '0:0').split(':').map(Number)
        const x = new Date(w.now.getTime())
        x.setHours(h ?? 0, mi ?? 0, 0, 0)
        while (DOWS[x.getDay()] !== d || x.getTime() <= w.now.getTime()) x.setDate(x.getDate() + 1)
        return x.toISOString()
    }

    const x: Ctx = { w, hooks, iso, toM, nowM, id, why, weekly }
    const { agent } = agentShapes(x)
    const { snapshot, timeline, activity, samples } = timeShapes(x)
    const { home, capacity } = homeShapes(x)
    function detail(name: string, from: number, to: number): C.AgentDetail {
        const a = w.byId[name]
        if (!a || a.out) throw new Error(`404 Not Found: no agent called ${name}`)
        const t = toM(to)
        const st = w.STEPS[a.id]
        const steps = hooks.past()
            ? st
                ? [0, 3, 6, 9].map((i) => ({
                      at: iso(Math.max(0, t - i)),
                      tool: st[(t - i + 40) % st.length][0],
                      target: st[(t - i + 40) % st.length][1],
                      ok: null,
                      millis: null,
                  }))
                : []
            : a.log.map((l: WA) => ({
                  at: iso(w.mm(l.t)),
                  tool: l.tool,
                  target: l.d,
                  ok: null,
                  millis: null,
              }))
        return {
            schema: 1,
            project: w.PROJ,
            from: iso(toM(from)),
            to: iso(t),
            agent: agent(a),
            steps,
            lifecycle: [],
            tokens: { window: null, today: null, buckets: [], source: 'transcript' },
            leftOff: a.nowline ? { text: a.nowline, at: iso(t), source: 'git' } : null,
            messages: [],
            mcp: [],
            background: [],
            process: [],
            unread: [],
        }
    }
    const known = (): boolean => w.A.length > 0 || w.PROJ === 'northwind'

    return {
        demo: true,
        now: () => w.now.getTime(),
        home: () => ok(home),
        registry: () =>
            ok(() => {
                const h = home()
                return {
                    schema: 1,
                    projects: h.projects.map((p) => ({
                        name: p.name,
                        path: p.path,
                        status: p.status,
                    })),
                    machine: {
                        cap: h.machine.cap,
                        config: h.machine.config,
                        configFile: h.machine.configFile,
                        memory: h.machine.usedBytes != null,
                        cpu: h.machine.cpuPct != null,
                        accounts: h.accounts.map((a) => a.name),
                    },
                }
            }),
        snapshot: (at) =>
            known()
                ? ok(() => snapshot(at))
                : Promise.reject(new Error(`404 Not Found: no project called ${project}`)),
        timeline: () => ok(timeline),
        activity: (from, to) => ok(() => activity(from, to)),
        samples: (from, to, points) => ok(() => samples(from, to, points)),
        agent: (name, from, to) => ok(() => detail(name, from, to)),
        capacity: (profile) => ok(() => capacity(profile)),
        // every tick, as /api/v1/events would: what changed, and the ticker's line
        events(cb, status) {
            status('live')
            const reduced = matchMedia('(prefers-reduced-motion: reduce)').matches
            const iv = setInterval(
                () => {
                    const told: string[] = w.live()
                    if (hooks.past()) return
                    cb({
                        schema: 1,
                        project: w.PROJ,
                        at: new Date(w.now.getTime()).toISOString(),
                        what: 'snapshot',
                        ...(told.length ? { note: told.join('\n') } : {}),
                    })
                },
                reduced ? 6000 : 2000,
            )
            return () => clearInterval(iv)
        },
    }
}
