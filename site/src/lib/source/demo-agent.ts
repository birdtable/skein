// The example data's agents, sessions outside the fleet, messages and events in the
// contract's shapes (demo.ts says why the world is answered this way).

import type * as C from '../types'
import { WORD, type Ctx, type WA } from './demo'

const MB = 1 << 20
// The states a live session's hook events say (S2); the rest no session spoke for.
const HOOKED = new Set(['working', 'waiting', 'idle', 'starting', 'standing'])
const CARDS =
    'https://github.com/northwind/developer-portal/blob/main/content/playbooks/northwind-fleet/roles/'

export function agentShapes(x: Ctx) {
    const { w, hooks, iso, toM, nowM, id, why, weekly } = x
    function agent(a: WA): C.Agent {
        const ow = w.OWNS[a.id]
        const as = w.ASG[a.id]
        const since = a.at ? w.mm(a.at) : a.since != null ? null : w.segStart(a, w.NOWM)
        const sinceT =
            since != null ? iso(since) : new Date(w.now.getTime() - a.since * 60000).toISOString()
        const work: C.Background[] = []
        for (const x of w.SUBS[a.id] ?? [])
            work.push({
                kind: 'subagent',
                type: x.type,
                what: x.desc,
                status: x.failed ? 'failed' : x.end != null ? 'done' : 'running',
                start: iso(x.start),
                end: x.end != null ? iso(x.end) : null,
                tokens: parseInt(x.tok, 10) * 1000,
            })
        for (const x of w.SHELLS[a.id] ?? [])
            work.push({
                kind: x.kind,
                what: x.cmd,
                status: 'running',
                start: iso(x.start),
                end: null,
                tokens: null,
            })
        for (const x of w.WF[a.id] ?? [])
            work.push({
                kind: 'workflow',
                what: x.name,
                step: x.step,
                status: 'running',
                start: iso(x.start),
                end: null,
                tokens: null,
            })
        const y = why(a, a.s)
        return {
            name: a.id,
            title: a.n,
            role: a.throw ? a.kind : a.role,
            team: a.team,
            reportsTo: id(a.up),
            kind: a.throw ? 'throwaway' : 'declared',
            ...(a.throw ? { spawner: id(a.up) } : {}),
            state: WORD[a.s] ?? 'unknown',
            ...(y ? { why: y } : {}),
            stateSource: HOOKED.has(a.s) ? 'hook' : null,
            since: sinceT,
            responsibility: ow ? (w.CARD[ow[1]] ?? null) : null,
            assignment: as
                ? {
                      ticket: as.ticket,
                      by: as.by,
                      at: iso(w.mm(as.t)),
                      via: as.src,
                      ...(as.branch ? { branch: as.branch } : {}),
                      other: as.other ?? null,
                      source: 'runlog',
                  }
                : null,
            task: a.ticket,
            model: a.model,
            account: a.acct === '—' ? null : a.acct,
            home: null,
            context: {
                used: a.ctx * 1000,
                limit: a.lim * 1000,
                compactions: a.cmp,
                source: 'transcript',
            },
            heartbeat: a.hist ? a.hist.reduce((s: number, x: number) => s + x, 0) / 30 : null,
            doing: a.step
                ? {
                      tool: a.step[0],
                      target: a.step[1],
                      summary: null,
                      since: new Date(w.now.getTime() - (a.stepSince ?? 0) * 60000).toISOString(),
                      source: 'hook',
                  }
                : null,
            open: { remoteControl: a.n, claude: null, superset: a.ws ?? null },
            usage: null,
            git:
                a.wt && a.wt !== 'read-only'
                    ? {
                          path: a.wt,
                          branch: as?.branch ?? 'main',
                          dirty: 0,
                          // the reference's crashed agent left 2 unpushed; the rest pushed
                          unpushed: a.s === 'crashed' ? 2 : 0,
                          source: 'git',
                      }
                    : null,
            config: null,
            background: null,
            work,
            readOnly: a.wt === 'read-only',
            session: a.sid && a.sid !== '—' ? a.sid : null,
            stopsBy: a.ttl ? iso(w.mm(a.ttl)) : null,
            turns: a.hist ? a.hist.slice() : [],
            today: {
                input: 0,
                output: Math.round(a.w * 1e6),
                cacheRead: Math.round(a.rr * 1e6),
                cacheWrite: 0,
            },
            annotations: (w.ANN[a.id] ?? []).map((x: WA) => ({
                kind: x.k,
                short: x.short,
                text: x.text,
                from: iso(x.from),
                to: iso(x.to),
            })),
            card: ow
                ? {
                      name: ow[1],
                      url:
                          CARDS +
                          (['reviewer', 'researcher'].includes(ow[1]) ? 'service-agent' : ow[1]) +
                          '.md',
                      owns: ow[2],
                  }
                : null,
            ports: (w.PORTS[a.id] ?? []).map((p: string) => ({
                port: p.split(' ')[0] ?? p,
                what: p.slice(p.indexOf(' ') + 1),
            })),
            diskBytes: w.diskMB(a) * MB,
            netKBps: w.netKB(a, hooks.past() ? hooks.T() : hooks.liveEnd()),
        }
    }
    const outside = (o: WA): C.Outside => ({
        label: o.id,
        ...(o.project ? { project: o.project, agent: o.n.slice(o.project.length + 3) } : {}),
        state: WORD[o.s] ?? 'idle',
        description: o.kind,
        dir: o.wt ?? null,
        session: o.sid ?? null,
    })
    const message = (m: WA): C.Message => ({
        at: iso(m.m),
        from: m.f,
        to: m.to,
        text: m.x ?? m.s,
        summary: m.s,
        provenance: w.pvOf(m),
        delivered: null,
        sideways: !!m.side,
        outside: !!m.out,
        cost: Math.round((m.cost ?? 0) * 1000),
    })
    const event = (e: WA): C.Event => ({
        at: iso(e.m),
        ...(e.id ? { agent: e.id } : {}),
        kind: e.s ?? e.k,
        what: e.txt ?? '',
        source: 'hook',
    })

    void [toM, nowM, weekly]
    return { agent, outside, message, event }
}
