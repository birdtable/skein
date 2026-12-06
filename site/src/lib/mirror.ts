import { arr } from './html'
// The contract's answers taken back into the form the approved design draws from (world.ts):
// minutes for times, the design's state keys for the contract's words, thousands of tokens,
// MB. Pure: it reads only what it is given, so test/mirror.test.mjs runs it on the example
// data and holds it to the design's own world, field for field.

import type * as C from './types'
import type { Ag, World } from './world'
import { clockAt, mclock, msAt, toM } from './time'
import { boxOf, fill, home } from './mirror-parts'
import { ambiguous, mcpOf, messagesOf, nowOf, windowOf } from './mirror-served'

export { windowOf }
const MB = 1 << 20
/** The contract's state words, as the design's keys. */
export const KEY: Record<string, string> = {
    working: 'working',
    'waiting on you': 'waiting',
    idle: 'idle',
    starting: 'starting',
    queued: 'queued',
    'standing down': 'standing',
    'held by you': 'held',
    asleep: 'asleep',
    exited: 'exited',
    'stopped unexpectedly': 'crashed',
    done: 'done',
    unknown: 'unknown',
    'not started': 'notstarted',
}
/** Which of the design's fields carries the reason for a state: idle's, a stand-down unread. */
export const WHY: Record<string, string> = {
    waiting: 'ask',
    idle: 'rest',
    standing: 'stand',
    starting: 'start',
    queued: 'queue',
    held: 'hold',
    crashed: 'crash',
}
const key = (w: string | null): string | null => (w == null ? null : (KEY[w] ?? 'unknown'))
const m0 = (t: string | null | undefined): number => toM(t) ?? 0

export interface Answers {
    project: string
    home: C.Home | null
    /** The registry's names, which the home draws while its own answer reads. */
    registry?: C.Registry | null
    snap: C.Snapshot | null
    timeline: C.Timeline | null
    msgs: C.Activity | null
    win: C.Activity | null
    samples: C.Samples[]
    cap: C.Capacity | null
    nowMs: number
    loadedAt: number
    /** Each agent's own answer (/agents/<name>) the page has read live, by name: its messages,
     *  MCP calls and processes, which the page draws while /activity and /samples are not
     *  served. */
    details?: Record<string, C.AgentDetail>
    /** The example data: its project is northwind when none is named. */
    demo?: boolean
}

/** One agent of the contract in the design's form; base is what the timeline said of it, and d
 *  its own answer when the page has read it. */
