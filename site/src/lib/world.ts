// The fleet as the page holds it: the contract's answers taken back into the form the approved
// design draws from (site/test/reference/view.html), under its names, by mirror.ts. Every
// view reads these; only setWorld() writes them, so a view never sees half an answer.

import { V } from './state'
import { NOWM } from './time'

/** An agent, or a session outside the fleet, in the design's form (mirror.ts lists its fields). */
export type Ag = any
/** A message in the design's form: m (minute), f, to, s (summary), x (full text), side, out, cost, pv. */
export type Msg = any
/** A resource sample: cpu %, mem MB, its processes, and their count. */
export interface Res {
    cpu: number | null
    mem: number | null
    procs: Ag[]
    n: number | null
    unread?: boolean
}
export interface Acct {
    n: string
    /** The 5-hour and the weekly figure, null where the switcher read none. */
    h5: number | null
    wk: number | null
    /** The account as the contract has it, for its binding limit (limits.ts). */
    raw?: import('./types').Account
    r5: string
    rw: string
    active: boolean
}

export interface World {
    PROJ: string
    HOME: boolean
    known: boolean
    A: Ag[]
    OUT: Ag[]
    LANES: [string, string | null][]
    MSG: Msg[]
    ACCTS: Acct[]
    ASG: Record<string, Ag>
    CARD: Record<string, string>
    OWNS: Record<string, [string, string, string]>
    SUBS: Record<string, Ag[]>
    SHELLS: Record<string, Ag[]>
    WF: Record<string, Ag[]>
    ANN: Record<string, Ag[]>
    PORTS: Record<string, string[]>
    MCPWIN: Record<string, Ag[]>
    HISTEV: Ag[]
    LIVEEV: Ag[]
    PAUSES: [number, number, string][]
    GAPS: [number, number, string][]
    MACHINE: { ramGB: number; cores: number; osGB: number; swapGB: number }
    PROFILES: [string, string, number | null][]
    PROJECTS: Ag[]
    HOMENEEDS: Ag[]
    CPUSERIES: number[]
    ROLES: Record<string, { avg: number; p95: number; n: number }>
    MIX: Record<string, number> | null
    DUPS: Ag[]
    RAWHOME: Ag
    RAWCAP: Ag
    RAWSNAP: Ag
    SAMPLES: Record<string, Map<number, Res>>
    TOKWIN: Record<string, number>
    /** The project's MCP calls over the snapshot's day, by server. */
    SNAPMCP: Ag[]
}

export let PROJ = ''
export let HOME = false
/** Whether the source knows the project at all. */
export let known = true
export let A: Ag[] = []
export let OUT: Ag[] = []
export let byId: Record<string, Ag> = {}
export let byName: Record<string, Ag> = {}
export let LANES: Ag[] = []
export let MSG: Msg[] = []
export let ACCTS: Ag[] = []
export let ASG: Record<string, Ag> = {}
export let CARD: Record<string, string> = {}
export let OWNS: Record<string, [string, string, string]> = {}
export let SUBS: Record<string, Ag[]> = {}
export let SHELLS: Record<string, Ag[]> = {}
export let WF: Record<string, Ag[]> = {}
export let ANN: Record<string, Ag[]> = {}
export let PORTS: Record<string, string[]> = {}
export let MCPWIN: Record<string, Ag[]> = {}
export let HISTEV: Ag[] = []
export let LIVEEV: Ag[] = []
export let PAUSES: Ag[] = []
export let GAPS: Ag[] = []
export let MACHINE = { ramGB: 0, cores: 0, osGB: 0, swapGB: 0 }
export let PROFILES: Ag[] = []
export let PROJECTS: Ag[] = []
export let HOMENEEDS: Ag[] = []
export let CPUSERIES: number[] = []
export let ROLES: Record<string, { avg: number; p95: number; n: number }> = {}
export let MIX: Record<string, number> | null = null
export let DUPS: Ag[] = []
/** The home's and the planner's answers as the server sent them, for real mode's home. */
export let RAWHOME: Ag = null
export let RAWCAP: Ag = null
/** The project's snapshot as the server sent it, for what real mode draws of it: its phase and its own needs. */
export let RAWSNAP: Ag = null
/** The project's MCP calls the snapshot serves, over its last 24 hours, by server. */
export let SNAPMCP: Ag[] = []
let SAMPLES: Record<string, Map<number, Res>> = {}
let TOKWIN: Record<string, number> = {}

