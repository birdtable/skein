import { arr } from './html'
// The parts of an answer that are tables of their own in the design's form: what an agent
// carries beyond itself, and the machine, accounts, projects and planner of the home.

import type * as C from './types'
import type { Ag, World } from './world'
import type { Answers } from './mirror'
import { clockAt, dowClock, toM } from './time'
import { boundWindow } from './scoped'

const MB = 1 << 20
const GB = 1 << 30
const m0 = (t: string | null | undefined): number => toM(t) ?? 0

const bgOf = (g: C.Agent): { subs: Ag[]; shells: Ag[]; wf: Ag[] } => {
    const subs: Ag[] = []
    const shells: Ag[] = []
    const wf: Ag[] = []
    for (const b of arr(g.work)) {
        const start = m0(b.start)
        if (b.kind === 'subagent' && b.end == null && b.status === 'unknown') {
            // a subagent its session no longer waits on runs no more
            continue
        } else if (b.kind === 'subagent') {
            // the served what is "<type>: <description>", and the type is drawn on its own
            const type = b.type ?? ''
            const x: Ag = {
                type,
                desc:
                    type && b.what.startsWith(`${type}: `) ? b.what.slice(type.length + 2) : b.what,
                start,
                tok: `${Math.round((b.tokens ?? 0) / 1000)}k`,
            }
            if (b.end != null) x.end = m0(b.end)
            if (b.status === 'failed') x.failed = true
            subs.push(x)
        } else if (b.end != null || b.status === 'unknown') {
            // a shell or workflow that ended, or whose session ended with it, runs no more
            continue
        } else if (b.kind === 'workflow') wf.push({ name: b.what, start, step: b.step ?? '' })
        else shells.push({ cmd: b.what, kind: b.kind, start })
    }
    return { subs, shells, wf }
}

// what an agent carries beyond itself: its assignment, its card, its background, its ports
export function fill(w: World, g: C.Agent): void {
    const id = g.name
    if (g.assignment) {
        const as = g.assignment
        const o: Ag = { ticket: as.ticket, by: as.by, t: clockAt(as.at, '—'), src: as.via }
        if (as.branch) o.branch = as.branch
        if (as.other) o.other = as.other
        w.ASG[id] = o
    }
    if (g.card) {
        w.OWNS[id] = ['card', g.card.name, g.card.owns ?? '']
        if (g.responsibility) w.CARD[g.card.name] = g.responsibility
    }
    const b = bgOf(g)
    if (b.subs.length) w.SUBS[id] = b.subs
    if (b.shells.length) w.SHELLS[id] = b.shells
    if (b.wf.length) w.WF[id] = b.wf
    if (arr(g.annotations).length)
        w.ANN[id] = arr(g.annotations).map((n) => ({
            k: n.kind,
            short: n.short,
            text: n.text,
            from: m0(n.from),
            to: n.to == null ? Infinity : m0(n.to),
        }))
    if (arr(g.ports).length) w.PORTS[id] = arr(g.ports).map((p) => `${p.port} ${p.what}`)
}

// the machine, the accounts, the projects and the planner, from /api/v1/projects and /api/v1/capacity
export function home(w: World, x: Answers): void {
    const h = x.home
    w.RAWHOME = h
    w.RAWCAP = x.cap
    if (h) {
        const mc = h.machine
        w.MACHINE = {
            ramGB: mc.ramBytes / GB,
            cores: mc.cores,
            osGB: (mc.rest?.memMean ?? 0) / GB,
            swapGB: (mc.swapBytes ?? 0) / GB,
        }
        w.CPUSERIES = arr(mc.cpuSeries)
        w.ACCTS = arr(h.accounts).map((a) => ({
            n: a.name,
            // null stays null: the page draws the dash for a limit the switcher did not read
            h5: a.sessionPct,
            wk: a.weekPct,
            raw: a,
            r5: clockAt(a.sessionReset, '—'),
            rw: dowClock(a.weekReset),
            active: a.active,
            // the scoped window the answer says binds, as the design's sc: {n, wk} (scoped.ts, #3384)
            sc: ((x) => (x ? { n: x.name, wk: x.pct } : undefined))(boundWindow(a)),
        }))
        w.PROJECTS = arr(h.projects).map((p) => ({
            id: p.name,
            phase: p.phase?.name ?? '—',
            total: p.total,
            run: p.running,
            work: p.working ?? 0,
            needs: p.needsYou,
            failed: p.failed,
            spark: p.turns ?? Array(30).fill(0),
            tokens: (p.tokensToday ?? 0) / 1e6,
            last: m0(p.lastActivity),
            acct: arr(p.accounts)[0] ?? '—',
            mem: (p.resources?.memMean ?? 0) / MB,
            memP95: (p.resources?.memP95 ?? 0) / MB,
            cpu: p.resources?.cpuMean ?? 0,
        }))
        w.HOMENEEDS = arr(h.needsYou).map((n) => ({
            k: n.kind,
            id: n.agent,
            b: n.headline,
            t: n.what,
            title: n.title,
            p: n.project,
            since: m0(n.since),
            acct: n.agent ? undefined : n.title,
        }))
    }
    const c = x.cap
    if (c) {
        w.PROFILES = arr(c.profiles).map((p) => [
            p.name,
            p.title,
            p.ramBytes == null ? null : p.ramBytes / GB,
        ])
        w.MIX = {}
        for (const r of arr(c.roles)) {
            w.ROLES[r.role] = {
                avg: (r.usage.memMean ?? 0) / MB,
                p95: (r.usage.memP95 ?? 0) / MB,
                n: r.usage.samples,
            }
            w.MIX[r.role] = r.agents
        }
        // the planner draws the four kinds of role the design names, read or not
        for (const k of ['hub', 'lead', 'service', 'throwaway']) {
            w.ROLES[k] ??= { avg: 0, p95: 0, n: 0 }
            w.MIX[k] ??= 0
        }
        w.DUPS = arr(c.duplicates).map((d) => ({
            n: d.server,
            count: d.count,
            mb: (d.bytes ?? 0) / MB,
            save: (d.saveBytes ?? 0) / MB,
        }))
    }
}

/** Every agent below the hub in a team's box, as the design draws them. */
export function boxOf(w: World): void {
    // the design draws every agent below the hub in a team's box: one whose team the snapshot
    // names no box for goes in its parent's, and else in the box of those direct to the hub
    const lanes = new Set(w.LANES.map((l) => l[0]))
    const byIdA = new Map(w.A.map((a) => [a.id, a]))
    // the agent drawn as the hub, as world.ts picks it: a project with no hub has its first
    const hub = w.A.find((a) => a.role === 'hub')?.id ?? w.A[0]?.id
    for (const a of w.A) {
        if (
            a.id === hub ||
            a.role === 'hub' ||
            a.role === 'oversight' ||
            lanes.has(a.team) ||
            (a.team === 'hub' && a.throw)
        )
            continue
        const p = byIdA.get(a.upId)
        if (p && lanes.has(p.team)) a.team = p.team
        else {
            // one with no box, whoever it reports to, the operator too, goes in the box beside
            // the hub: a project with no [teams] draws every agent but the first there
            if (!lanes.has('direct')) w.LANES.push(['direct', null])
            lanes.add('direct')
            a.team = 'direct'
        }
    }
}
