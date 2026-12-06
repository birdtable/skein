// The hint at teams off screen, the context rings, and the state filter. The approved design's
// code (site/test/reference/view.html), as a module.

import { $, canvas } from './els'
import { animateTo, visArea } from './zoom'
import { ZONES } from './layout'
import { V, filter } from './state'
import { A } from './world'
import { summary } from './header'
import { renderPanel } from './panel'
import { renderList } from './list'

// the hint stands on the board's edge in the direction it points, at the first place along it
// that covers no text and no control, so it is never over a name (the designer)
function place(h: HTMLElement, dir: string, v: { w: number; h: number }) {
    const c = canvas.getBoundingClientRect(),
        o = (h.offsetParent || document.body).getBoundingClientRect(),
        hw = h.offsetWidth,
        hh = h.offsetHeight,
        // the page's side gutter, from every edge of the board
        m = 16,
        cb = document.querySelector('#graph .crumbbar')?.getBoundingClientRect(),
        top = Math.max(m, cb ? cb.bottom - c.top + 8 : m),
        along = [0.5, 0.3, 0.7, 0.12, 0.88],
        at: [number, number][] =
            dir === '↑' || dir === '↓' || dir === '↘'
                ? along.map((f) => [
                      Math.max(
                          m,
                          Math.min(v.w - hw - m, (dir === '↘' ? 1 - f / 2 : f) * v.w - hw / 2),
                      ),
                      dir === '↑' ? top : v.h - hh - m,
                  ])
                : along.map((f) => [
                      dir === '←' ? m : v.w - hw - m,
                      Math.max(top, Math.min(v.h - hh - m, f * v.h - hh / 2)),
                  ])
    const busy = [
        ...[...document.querySelectorAll('#world text')].filter((t) => {
            const s = getComputedStyle(t)
            return s.visibility !== 'hidden' && s.display !== 'none' && t.textContent?.trim()
        }),
        ...document.querySelectorAll('#graph .zoom, #graph .crumbbar, #edgetab:not([hidden])'),
    ].map((e) => e.getBoundingClientRect())
    const free = ([x, y]: [number, number]) =>
        !busy.some(
            (r) =>
                r.width &&
                r.left < c.left + x + hw + 4 &&
                r.right > c.left + x - 4 &&
                r.top < c.top + y + hh + 4 &&
                r.bottom > c.top + y - 4,
        )
    const [x, y] = at.find(free) || (at[0] as [number, number])
    h.style.left = `${c.left - o.left + x}px`
    h.style.top = `${c.top - o.top + y}px`
}
export function moreHint() {
    const h = $('morehint')
    if (!h) return
    const v = visArea()
    const off = ZONES.filter((z?: any) => z.team !== 'outside').filter((z?: any) => {
        const l = (z.x - V.vb.x) * V.ppu,
            t = (z.y - V.vb.y) * V.ppu,
            r = l + z.w * V.ppu,
            b = t + z.h * V.ppu
        const iw = Math.max(0, Math.min(r, v.w) - Math.max(l, 0)),
            ih = Math.max(0, Math.min(b, v.h) - Math.max(t, 0))
        return iw * ih < 0.5 * (z.w * V.ppu) * (z.h * V.ppu)
    })
    if (!off.length) {
        h.hidden = true
        return
    }
    const cx = off.reduce((s?: any, z?: any) => s + z.x + z.w / 2, 0) / off.length,
        cy = off.reduce((s?: any, z?: any) => s + z.y, 0) / off.length,
        sx = (cx - V.vb.x) * V.ppu,
        sy = (cy - V.vb.y) * V.ppu
    const dir = sx > v.w ? (sy > v.h ? '↘' : '→') : sy > v.h ? '↓' : sx < 0 ? '←' : '↑'
    h.hidden = false
    h.textContent = `${off.length} more team${off.length === 1 ? '' : 's'} ${dir}`
    place(h, dir, v)
    h.title = off.map((z?: any) => z.t).join(', ')
    h.setAttribute(
        'aria-label',
        `Show ${off.length} more team${off.length === 1 ? '' : 's'}: ${off.map((z?: any) => z.t).join(', ')}`,
    )
    h.onclick = () => {
        V.userMoved = true
        const z = off[0]
        animateTo({ x: z.x + z.w / 2 - v.w / 2 / V.ppu, y: z.y - 80 - 16 / V.ppu, w: V.vb.w })
    }
}
export function applyFilter() {
    A.forEach((a?: any) => a.g.classList.toggle('dim', filter.size > 0 && !filter.has(a.s)))
}
export function toggleFilter(s?: any) {
    // a chip of the List's names its group's states, comma separated: on together, off together
    const ss = String(s).split(','),
        on = ss.every((x) => filter.has(x))
    if (s === '*') filter.clear()
    else ss.forEach((x) => (on ? filter.delete(x) : filter.add(x)))
    applyFilter()
    summary()
    renderPanel()
    renderList()
}
