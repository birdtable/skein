// The marks of each state on the graph and as icons: the bird's fill, its ring and badge. The
// approved design's code (site/test/reference/view.html), as a module.

import { world } from './els'
import { NS } from './dom'
import { markup } from './html'

export const el = (t?: any, at?: any, p?: any) => {
    const e = document.createElementNS(NS, t)
    for (const k in at) e.setAttribute(k, at[k])
    ;(p || world).appendChild(e)
    return e
}
export const nodeR = (a?: any) => (a.throw ? 12 : a.big ? 22 : a.role === 'lead' ? 19 : 16)
export function mark(g?: any, s?: any, a?: any) {
    const r = nodeR(a)
    if (s === 'unknown' || s === 'notstarted') {
        const u = s === 'unknown'
        el(
            'circle',
            {
                class: 'b',
                r,
                fill: 'var(--surface)',
                stroke: u ? 'var(--attn)' : 'var(--faint)',
                'stroke-width': u ? 2.5 : 2,
                'stroke-dasharray': u ? '2 3' : '1 4',
            },
            g,
        )
        const t = el(
            'text',
            {
                class: 'mono',
                'text-anchor': 'middle',
                y: r * 0.4,
                'font-size': r * 1.1,
                'font-weight': 700,
                'font-family': 'var(--mono)',
                fill: u ? 'var(--attn)' : 'var(--muted)',
            },
            g,
        )
        t.textContent = u ? '?' : '–'
        return
    }
    const fill = (
        {
            working: 'var(--ink)',
            waiting: 'var(--ink)',
            standing: 'var(--ink)',
            idle: 'var(--slate)',
        } as Record<string, any>
    )[s]
    const line = (
        {
            starting: 'var(--action)',
            queued: 'var(--slate)',
            held: 'var(--slate)',
            asleep: 'var(--slate)',
            exited: 'var(--faint)',
            crashed: 'var(--bad)',
            done: 'var(--faint)',
        } as Record<string, any>
    )[s]
    const c = el('circle', { class: 'b', r }, g)
    if (fill) {
        c.setAttribute('fill', fill)
    } else {
        c.setAttribute('fill', ['held', 'queued'].includes(s) ? 'var(--sunk)' : 'var(--surface)')
        c.setAttribute('stroke', line)
        c.setAttribute('stroke-width', ['held', 'queued', 'crashed'].includes(s) ? 3.5 : 2)
        if (['done', 'exited'].includes(s)) c.setAttribute('stroke-dasharray', '3 4')
        if (['exited', 'done'].includes(s)) g.classList.add('gone')
    }
    if (a.throw && fill) c.setAttribute('stroke-dasharray', '5 4')
    const inner = ({ held: '■', queued: '◷', crashed: '×', done: '✓' } as Record<string, any>)[s]
    if (inner) {
        const t = el(
            'text',
            {
                class: 'mono',
                'text-anchor': 'middle',
                y: r * 0.42,
                'font-size': r * 1.15,
                'font-weight': 700,
                'font-family': 'var(--mono)',
                fill: line,
            },
            g,
        )
        t.textContent = inner
    } else {
        const k = (r * 1.55) / 56
        el(
            'use',
            {
                class: 'mono',
                href: '#goose',
                transform: `translate(1 ${r * 0.12}) scale(${k.toFixed(3)})`,
                color: fill ? 'var(--surface)' : line,
                opacity: s === 'exited' ? 0.55 : 1,
            },
            g,
        )
    }
    if (s === 'working') el('circle', { class: 'ring beat', r: r + 2, stroke: 'var(--good)' }, g)
    if (s === 'waiting')
        el('circle', { class: 'ring', r: r + 9, stroke: 'var(--attn)', 'stroke-width': 3 }, g)
    if (s === 'standing')
        el(
            'circle',
            {
                class: 'ring spin',
                r: r + 9,
                stroke: 'var(--attn)',
                'stroke-dasharray': '6 6',
                'stroke-width': 3,
            },
            g,
        )
    if (s === 'starting')
        el(
            'circle',
            {
                class: 'ring spin',
                r: r + 9,
                stroke: 'var(--action)',
                'stroke-dasharray': '9 7',
                'stroke-width': 3,
            },
            g,
        )
    const badge = (
        {
            waiting: ['!', 'var(--attn)'],
            standing: ['↓', 'var(--attn)'],
            asleep: ['z', 'var(--slate)'],
        } as Record<string, any>
    )[s]
    if (badge) {
        const bg = el('g', { class: 'badge', transform: `translate(${r * 0.85} ${-r * 0.95})` }, g)
        el('circle', { r: 9, fill: 'var(--surface)', stroke: badge[1], 'stroke-width': 2 }, bg)
        const bt = el(
            'text',
            {
                'text-anchor': 'middle',
                y: 4.5,
                'font-size': 12,
                'font-weight': 700,
                'font-family': 'var(--mono)',
                fill: badge[1],
            },
            bg,
        )
        bt.textContent = badge[0]
    }
}
export function icon(s?: any) {
    const r = 13
    if (s === 'unknown')
        return markup`<svg viewBox="-24 -24 48 48"><circle r="${r}" fill="var(--surface)" stroke="var(--attn)" stroke-width="3" stroke-dasharray="2 3"/><text y="5" text-anchor="middle" font-size="15" font-weight="700" fill="var(--attn)">?</text></svg>`
    if (s === 'notstarted')
        return markup`<svg viewBox="-24 -24 48 48"><circle r="${r}" fill="var(--surface)" stroke="var(--faint)" stroke-width="2.5" stroke-dasharray="1 4"/><text y="5" text-anchor="middle" font-size="15" font-weight="700" fill="var(--muted)">–</text></svg>`
    const gz = (c?: any) =>
        markup`<use href="#goose" transform="translate(1 1.5) scale(.36)" color="${c}"/>`
    const m = (
        {
            working: markup`<circle r="${r}" fill="var(--ink)"/>${gz('var(--surface)')}<circle r="${r + 4}" fill="none" stroke="var(--good)" stroke-width="3"/>`,
            waiting: markup`<circle r="${r}" fill="var(--ink)"/>${gz('var(--surface)')}<circle r="${r + 6}" fill="none" stroke="var(--attn)" stroke-width="3.5"/>`,
            idle: markup`<circle r="${r}" fill="var(--slate)"/>${gz('var(--surface)')}`,
            starting: markup`<circle r="${r}" fill="none" stroke="var(--action)" stroke-width="3"/>${gz('var(--action)')}<circle r="${r + 6}" fill="none" stroke="var(--action)" stroke-width="3" stroke-dasharray="7 5"/>`,
            queued: markup`<circle r="${r}" fill="var(--sunk)" stroke="var(--slate)" stroke-width="4"/><text y="5" text-anchor="middle" font-size="14" font-weight="700" fill="var(--slate)">◷</text>`,
            standing: markup`<circle r="${r}" fill="var(--ink)"/>${gz('var(--surface)')}<circle r="${r + 6}" fill="none" stroke="var(--attn)" stroke-width="3" stroke-dasharray="5 5"/>`,
            held: markup`<circle r="${r}" fill="var(--sunk)" stroke="var(--slate)" stroke-width="4"/><rect x="-5" y="-5" width="10" height="10" fill="var(--slate)"/>`,
            asleep: markup`<circle r="${r}" fill="none" stroke="var(--slate)" stroke-width="3"/>${gz('var(--slate)')}<text x="12" y="-8" font-size="12" font-weight="700" fill="var(--slate)">z</text>`,
            exited: markup`<circle r="${r}" fill="none" stroke="var(--faint)" stroke-width="3" stroke-dasharray="4 4"/>${gz('var(--faint)')}`,
            crashed: markup`<circle r="${r}" fill="none" stroke="var(--bad)" stroke-width="4"/><path d="M-5 -5 L5 5 M5 -5 L-5 5" stroke="var(--bad)" stroke-width="3"/>`,
            done: markup`<circle r="${r}" fill="none" stroke="var(--faint)" stroke-width="3" stroke-dasharray="5 4"/>${gz('var(--faint)')}`,
        } as Record<string, any>
    )[s]
    return markup`<svg viewBox="-24 -24 48 48">${m}</svg>`
}