/** Takes a whole world, as mirror.ts made it. */
export function setWorld(w: World): void {
    ;({ PROJ, HOME, known, A, OUT, LANES, MSG, ACCTS, ASG, CARD, OWNS, SUBS, SHELLS, WF, ANN } = w)
    ;({ PORTS, MCPWIN, HISTEV, LIVEEV, PAUSES, GAPS, MACHINE, PROFILES, PROJECTS, HOMENEEDS } = w)
    ;({ CPUSERIES, ROLES, MIX, DUPS, SAMPLES, TOKWIN, RAWHOME, RAWCAP, RAWSNAP, SNAPMCP } = w)
    byId = {}
    byName = {}
    HUBID = A.find((a) => a.role === 'hub')?.id ?? A[0]?.id ?? ''
    STEWID = A.find((a) => a.role === 'oversight')?.id ?? ''
    HUBTHROWS = A.filter((a) => a.team === 'hub' && a.throw).map((a) => a.id)
    HUBROW = new Set([HUBID, STEWID, ...HUBTHROWS].filter(Boolean))
    A.concat(OUT).forEach((a) => {
        byId[a.id] = a
        byName[a.n] = a
    })
}

/** Takes some of the tables of a world: those an answer read after the first can change. */
export function setPart(w: World, keys: (keyof World)[]): void {
    for (const k of keys) {
        if (k === 'MSG') MSG = w.MSG
        else if (k === 'LIVEEV') LIVEEV = w.LIVEEV
        else if (k === 'MCPWIN') MCPWIN = w.MCPWIN
        else if (k === 'TOKWIN') TOKWIN = w.TOKWIN
        else if (k === 'SAMPLES') SAMPLES = w.SAMPLES
        else if (k === 'ACCTS') ACCTS = w.ACCTS
        else if (k === 'PROJECTS') PROJECTS = w.PROJECTS
        else if (k === 'HOMENEEDS') HOMENEEDS = w.HOMENEEDS
        else if (k === 'CPUSERIES') CPUSERIES = w.CPUSERIES
        else if (k === 'MACHINE') MACHINE = w.MACHINE
        else if (k === 'ASG') ASG = w.ASG
        else if (k === 'CARD') CARD = w.CARD
        else if (k === 'OWNS') OWNS = w.OWNS
        else if (k === 'SUBS') SUBS = w.SUBS
        else if (k === 'SHELLS') SHELLS = w.SHELLS
        else if (k === 'WF') WF = w.WF
        else if (k === 'ANN') ANN = w.ANN
        else if (k === 'PORTS') PORTS = w.PORTS
        else if (k === 'ROLES') ROLES = w.ROLES
        else if (k === 'MIX') MIX = w.MIX
        else if (k === 'DUPS') DUPS = w.DUPS
        else if (k === 'RAWHOME') RAWHOME = w.RAWHOME
        else if (k === 'RAWCAP') RAWCAP = w.RAWCAP
        else if (k === 'RAWSNAP') RAWSNAP = w.RAWSNAP
        else if (k === 'SNAPMCP') SNAPMCP = w.SNAPMCP
        else if (k === 'PROFILES') PROFILES = w.PROFILES
    }
}

export const ST: Record<string, any> = {
    working: { w: 'working', tone: 'good', says: 'taking turns' },
    waiting: {
        w: 'waiting on you',
        tone: 'attn',
        says: 'needs an answer or a permission before it can go on',
    },
    idle: { w: 'idle', tone: '', says: 'running, with nothing to do' },
    starting: { w: 'starting', tone: 'action', says: 'being started from the roster' },
    queued: {
        w: 'queued',
        tone: '',
        says: 'declared, waiting for room under the cap or its team share',
    },
    standing: {
        w: 'standing down',
        tone: 'attn',
        says: '/standdown sent: committing, pushing, writing its NOW line',
    },
    held: {
        w: 'held by you',
        tone: '',
        says: 'stopped by a person (skein stop): only skein start or up brings it back',
    },
    asleep: {
        w: 'asleep',
        tone: '',
        says: 'closed after an idle stand-down; a note to it wakes it',
    },
    exited: { w: 'exited', tone: '', says: 'stood down cleanly, its session can be resumed' },
    crashed: {
        w: 'stopped unexpectedly',
        tone: 'bad',
        says: 'its session ended without standing down',
    },
    done: { w: 'done', tone: '', says: 'a throwaway agent that finished and was cleaned up' },
    unknown: {
        w: 'unknown',
        tone: 'attn',
        says: 'its record could not be read; never shown as idle',
    },
    notstarted: { w: 'not started', tone: '', says: 'declared in the roster, never ran' },
}
export const ORDER = [
    'working',
    'waiting',
    'starting',
    'standing',
    'idle',
    'queued',
    'held',
    'asleep',
    'crashed',
    'exited',
    'done',
    'unknown',
    'notstarted',
]
export const RUNNING = new Set(['working', 'waiting', 'idle', 'starting', 'standing'])
/** The hub row: the hub, the oversight agent and the hub's throwaways, by their names. */
export let HUBROW = new Set<string>()
/** The hub's name, the oversight agent's, and the hub's throwaways'. */
export let HUBID = ''
export let STEWID = ''
export let HUBTHROWS: string[] = []

