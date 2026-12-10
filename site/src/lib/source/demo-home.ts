// The example data's machine in the contract's shapes: the home (Home) and the planner
// (Capacity).

import type * as C from '../types'
import type { Ctx, WA } from './demo'

const MB = 1 << 20
const GB = 1 << 30

export function homeShapes(x: Ctx) {
    const { w, hooks, iso, toM, nowM, id, why, weekly } = x
    function needsOf(): C.NeedsYou[] {
        const out: C.NeedsYou[] = []
        const vis = w.A.filter((a: WA) => hooks.visible(a.id))
        vis.filter((a: WA) => a.s === 'waiting').forEach((a: WA) =>
            out.push({
                project: w.PROJ,
                agent: a.id,
                kind: 'attn',
                since: iso(w.segStart(a, w.NOWM)),
                headline: `${a.n} is waiting on you`,
                what: a.ask || w.ST.waiting.says,
                title: a.n,
            }),
        )
        return out
    }
    function home(): C.Home {
        const ps = w.projects()
        const usage = (p: WA): C.Usage => ({
            memMean: p.mem * MB,
            memP95: p.memP95 * MB,
            memPeak: null,
            cpuMean: p.cpu,
            cpuP95: null,
            samples: 0,
            thin: false,
            source: 'proc',
        })
        return {
            schema: 1,
            at: iso(nowM()),
            machine: {
                running: ps.reduce((s: number, p: WA) => s + p.run, 0),
                cap: 24,
                config: 'read',
                configFile: '~/.config/skein/machine.toml',
                pressure: '',
                ramBytes: w.MACHINE.ramGB * GB,
                cores: w.MACHINE.cores,
                usedBytes: null,
                swapBytes: w.MACHINE.swapGB * GB,
                cpuPct: null,
                rest: {
                    memMean: w.MACHINE.osGB * GB,
                    memP95: null,
                    memPeak: null,
                    cpuMean: null,
                    cpuP95: null,
                    samples: 0,
                    thin: false,
                    source: 'machine',
                },
                cpuSeries:
                    w.PROJ === 'northwind'
                        ? w.projectRes().cpuSeries
                        : Array(24).fill(ps.reduce((s: number, p: WA) => s + p.cpu, 0)),
                unreadSlots: [],
                source: 'machine',
            },
            switchPct: 90,
            accounts: w.ACCTS.map((x: WA) => ({
                name: x.n,
                sessionPct: x.h5,
                weekPct: x.wk,
                sessionReset: iso(w.mm(x.r5)),
                weekReset: weekly(x.rw),
                readAt: null,
                active: !!x.active,
                source: 'accounts',
                // the design's scoped week as the contract carries it, and the binds the server is to serve
                scoped: x.sc ? [{ name: x.sc.n, pct: x.sc.wk, reset: weekly(x.rw) }] : [],
                scopedUnread: null,
                binds: x.sc ? x.sc.n : null,
            })),
            projects: ps.map((p: WA) => ({
                name: p.id,
                path: `p/${p.id}/`,
                status: 'ok',
                phase: { name: p.phase, since: iso(0), source: 'git' },
                running: p.run,
                total: p.total,
                needsYou: p.needs,
                failed: p.failed,
                heartbeat: null,
                tokensToday: Math.round(p.tokens * 1e6),
                lastActivity: iso(p.last),
                accounts: [p.acct],
                resources: usage(p),
                working: p.work,
                turns: p.spark,
            })),
            needsYou: w.PROJ === 'northwind' ? needsOf() : [],
            unread: [],
        }
    }
    function capacity(profile: string): C.Capacity {
        const rs = w.roleStats()
        const mix: Record<string, number> = { hub: 0, lead: 0, service: 0, throwaway: 0 }
        w.A.filter((a: WA) => hooks.visible(a.id) && w.RUNNING.has(a.s) && !a.out).forEach(
            (a: WA) => (mix[w.ROLEOF(a)] = (mix[w.ROLEOF(a)] ?? 0) + 1),
        )
        const p = w.PROFILES.find((x: WA) => x[0] === profile) ?? w.PROFILES[0]
        return {
            schema: 1,
            profile: {
                name: p[0],
                ramBytes: (p[2] ?? 0) * GB,
                cores: 0,
                reserveBytes: 4 * GB,
                headroom: 0.15,
                swap: '',
            },
            profiles: w.PROFILES.map(([name, title, gb]: [string, string, number | null]) => ({
                name,
                title,
                ramBytes: gb == null ? null : gb * GB,
            })),
            usableBytes: 0,
            binds: 'memory',
            cap: null,
            roles: Object.entries(rs).map(([role, x]) => ({
                role,
                agents: mix[role] ?? 0,
                usage: {
                    memMean: (x as WA).avg * MB,
                    memP95: (x as WA).p95 * MB,
                    memPeak: null,
                    cpuMean: null,
                    cpuP95: null,
                    samples: (x as WA).n,
                    thin: false,
                    source: 'proc',
                },
            })),
            fits: [],
            duplicates: w.mcpDup().map((x: WA) => ({
                server: x.n,
                count: x.count,
                bytes: x.mb * MB,
                saveBytes: x.save * MB,
            })),
            unread: [],
        }
    }
    void [toM, id, why]
    return { home, capacity }
}