export function agentOf(g: C.Agent, base: Ag | undefined, nowMs: number, d?: C.AgentDetail): Ag {
    const a: Ag = base ?? {}
    const s = key(g.state) ?? 'unknown'
    a.id = g.name
    a.n = g.title ?? g.name
    a.kind = g.kind === 'throwaway' ? g.role : undefined
    a.throw = g.kind === 'throwaway' || undefined
    a.role = a.throw ? `throwaway ${g.role}` : g.role
    // the hub stands above the teams, as the design draws it, whatever team the roster gives it
    a.team = g.role === 'hub' ? 'hub' : (g.team ?? '—')
    a.upId = g.reportsTo
    a.s = s
    for (const k of Object.values(WHY)) delete a[k]
    if (g.why && WHY[s]) a[WHY[s] as string] = g.why
    const since = toM(g.since)
    // a since the snapshot didn't serve is unread, never 0 min (R5); a queued agent's is when its
    // hold began, the List's For (the designer); whole minutes, as the reference counts
    if ((s === 'idle' || s === 'waiting' || s === 'queued') && since != null)
        a.since = Math.floor((nowMs - (msAt(g.since) ?? nowMs)) / 60000)
    else delete a.since
    if (['exited', 'crashed', 'done'].includes(s) && since != null) a.at = mclock(since)
    else delete a.at
    a.ticket = g.task ?? '—'
    a.model = g.model ?? '—'
    a.acct = g.account ?? '—'
    a.limit = g.heldByLimit || undefined
    a.lim = g.context ? g.context.limit / 1000 : 0
    // in whole thousands, as the page writes it: "217k of 300k"
    a.ctx = g.context?.used != null ? Math.round(g.context.used / 1000) : 0
    a.cmp = g.context?.compactions ?? 0
    a.w = g.today ? g.today.output / 1e6 : 0
    a.wUnread = !g.today
    a.rr = g.today ? g.today.cacheRead / 1e6 : 0
    // the heartbeat's line, or none: an unread line is the dash, never a line of zeros (R5)
    a.hist = g.turns ?? undefined
    a.big = g.role === 'hub' || undefined
    // an empty path is no path: the row is left out, never drawn blank
    a.wt = g.readOnly ? 'read-only' : g.git?.path || '—'
    a.sid = g.session ?? '—'
    a.ws = g.open.superset ?? undefined
    a.ttl = clockAt(g.stopsBy, undefined)
    if (g.doing) {
        a.step = [g.doing.tool, g.doing.target ?? '']
        a.stepSince = Math.max(0, Math.round((nowMs - (msAt(g.doing.since) ?? nowMs)) / 60000))
    } else {
        a.step = undefined
        a.stepSince = undefined
    }
    // the newest call while none is in flight: how long ago it began, never a duration
    const ago = Math.max(0, Math.round((nowMs - (msAt(g.last?.since) ?? nowMs)) / 60000))
    a.lastStep = g.last ? [g.last.tool, ago] : undefined
    // the disk and network figures are not served: unread, their stats are not drawn
    a.diskMB = g.diskBytes != null ? g.diskBytes / MB : undefined
    a.net = g.netKBps ?? undefined
    // R5: a number nobody read is drawn as the dash, never as 0; a share
    // of a limit nobody read is no share (Infinity%)
    a.ctxU = g.context?.used == null || !g.context?.limit || undefined
    a.tokU = !g.today || undefined
    // what runs beside it, unread with no transcript: the fleet's count says nothing of it
    a.bgU = !g.background || undefined
    a.cardUrl = g.card?.url ?? null
    a.unpushed = g.git?.unpushed ?? null
    // the branch and whether its work is saved, the R3 fact
    a.branch = g.git?.branch || undefined
    a.dirty = g.git ? g.git.dirty : undefined
    // the settings that changed since it started, which apply at its next start
    a.drift = g.config?.changed && arr(g.config.fields).length ? arr(g.config.fields) : undefined
    a.nowRes = nowOf(g, d)
    // its own answer is in: its messages are told even while the window's are not served
    a.detail = d ? true : undefined
    a.log = a.log ?? []
    return a
}

