// What a box carries besides its birds (v15): the agents that aren't running, as lines at its
// foot, and the sessions outside the roster as one chip beside the steward.

import { V } from './state'
import { el } from './marks'
import { OUT } from './world'
import { openOverview } from './sheet'
import { setLines } from './names'
import { OFFLH } from './rows'

export function offLines(z?: any) {
    z.offEl = z.off?.length ? el('text', { class: 'zoff' }) : null
    if (z.offEl) offAt(z)
}
// one line at a box's foot at every zoom, so no box keeps a band for more: how many, and on hover
// who (the designer, #225); a start an account's limit holds says until when on it (v48)
export function offAt(z?: any) {
    const e = z.offEl,
        held = z.hold ? ` · ${z.hold}` : ''
    setLines(e, [`${z.off.length} not running${held}`], z.x + 16, z.y + z.h - 14, OFFLH)
    e.dataset.tip = [`${z.off.length} not running in ${z.t}`, ...z.off].join('|')
}
// "N other sessions ›": it opens the overview, which lists them

export function outChip() {
    const n = OUT.length,
        g = el('g', {
            class: 'outchip',
            transform: `translate(${V.OUTZ.x} ${V.OUTZ.y})`,
            tabindex: '0',
            role: 'button',
            'aria-label': `${n} other session${n > 1 ? 's' : ''} outside the roster`,
        })
    el('rect', { width: V.OUTZ.w, height: V.OUTZ.h, rx: 16 }, g)
    el('text', { x: V.OUTZ.w / 2, y: 21, 'text-anchor': 'middle' }, g).textContent =
        `${n} other session${n > 1 ? 's' : ''} ›`
    const open = (e?: any) => {
        e.stopPropagation()
        openOverview(true)
    }
    g.addEventListener('click', open)
    g.addEventListener('keydown', (e?: any) => {
        if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault()
            open(e)
        }
    })
    V.OUTZ.chipEl = g
    V.OUTZ.lbl = null
}
