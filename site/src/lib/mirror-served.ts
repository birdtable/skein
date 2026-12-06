// What an agent's own answer (/agents/<name>) adds to the world while the project's window
// (/activity) and its samples (/samples) are not served: its messages, its MCP calls and its
// processes now; and the window's answers when they are. Pure, as mirror.ts is.

import { arr } from './html'
import type * as C from './types'
import type { Ag, Res, World } from './world'
import type { Answers } from './mirror'
import { toM } from './time'

const MB = 1 << 20
const m0 = (t: string | null | undefined): number => toM(t) ?? 0

/** What the process table says of the agent now, while no samples are served: the
 *  runtime's CPU and footprint, and its processes from its own answer; null where unread. */
export function nowOf(g: C.Agent, d: C.AgentDetail | undefined): Res | undefined {
    const u = g.usage
    const ps = arr(d?.process)
    if (!u && !ps.length) return undefined
    return {
        cpu: u?.cpuMean != null ? Math.round(u.cpuMean * 10) / 10 : null,
        // the contract's rss is shown, never summed: the memory is the tree's footprint
        mem: u?.memMean != null ? u.memMean / MB : null,
        n: d ? ps.length : null,
        procs: ps
            .slice()
            .sort((p, q) => (q.rss ?? 0) - (p.rss ?? 0))
            .map((p) => {
                const o: Ag = {
                    name: p.name,
                    kind: p.kind === 'runtime' ? 'claude' : p.kind,
                    mem: p.rss != null ? p.rss / MB : null,
                    cpu: p.cpuPct,
                }
                if (p.children != null) o.children = p.children
                return o
            }),
    }
}

// The messages the page holds: the project's window (/activity) when it is served, else every
// message of the agents whose own answer the page has read, each once. A message whose
// end is neither an agent nor a session outside the fleet has nobody to draw it from.
export function messagesOf(x: Answers, w: World): C.Message[] {
    const ids = new Set([...w.A, ...w.OUT].map((a) => a.id))
    // a transcript names a session by its id where the snapshot knows it by name
    const by = new Map<string, string>()
    for (const g of arr(x.snap?.agents)) if (g.session) by.set(g.session, g.name)
    for (const o of arr(x.snap?.outside)) if (o.session) by.set(o.session, o.label)
    // and a session outside the roster by its name, "builder" or "e2e [8f61ba]", where the
    // snapshot labels it "builder: kit's or tidy's?"; a roster agent keeps its own
    for (const o of w.OUT) if (!ids.has(o.name)) by.set(o.name, o.id)
    const named = (id: string) => by.get(id) ?? by.get(id.replace(/ \[[0-9a-f]+\]$/, '')) ?? id
    if (x.msgs)
        return arr(x.msgs.messages).map((m) => ({ ...m, from: named(m.from), to: named(m.to) }))
    const seen = new Map<string, C.Message>()
    for (const d of Object.values(x.details ?? {}))
        for (const r of arr(d.messages)) {
            const m = { ...r, from: named(r.from), to: named(r.to) }
            if (!ids.has(m.from) || !ids.has(m.to)) continue
            const k = `${m.at}|${m.from}|${m.to}`
            if (!seen.has(k)) seen.set(k, m)
        }
    return [...seen.values()].sort((p, q) => p.at.localeCompare(q.at))
}

export const mcpOf = (s: C.MCPServer): Ag => ({
    name: s.server,
    n: s.calls,
    err: s.errors,
    last: m0(s.last),
    tools: Object.fromEntries(arr(s.tools).map((t) => [t.tool, t.calls])),
})

const sampleOf = (s: C.Sample): Res =>
    s.bytes == null
        ? { cpu: null, mem: null, procs: [], n: null, unread: true }
        : {
              cpu: s.cpuPct ?? 0,
              mem: s.bytes / MB,
              n: s.processes ?? 0,
              procs: arr(s.tree).map((p) => {
                  const o: Ag = {
                      name: p.name,
                      kind: p.kind,
                      mem: (p.bytes ?? 0) / MB,
                      cpu: p.cpuPct ?? 0,
                  }
                  if (p.children != null) o.children = p.children
                  return o
              }),
          }

/** The window's answers: each agent's MCP calls and tokens in it, and the samples. While the
 *  window's activity is not served, an agent's MCP calls are its own answer's. */
export function windowOf(x: Answers, w: World): void {
    w.MCPWIN = {}
    w.TOKWIN = {}
    w.SAMPLES = {}
    for (const g of arr(x.win?.agents)) {
        if (arr(g.mcp).length) w.MCPWIN[g.agent] = arr(g.mcp).map(mcpOf)
        w.TOKWIN[g.agent] = g.tokens ? g.tokens.output / 1000 : 0
    }
    if (!x.win)
        for (const [id, d] of Object.entries(x.details ?? {}))
            if (arr(d.mcp).length) w.MCPWIN[id] = arr(d.mcp).map(mcpOf)
    for (const s of x.samples) {
        const pts = arr(s.points).map(m0)
        for (const g of arr(s.agents)) {
            const mp = (w.SAMPLES[g.agent] ??= new Map())
            arr(g.samples).forEach((v, i) => mp.set(pts[i] ?? 0, sampleOf(v)))
        }
    }
}

// A name two other rosters hold, "builder: kit's or tidy's?", said in full as what it is,
// "kit's or tidy's builder, not known which", where the panel's head clips the label
export function ambiguous(label: string): string {
    const m = /^(.+): (.+)\?$/.exec(label)
    return m ? `${m[2]} ${m[1]}, not known which` : ''
}