/** The whole world from the answers the page holds. */
export function mirror(x: Answers): World {
    const w: World = {
        PROJ: x.project || (x.demo !== false ? 'northwind' : ''),
        HOME: x.project === '',
        known: !!x.snap,
        A: [],
        OUT: [],
        LANES: [],
        MSG: [],
        ACCTS: [],
        ASG: {},
        CARD: {},
        OWNS: {},
        SUBS: {},
        SHELLS: {},
        WF: {},
        ANN: {},
        PORTS: {},
        MCPWIN: {},
        HISTEV: [],
        LIVEEV: [],
        PAUSES: [],
        GAPS: [],
        MACHINE: { ramGB: 0, cores: 0, osGB: 0, swapGB: 0 },
        PROFILES: [],
        PROJECTS: [],
        HOMENEEDS: [],
        CPUSERIES: [],
        ROLES: {},
        MIX: null,
        DUPS: [],
        RAWHOME: null,
        RAWCAP: null,
        RAWSNAP: x.snap,
        SAMPLES: {},
        TOKWIN: {},
        SNAPMCP: [],
    }
    const live = new Map(arr(x.snap?.agents).map((g) => [g.name, g]))
    // without a timeline (a server that has none), each agent has only its state since now
    const tl: C.AgentTimeline[] =
        x.timeline?.agents ??
        arr(x.snap?.agents).map((g) => ({
            agent: g,
            states: [{ at: g.since ?? '', state: g.state }],
            context: [],
        }))
    // a subagent is drawn as its parent's background work, not as an agent of its own
    for (const t of tl.filter((t) => t.agent.kind !== 'subagent')) {
        const g = live.get(t.agent.name) ?? t.agent
        const a = agentOf(g, undefined, x.nowMs, x.details?.[g.name])
        a.plan = arr(t.states).map((s) => [toM(s.at) ?? 0, key(s.state)])
        a.hctx = ctxOf(arr(t.context), a.ctx)
        if (!live.has(g.name)) {
            a.life = true
            a.hist = undefined
            a.log = []
        }
        w.A.push(a)
        fill(w, g)
    }
    // the parent's title, as the design names whom an agent reports to
    const title = new Map(w.A.map((a) => [a.id, a.n]))
    w.A.forEach((a) => (a.up = a.upId === 'operator' ? 'operator' : (title.get(a.upId) ?? a.upId)))
    for (const o of arr(x.snap?.outside)) {
        w.OUT.push({
            id: o.label,
            n: o.project && o.agent ? `${o.project} · ${o.agent}` : o.label,
            out: true,
            // the name its messages carry: "builder: kit's or tidy's?" is builder's
            name: o.agent ?? o.label.replace(/: [^:]*\?$/, ''),
            project: o.project,
            team: 'outside',
            up: '—',
            s: key(o.state) ?? 'idle',
            kind: o.description || ambiguous(o.label),
            wt: o.dir ?? '—',
            sid: o.session ?? '—',
            plan: [[-1e9, 'idle']],
        })
    }
    w.LANES = arr(x.snap?.teams).map((t) => [t.name, t.lead ?? null])
    boxOf(w)
    w.MSG = messagesOf(x, w).map((m) => {
        // a transcript's line can start with its sender's name, which the thread already shows
        const bare = (t: string | null) => {
            const p = `${m.from}:`
            while (t?.startsWith(p)) t = t.slice(p.length).trimStart()
            return t
        }
        m = { ...m, text: bare(m.text), summary: bare(m.summary) }
        const o: Ag = {
            m: m0(m.at),
            f: m.from,
            to: m.to,
            s: m.summary ?? m.text ?? '',
            side: m.sideways,
            out: m.outside,
            cost: m.cost == null ? null : m.cost / 1000,
            pv: m.provenance,
            inf: !!m.inferred,
        }
        o.t = mclock(o.m)
        if (m.text != null && m.text !== m.summary) o.x = m.text
        return o
    })
    w.LIVEEV = arr(x.snap?.events).map((e) => ev(e))
    w.SNAPMCP = arr(x.snap?.mcp).map(mcpOf)
    w.HISTEV = arr(x.timeline?.events).map((e) => ev(e))
    w.PAUSES = arr(x.timeline?.pauses).map((p) => [m0(p.from), m0(p.to), p.what])
    w.GAPS = arr(x.timeline?.gaps).map((p) => [m0(p.from), m0(p.to), p.what])
    windowOf(x, w)
    home(w, x)
    return w
}

// the context per minute, from its readings; the same readings are taken once
const ctxs = new WeakMap<C.Reading[], Uint16Array>()
function ctxOf(r: C.Reading[], now: number): Uint16Array {
    let H = ctxs.get(r)
    if (H) return H
    H = new Uint16Array(30 * 1440 + 1)
    if (!r.length) H.fill(now)
    let j = -1
    for (let m = 0; m < H.length; m++) {
        while (j + 1 < r.length && m0(r[j + 1]!.at) <= m) j++
        if (r.length) H[m] = j < 0 ? 0 : (r[j]!.value ?? 0)
    }
    ctxs.set(r, H)
    return H
}

/** The fields of an agent the contract carries; the rest are the page's own. */
export const DATA =
    'id n kind throw role team upId up s ask rest stand start queue hold crash since at ticket model acct lim ctx cmp w rr hist big wt sid ws ttl step stepSince diskMB net cardUrl unpushed ctxU tokU limit lastStep branch dirty drift nowRes wUnread detail bgU'.split(
        ' ',
    )
/** Moves what next says of an agent into the page's own object of it. */
export function update(a: Ag, next: Ag): void {
    for (const k of DATA) {
        if (k in next && next[k] !== undefined) a[k] = next[k]
        else delete a[k]
    }
}

// The feed's kinds as the server names them (read/shapes.go's events), as the design's marks:
// a start and a compaction say the design's own words, a message its ends.
const EVKIND: Record<string, string> = { start: 'starting', compaction: 'compact' }
const ev = (e: C.Event): Ag => {
    const o: Ag = { m: m0(e.at), id: e.agent, s: EVKIND[e.kind] ?? KEY[e.kind] ?? e.kind }
    const txt =
        e.kind === 'compaction' || e.what === 'a session started'
            ? ''
            : e.kind === 'start'
              ? e.what.replace(/^the session /, '')
              : e.what
    if (txt) o.txt = txt
    return o
}
