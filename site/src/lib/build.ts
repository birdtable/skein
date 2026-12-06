// The graph's elements, made from the layout: the boxes, the lines, the birds, the operator. The
// approved design's code (site/test/reference/view.html), as a module.

import { world } from './els'
import { V } from './state'
import { OPR, ZONES, laneOf, op } from './layout'
import { el, mark } from './marks'
import { A, HUBROW, MSG, OUT, RUNNING, byId, resAt } from './world'
import { mclock } from './time'
import { stateLine } from './names'
import { present } from './present'
import { openChat } from './chat'
import { openOverview, select } from './sheet'
import { applyFocus } from './focus'
import { liveEnd } from './common'
import { Tip } from './tips'
import { offLines, outChip } from './boxes'
import { fmtMB, noSamples } from './res'

// the hover card says what an agent is doing, the call in flight while it runs, else what its
// state says, and its last message in the window: who, when and the first words (the designer)
const doing = (a?: any) =>
    a.step && RUNNING.has(a.s)
        ? `${a.step[0]} · ${a.step[1]}`
        : ['working', 'waiting', 'idle'].includes(a.s)
          ? ''
          : stateLine(a)
const lastWord = (a?: any) => {
    const end = liveEnd(),
        m = MSG.filter((x?: any) => (x.f === a.id || x.to === a.id) && x.m <= end).reduce(
            (b?: any, x?: any) => (!b || x.m >= b.m ? x : b),
            null,
        )
    return m ? `${byId[m.f === a.id ? m.to : m.f].n} ${mclock(m.m)} · ${m.s}` : ''
}
export function buildWorld() {
    world.replaceChildren()
    V.edgeEls = {}
    ZONES.forEach((z?: any) => {
        el('rect', {
            class: 'zone',
            'data-team': z.team,
            x: z.x,
            y: z.y,
            width: z.w,
            height: z.h,
            rx: 18,
        })
        z.lbl = el('text', { class: 'zlbl', 'data-team': z.team, x: z.x + 4, y: z.y - 12 })
        z.sub = el('text', { class: 'zsub', x: z.x + 16, y: z.y + 26 })
        offLines(z)
    })
    // a route that stays inside its team box is an inner line: dropped when zoomed far out, like the labels
    const innerRoute = (a?: any) => {
        const z = laneOf(a)
        return (
            !!z &&
            V.ROUTE[a.id].every(
                ([x, y]: any) => x >= z.x && x <= z.x + z.w && y >= z.y && y <= z.y + z.h,
            )
        )
    }
    A.forEach((a?: any) => {
        a.inner_ = innerRoute(a)
        V.edgeEls[a.id] = el('path', {
            class: 'edge' + (a.throw ? ' dash' : '') + (a.inner_ ? ' inner' : ''),
            d: 'M' + V.ROUTE[a.id].map((q?: any) => q.join(' ')).join(' L'),
        })
    })
    ZONES.forEach((z?: any) => {
        if (z.portPath) {
            el('path', {
                class: 'edge port',
                'data-team': z.team,
                d: 'M' + z.portPath.map((q?: any) => q.join(' ')).join(' L'),
            })
            el('circle', {
                cx: z.port[0],
                cy: z.port[1],
                r: 5,
                fill: 'var(--grey)',
                'fill-opacity': 0.6,
            })
        }
    })
    if (OUT.length && V.OUTZ.chipOnly) outChip()
    else if (OUT.length) {
        el('rect', {
            class: 'zone outz',
            'data-team': 'outside',
            x: V.OUTZ.x,
            y: V.OUTZ.y,
            width: V.OUTZ.w,
            height: V.OUTZ.h,
            rx: 18,
        })
        V.OUTZ.lbl = el('text', {
            class: 'zlbl',
            'data-team': 'outside',
            x: V.OUTZ.x + 4,
            y: V.OUTZ.y - 12,
        })
    } else {
        V.OUTZ.lbl = null
    }
    V.trafficLayer = el('g', { id: 'traffic' })
    V.dotLayer = el('g', { id: 'dots' })
    OUT.forEach((o?: any) => {
        const g = el('g', {
            class: 'bird outnode',
            transform: `translate(${o.x} ${o.y})`,
            tabindex: '0',
            role: 'button',
            'data-id': o.id,
            'aria-label': `${o.n}, outside the fleet, not in the roster`,
        })
        const inner = el('g', {}, g)
        o.inner = inner
        o.g = g
        if (V.OUTZ.chipOnly) g.style.display = 'none'
        el('circle', { class: 'halo', r: 36 }, inner)
        el(
            'circle',
            {
                class: 'b',
                r: 16,
                fill: 'var(--surface)',
                stroke: 'var(--slate)',
                'stroke-width': 2.5,
                'stroke-dasharray': '4 3',
            },
            inner,
        )
        el(
            'path',
            {
                class: 'mono',
                d: 'M-5 5 L6 -6 M-1 -6 H6 V1',
                stroke: 'var(--slate)',
                'stroke-width': 2.6,
                fill: 'none',
                'stroke-linecap': 'round',
                'stroke-linejoin': 'round',
            },
            inner,
        )
        o.lbl = el('text', { class: 'name', 'text-anchor': 'middle' }, inner)
        o.stw = el('text', { class: 'stw', 'text-anchor': 'middle', fill: 'var(--muted)' }, inner)
        o.sub = el('text', { class: 'sub', 'text-anchor': 'middle' }, inner)
        g.addEventListener('click', (e?: any) => {
            e.stopPropagation()
            openChat({ agent: o.id })
        })
        g.addEventListener('keydown', (e?: any) => {
            if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault()
                openChat({ agent: o.id })
            }
        })
    })
    // the operator: the one human in the graph
    {
        const g = el('g', {
            class: 'opnode onbg',
            transform: `translate(${V.OPX} ${V.OPY})`,
            tabindex: '0',
            role: 'button',
            'aria-label': 'You, the operator: open what needs you',
        })
        const inner = el('g', {}, g)
        op.g = g
        op.inner = inner
        el('circle', { class: 'halo', r: 34 }, inner)
        op.ring = el(
            'circle',
            { class: 'ring', r: OPR + 8, stroke: 'var(--attn)', 'stroke-width': 3 },
            inner,
        )
        el(
            'circle',
            { r: OPR, fill: 'var(--action-soft)', stroke: 'var(--action)', 'stroke-width': 3 },
            inner,
        )
        el(
            'use',
            { href: '#person', transform: 'translate(0 1.5) scale(.62)', color: 'var(--action)' },
            inner,
        )
        op.badge = el(
            'g',
            { class: 'badge', transform: `translate(${OPR * 0.82} ${-OPR * 0.9})` },
            inner,
        )
        el(
            'circle',
            { r: 10, fill: 'var(--attn)', stroke: 'var(--surface)', 'stroke-width': 2 },
            op.badge,
        )
        op.bt = el(
            'text',
            {
                'text-anchor': 'middle',
                y: 4.5,
                'font-size': 12,
                'font-weight': 700,
                'font-family': 'var(--mono)',
                fill: 'var(--surface)',
            },
            op.badge,
        )
        op.lbl = el('text', { class: 'name', 'text-anchor': 'end', x: -(OPR + 16), y: -3 }, inner)
        op.lbl.textContent = 'operator · you'
        op.stw = el('text', { class: 'stw', 'text-anchor': 'end', x: -(OPR + 16), y: 13 }, inner)
        g.addEventListener('click', (e?: any) => {
            e.stopPropagation()
            openOverview(true)
        })
        g.addEventListener('keydown', (e?: any) => {
            if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault()
                openOverview(true)
            }
        })
    }
    A.forEach((a?: any) => {
        const g = el('g', {
            class: 'bird' + (HUBROW.has(a.id) ? ' onbg' : ''),
            transform: `translate(${a.x} ${a.y})`,
            tabindex: '0',
            role: 'button',
            'data-id': a.id,
        })
        const inner = el('g', {}, g)
        a.inner = inner
        if (a.beat) g.style.setProperty('--beat', a.beat + 's')
        el('circle', { class: 'halo', r: 36 }, inner)
        mark(inner, a.s, a)
        const an = a.side ? 'start' : 'middle'
        a.lbl = el('text', { class: 'name', 'text-anchor': an }, inner)
        a.stw = el('text', { class: 'stw', 'text-anchor': an }, inner)
        a.sub = el('text', { class: 'sub', 'text-anchor': an }, inner)
        a.cnt = el('text', { class: 'cntl', 'text-anchor': an }, inner)
        a.cnt.addEventListener('click', (e?: any) => {
            e.stopPropagation()
            openChat({ agent: a.id })
        })
        g.addEventListener('click', (e?: any) => {
            e.stopPropagation()
            select(a.id, false, true)
        })
        g.addEventListener('pointerenter', (e?: any) => {
            if (e.pointerType === 'mouse' && !V.FOCUS) {
                V.PREVIEW = a.id
                applyFocus()
            }
            if (e.pointerType === 'mouse') {
                const rr = resAt(a, liveEnd()),
                    b = (g.querySelector('circle.b') || g).getBoundingClientRect()
                const dn = doing(a),
                    ms = lastWord(a)
                Tip.show(
                    [
                        a.n,
                        ...(dn ? [dn] : []),
                        rr.unread
                            ? `resources unread: ${noSamples()}`
                            : rr.mem || (rr.mem == null && rr.cpu != null)
                              ? `${rr.cpu ?? '—'}% CPU${rr.mem ? ` · ${fmtMB(rr.mem)}` : ''}${rr.n == null ? '' : ` · ${rr.n} processes`}`
                              : 'not running at this time',
                        ...(ms ? [ms] : []),
                    ],
                    b.left + b.width / 2,
                    b,
                    false,
                )
            }
        })
        g.addEventListener('pointerleave', () => {
            if (V.PREVIEW === a.id) {
                V.PREVIEW = null
                applyFocus()
            }
            Tip.hide()
        })
        g.addEventListener('dblclick', (e?: any) => {
            e.stopPropagation()
            select(a.id, true)
        })
        g.addEventListener('keydown', (e?: any) => {
            if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault()
                select(a.id, true)
            }
        })
        g.style.display = present(a) ? '' : 'none'
        if (V.edgeEls[a.id] && !present(a)) V.edgeEls[a.id].style.display = 'none'
        a.g = g
    })
}