export function idxAt(a: Ag, m: number): number {
    const P = a.plan
    let lo = 0
    let hi = P.length - 1
    let r = -1
    while (lo <= hi) {
        const mid = (lo + hi) >> 1
        if (P[mid][0] <= m) {
            r = mid
            lo = mid + 1
        } else hi = mid - 1
    }
    return r
}
export const inGap = (m: number): Ag => GAPS.find(([a, b]) => m >= a && m < b)
export const phaseAt = (m: number): string =>
    PAUSES.some(([a, b]) => m >= a && m < b) ? 'paused' : 'building'
export function stateAt(a: Ag, m: number): string | null {
    if (a.out) return 'idle'
    const i = idxAt(a, m)
    const s = i < 0 ? null : a.plan[i][1]
    return s !== null && inGap(m) ? 'unknown' : s
}
export function segStart(a: Ag, m: number): number {
    const i = idxAt(a, m)
    return i < 0 ? 0 : Math.max(0, a.plan[i][0])
}
export const isOut = (id: string): boolean => !!(byId[id] && byId[id].out)
export const annAt = (id: string, m: number): Ag[] =>
    (ANN[id] || []).filter((x) => m >= x.from && m < x.to)
const upTo = (m: number) => !V.demo || m <= NOWM // live, a subagent runs on past the load
export const subsAt = (id: string, m: number): Ag[] =>
    (SUBS[id] || []).filter((s) => s.start <= m && (s.end ?? Infinity) > m && upTo(m))
export const shellsAt = (id: string, m: number): Ag[] =>
    (SHELLS[id] || []).filter((s) => s.start <= m)
export const wfAt = (id: string, m: number): Ag[] => (WF[id] || []).filter((s) => s.start <= m)
/** The MCP calls of the window the page last read (Activity), as the design counts them. */
export const mcpIn = (id: string, _from?: number, _to?: number): Ag[] => MCPWIN[id] || []
export const MCPIDS = (): string[] => Object.keys(MCPWIN)
/** Tokens written in the window the page last read, in thousands. */
export const tokWin = (a: Ag): number => TOKWIN[a.id] ?? 0
const ZERO: Res = { cpu: 0, mem: 0, procs: [], n: 0 }
const UNREAD: Res = { cpu: null, mem: null, procs: [], n: null, unread: true }
/** An agent's sample at minute m, of the points the page last read (Samples): unread where
 *  no sample of it was read, never 0. While no samples are served, live, it is what the
 *  process table says of it now. */
export function resAt(a: Ag, m: number): Res {
    if (!a || a.out) return ZERO
    const s = SAMPLES[a.id]
    if (s) return s.get(m) ?? ZERO
    // outside the example data an agent with no samples is unread, never zero
    if (V.demo) return ZERO
    return !V.past && a.nowRes ? a.nowRes : UNREAD
}
/** Whether any sample was read at all. */
export const sampled = (): boolean => V.demo || Object.keys(SAMPLES).length > 0
export const diskMB = (a: Ag): number => (a.out ? 0 : (a.diskMB ?? 0))
export const netKB = (a: Ag): number => a.net ?? 0
export const ROLEOF = (a: Ag): string =>
    a.throw
        ? 'throwaway'
        : a.role === 'lead'
          ? 'lead'
          : a.role === 'hub' || a.role === 'oversight'
            ? 'hub'
            : 'service'
export const pvOf = (m: Msg): string => m.pv
