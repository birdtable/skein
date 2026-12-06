// The overview's counts, resources, feed and state filter. The approved design's code
// (site/test/reference/view.html), as a module.

import { fmtMB, noSamples, projectRes } from './res'
import { joinM, markup, ur, type Html } from './html'
import { W, inWin, winLabel } from './traffic'
import { atT, liveEnd, toneVar, visible } from './common'
import { evIn } from './track'
import { RAWSNAP, sampled } from './world'
import { A, HISTEV, LIVEEV, MSG, ORDER, ST, byId, isOut } from './world'
import { mwhen } from './time'
import { stateLine } from './names'
import { V, filter } from './state'
import { ready, unserved } from './regions'
import { icon } from './marks'

// an agent still queued says why, as its List row does: "builder-2 queued · shop's share, 2 of
// 2" (the designer); several, or one that has started since, are only queued
const evWord = (e?: any, k?: any) => {
    const a = e.s === 'queued' && e.ids.length === 1 ? byId[e.ids[0]] : null
    return a?.s === 'queued' ? `queued · ${stateLine(a)}` : k[2]
}
export const EVK: any = {
    starting: ['+', 'action', 'started'],
    exited: ['−', 'muted', 'exited'],
    crashed: ['×', 'bad', 'stopped unexpectedly'],
    done: ['✓', 'muted', 'finished, cleaned up'],
    standing: ['↓', 'attn', 'standing down'],
    waiting: ['!', 'attn', 'waiting on you'],
    held: ['■', 'muted', 'held by you'],
    queued: ['◷', 'muted', 'queued'],
    working: ['▶', 'good', 'working again'],
    compact: ['⟲', 'action', 'compacted its context'],
}
// a message sideways or outside the fleet, as the snapshot's feed names it
const SIDEK: any = {
    sideways: ['↔', 'muted', 'sideways'],
    outside: ['↔', 'muted', 'outside the fleet'],
}
const MB = 1 << 20
export function winResHTML() {
    // without samples served, the project's reading now; its trend over the window waits for
    // them and is not drawn, nor is a block with nothing read (the operator's rule)
    if (!sampled()) {
        const u = RAWSNAP?.usage
        if (V.past || !u || (u.cpuMean == null && u.memMean == null)) return ''
        return markup`<div class="blk"><h3>Resources now</h3><div class="grid2">${
            // an agent's rss is shown, never summed: with no footprint read, no RAM tile
            u.memMean == null
                ? ''
                : markup`<div class="stat"><b>${fmtMB(u.memMean / MB)}</b><span>RAM now</span></div>`
        }<div class="stat"><b>${u.cpuMean == null ? ur(noSamples()) : `${u.cpuMean.toFixed(0)}%`}</b><span>CPU now, ${u.samples} agent${u.samples === 1 ? '' : 's'}</span></div></div></div>`
    }
    const r = projectRes()
    return markup`<div class="blk"><h3>Resources, the last ${winLabel()}</h3><div class="grid2"><div class="stat"><b>${fmtMB(r.mem)}</b><span>RAM ${atT()}, peak ${fmtMB(r.memPeak)}</span></div><div class="stat"><b>${r.cpu.toFixed(0)}%</b><span>CPU ${atT()}, peak ${r.cpuPeak.toFixed(0)}%</span></div></div><p class="note">By role ${atT()}: ${joinM(
        Object.entries(r.byRole).map(([k, v]: any) => `${k} ${fmtMB(v)}`),
        ' · ',
    )}</p></div>`
}
export function winCountsHTML() {
    const end = liveEnd(),
        from = end - W(),
        ev = evIn(from, end + 1),
        inw = MSG.filter(inWin),
        n = (k?: any) => ev.filter((e?: any) => e.k === k).length
    // the counts wait for the timeline and the window's messages: until both are served the
    // block keeps its place in the design and is not drawn (the operator's rule)
    if (unserved('timeline') || unserved('msgs')) return ''
    // a count of what the page has not read yet is the dash, never 0
    const tl = ready('timeline') ? null : ur('the timeline is not read yet')
    const c = (k?: any): any => tl ?? n(k)
    const msgs = ready('msgs') ? null : ur('the messages are not read yet')
    return markup`<div class="blk"><h3>In this window, the last ${winLabel()}</h3><div class="grid2"><div class="stat"><b>${msgs ?? inw.length}</b><span>${msgs ? 'messages' : `messages, ${inw.filter((x?: any) => x.side).length} sideways, ${inw.filter((x?: any) => x.out).length} outside`}</span></div><div class="stat"><b>${c('starting')}</b><span>${tl ? 'starts and restarts' : `starts, ${n('restart')} restarts`}</span></div><div class="stat"><b>${c('exited')}</b><span>exits</span></div><div class="stat"><b data-css="color:${!tl && n('crashed') ? 'var(--bad)' : 'inherit'}">${c('crashed')}</b><span>stopped unexpectedly</span></div><div class="stat"><b>${c('compact')}</b><span>compactions</span></div><div class="stat"><b>${tl ?? ev.filter((e?: any) => e.k === 'pause').length}</b><span>pauses began</span></div></div></div>`
}
export function feedHTML() {
    const end = liveEnd(),
        from = end - W(),
        ev: any = []
    A.forEach((a?: any) =>
        a.plan.forEach(([f, s]: any) => {
            if (f > from && f <= end && EVK[s] && s !== 'working') ev.push({ m: f, id: a.id, s })
        }),
    )
    // a message sideways or outside is the window's messages' when they are served, else the
    // snapshot's feed's, so none is told twice
    const msgs = ready('msgs')
    LIVEEV.concat(HISTEV).forEach((e?: any) => {
        // an event of a kind the design has no mark for is left out (the example data has none)
        // live, a compaction is the agent's own bookkeeping, not an event of the fleet's
        if (e.s === 'compact' && !V.demo) return
        if (e.m > from && e.m <= end && (EVK[e.s] || (!msgs && SIDEK[e.s] && byId[e.id])))
            ev.push(e)
    })
    if (msgs)
        MSG.forEach((x?: any) => {
            if ((x.side || x.out) && x.m > from && x.m <= end)
                ev.push({ m: x.m, id: isOut(x.f) ? x.to : x.f, s: 'side', x })
        })
    ev.sort((p?: any, q?: any) => q.m - p.m)
    const out: any = []
    ev.forEach((e?: any) => {
        const l = out[out.length - 1]
        if (l && e.s !== 'side' && !SIDEK[e.s] && l.s === e.s && l.m === e.m) l.ids.push(e.id)
        else out.push({ ...e, ids: [e.id] })
    })
    const rows = joinM(
        out.slice(0, 8).map((e?: any) => {
            const k = e.s === 'side' ? ['↔', 'bad'] : (SIDEK[e.s] ?? EVK[e.s])
            const tx =
                e.s === 'side'
                    ? `${e.x.out ? 'outside the fleet' : 'sideways'}: ${byId[e.x.f].n} → ${byId[e.x.to].n}: ${e.x.s}`
                    : SIDEK[e.s]
                      ? `${k[2]}: ${e.txt}`
                      : `${e.ids.length > 2 ? e.ids.length + ' agents' : e.ids.map((i?: any) => byId[i].n).join(', ')} ${e.txt || evWord(e, k)}`
            return markup`<li><button type="button" data-sel="${e.ids[0]}" data-m="${e.m}"><span class="tm">${mwhen(e.m)}</span><span class="k" data-css="color:${toneVar(k[1])}">${k[0]}</span><span class="tx" data-content>${tx}</span></button></li>`
        }),
        '',
    )
    // a section with nothing in it is not drawn (the operator's rule)
    return rows
        ? markup`<div class="blk"><h3>Recent events</h3><ul class="feed">${rows}</ul></div>`
        : ''
}
export function filterHTML() {
    // live, only the states some agent is in (or one the filter holds)
    return markup`<div class="fgrid">${ORDER.map((s?: any) => {
        const n = A.filter((a?: any) => visible(a) && a.s === s).length
        if (!n && !V.demo && !filter.has(s)) return ''
        return markup`<button type="button" class="fbtn ${n ? '' : 'zero'}" data-filter="${s}" aria-pressed="${filter.has(s)}" title="${ST[s].says}">${icon(s)}<span>${ST[s].w}</span><b>${n}</b></button>`
    })}</div>${filter.size ? markup`<button type="button" class="btn" data-filter="*">Show all states</button>` : ''}`
}
export const DISC = (): Html =>
    markup`<p class="disc">${V.demo ? 'Mock-up with example data. ' : ''}In v1 skein reads Claude's own files (session records, transcripts, settings, plus git and cswap) and keeps no database of its own. History reaches back as far as Claude keeps transcripts (30 days by default); skein's own event spool can keep longer in v2.</p>`
export function needPills() {
    const w = A.filter((a?: any) => visible(a) && a.s === 'waiting').length
    const p: any = []
    if (w) p.push(markup`<span class="pill attn">${w} waiting on you</span>`)
    // nothing waiting is said once, by the header's pill
    return p.length ? markup`<div class="pills">${p}</div>` : markup``
}
