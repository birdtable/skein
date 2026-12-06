// Semantic zoom: the labels, summaries and counts the graph draws at each level of detail. The
// approved design's code (site/test/reference/view.html), as a module.

import { V } from './state'
import { canvas } from './els'
import { ZONES, op } from './layout'
import { SLOT } from './rows'
import { A, OUT, ST, byId } from './world'
import { nodeR } from './marks'
import { offAt } from './boxes'
import { TEAMSHORT, setLines, shortName, split } from './names'
import { toneVar, visible } from './common'
import { moreHint } from './filter'

export function labels() {
    // the home draws no graph: nothing of it to update
    if (!op.g) return
    // text scales with the board, as a picture does, and nothing hides as it shrinks or
    // comes as it grows: the same words at every zoom. An agent's full name, what it is
    // doing and its last message are its hover card's, and who isn't running is the box line's
    V.LOD = V.FITW / V.vb.w >= 1.25 ? 'detail' : 'overview'
    V.S = 1
    canvas.dataset.lod = V.LOD
    const show = (e?: any, on?: any) => {
        e.style.opacity = on ? '' : '0'
        e.style.visibility = on ? '' : 'hidden'
    }
    op.lbl.textContent = 'operator · you'
    A.forEach((a?: any) => {
        const r = nodeR(a)
        // a name, then its state, under the bird. The board carries no token count and no
        // chips: the agent's panel has them
        const fits = (t: string) => t.length * 7.8 <= SLOT - 12,
            // a team agent's name too wide for its slot is its short name, and two lines only where
            // that is too wide as well. A lead has its box's width, and a throwaway's name is its
            // kind and its id, cut nowhere (the designer): one line
            lines =
                a.side || a.role === 'lead' || a.throw || fits(a.n)
                    ? [a.n]
                    : fits(shortName(a))
                      ? [shortName(a)]
                      : split(a.n),
            lh = 13,
            // 8 clear of the widest mark, a ring 9 out (the designer)
            x = a.side ? r + 19 : 0,
            y = a.side ? -12 : r + 32
        setLines(a.lbl, lines, x, y, lh)
        const yS = y + (lines.length - 1) * lh + 15
        a.stw.setAttribute('x', x)
        a.stw.setAttribute('y', yS)
        a.stw.textContent = ST[a.s].w
        a.stw.setAttribute('fill', toneVar(ST[a.s].tone))
        a.sub.textContent = ''
        a.cnt.textContent = ''
        show(a.lbl, true)
        show(a.stw, true)
        show(a.sub, false)
        show(a.cnt, false)
        a.g.setAttribute('aria-label', `${a.n}, ${ST[a.s].w}`)
    })
    // a session outside the roster is its name and its project, and who it talked with is the
    // overview's
    OUT.forEach((o?: any) => {
        setLines(o.lbl, [o.n], 0, 40, 13)
        o.stw.setAttribute('x', 0)
        o.stw.setAttribute('y', 54)
        o.stw.textContent = o.project ? `project ${o.project}` : 'not in roster'
        o.sub.textContent = ''
        show(o.sub, false)
        show(o.lbl, true)
        show(o.stw, true)
    })
    // team names above the boxes, the team's short name where the whole one runs into the line
    // down to its lead or its port
    ZONES.forEach((z?: any) => {
        const room = (z.lead ? byId[z.lead].x : z.cx) - z.x - 16
        const cands =
            z.team === 'direct' ? [z.t, 'no team'] : [z.t, TEAMSHORT[z.team] || z.t.slice(0, 4)]
        cands.find((c) => ((z.lbl.textContent = c), z.lbl.getComputedTextLength() <= room))
        // the team's count is the overview's, never the board's
        show(z.sub, false)
        if (z.offEl) offAt(z)
    })
    if (V.OUTZ && V.OUTZ.lbl)
        V.OUTZ.lbl.textContent = V.LOD === 'detail' ? 'outside the fleet' : 'outside'
    moreHint()
    const w = A.filter((a?: any) => visible(a) && a.s === 'waiting').length
    op.ring.style.display = op.badge.style.display = w ? '' : 'none'
    // no count when nothing waits: a hidden badge's "0" is still read out by the page's text
    op.bt.textContent = w ? String(w) : ''
    op.stw.textContent = w ? `${w} waiting on you` : 'nothing waiting'
    op.stw.setAttribute('fill', w ? 'var(--attn)' : 'var(--muted)')
}
