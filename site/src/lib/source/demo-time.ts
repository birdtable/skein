// The example data over time in the contract's shapes: a moment (Snapshot), the 30 days
// (Timeline), a window (Activity) and the resource samples (Samples).

import type * as C from '../types'
import { WORD, type Ctx, type WA } from './demo'
import { agentShapes } from './demo-agent'

const MB = 1 << 20

export function timeShapes(x: Ctx) {
    const { w, hooks, iso, toM, nowM, id, why, weekly } = x
    const { agent, outside, message, event } = agentShapes(x)
    function snapshot(at: number | null): C.Snapshot {
        const m = at == null ? nowM() : toM(at)
        const here = w.A.filter((a: WA) =>
            at == null ? !a.life && w.stateAt(a, w.NOWM) !== null : w.stateAt(a, m) !== null,
        )
        const ags = here.map(agent)
        // in replay the moment's own: its state, the step it was on, its turns and its network then
        if (at != null)
            ags.forEach((g: C.Agent, i: number) => {
                const a = here[i]
                const st = w.STEPS[a.id]
                const s = w.stateAt(a, m)
                const y = why(a, s)
                g.state = WORD[s] ?? 'unknown'
                delete g.why
                if (y) g.why = y
                g.doing =
                    st && s === 'working'
                        ? {
                              tool: st[m % st.length][0],
                              target: st[m % st.length][1],
                              summary: null,
                              since: iso(m),
                              source: 'hook',
                          }
                        : null
                g.turns = Array.from({ length: 30 }, (_, i) =>
                    w.stateAt(a, m - 29 + i) === 'working'
                        ? 2 + (w.hash(a.id + (m - 29 + i)) % 5)
                        : 0,
                )
                g.netKBps = w.netKB(a, m)
            })
        return {
            schema: 1,
            project: w.PROJ,
            at: iso(m),
            live: at == null,
            sources: w.inGap(m) ? [] : ['roster', 'hook', 'transcript', 'proc'],
            phase: { name: w.phaseAt(m), since: iso(m), source: 'git' },
            teams: w.LANES.map(([name, lead]: [string, string | null]) => ({
                name,
                ...(lead ? { lead } : {}),
                share: 0,
            })),
            agents: ags,
            outside: w.OUT.map(outside),
            needsYou: [],
            events: w.LIVEEV.map(event),
            mcp: [],
            usage: null,
            unread: [],
        }
    }
    function timeline(): C.Timeline {
        return {
            schema: 1,
            project: w.PROJ,
            from: iso(0),
            to: iso(w.NOWM),
            agents: w.A.map((a: WA) => {
                const ctx: C.Reading[] = []
                const H = a.hctx as Uint16Array | undefined
                if (H)
                    for (let m = 0; m < H.length; m++)
                        if (m === 0 || H[m] !== H[m - 1]) ctx.push({ at: iso(m), value: H[m] ?? 0 })
                return {
                    agent: agent(a),
                    states: a.plan.map(([f, s]: [number, string | null]) => {
                        const y = s == null ? undefined : why(a, s)
                        return {
                            at: iso(f),
                            state: s == null ? null : (WORD[s] ?? s),
                            ...(y ? { why: y } : {}),
                        }
                    }),
                    context: ctx,
                }
            }),
            events: w.HISTEV.map((e: WA) => ({
                at: iso(e.m),
                agent: e.id,
                kind: 'compact',
                what: e.txt,
                source: 'transcript',
            })),
            pauses: w.PAUSES.map(([a, b, n]: [number, number, string]) => ({
                from: iso(a),
                to: iso(b),
                what: n,
            })),
            gaps: w.GAPS.map(([a, b, n]: [number, number, string]) => ({
                from: iso(a),
                to: iso(b),
                what: n,
            })),
            unread: [],
        }
    }
    // the reference's tokWin over [f, t]: its working minutes, sampled, at 1.6k a minute
    function tokWin(a: WA, f0: number, t: number): number {
        if (a.out || a.s === 'unknown') return 0
        let n = 0
        const f = Math.max(0, f0)
        const st = Math.max(1, Math.round((t - f) / 400))
        for (let m = f; m <= t; m += st) if (w.stateAt(a, m) === 'working') n += st
        return n * 1.6
    }
    function activity(from: number, to: number): C.Activity {
        const f = toM(from)
        const t = toM(to)
        return {
            schema: 1,
            project: w.PROJ,
            from: iso(f),
            to: iso(t),
            messages: w.MSG.filter((m: WA) => m.m >= f && m.m <= t).map(message),
            // in the reference's order of its MCP table first, which its sums keep
            agents: [
                ...Object.keys(w.MCPDEF)
                    .map((k) => w.byId[k])
                    .filter(Boolean),
                ...w.A.concat(w.OUT).filter((a: WA) => !(a.id in w.MCPDEF)),
            ].map((a: WA) => ({
                agent: a.id,
                tokens: {
                    input: 0,
                    output: Math.round(tokWin(a, f, t) * 1000),
                    cacheRead: 0,
                    cacheWrite: 0,
                },
                mcp: w.mcpIn(a.id, f, t).map((x: WA) => ({
                    server: x.name,
                    tools: Object.entries(x.tools).map(([tool, calls]) => ({
                        tool,
                        calls: calls as number,
                        errors: 0,
                        last: iso(x.last),
                    })),
                    calls: x.n,
                    errors: x.err,
                    last: iso(x.last),
                })),
            })),
            unread: [],
        }
    }
    const sample = (r: WA): C.Sample =>
        r.unread
            ? { cpuPct: null, bytes: null, processes: null, tree: [] }
            : {
                  cpuPct: r.cpu,
                  bytes: r.mem * MB,
                  processes: r.n,
                  tree: r.procs.map((p: WA, i: number) => ({
                      pid: i,
                      name: p.name,
                      kind: p.kind,
                      bytes: p.mem * MB,
                      rss: null,
                      cpuPct: p.cpu,
                      children: p.children ?? null,
                  })),
              }
    function samples(from: number, to: number, points: number): C.Samples {
        const f = toM(from)
        const t = toM(to)
        const at = Array.from({ length: points }, (_, i) =>
            Math.round(f + ((t - f) * i) / (points - 1)),
        )
        return {
            schema: 1,
            project: w.PROJ,
            points: at.map(iso),
            agents: w.A.map((a: WA) => ({
                agent: a.id,
                samples: at.map((m) => sample(w.resAt(a, m))),
            })),
            unread: [],
        }
    }
    // the reference's needs(), for the home: who waits, who failed, which account is over the line
    void [id, weekly, hooks]
    return { snapshot, timeline, activity, samples }
}
