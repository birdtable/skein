// Zoom, pan and pinch, the fit, and the column count that shows the whole formation best. The
// approved design's code (site/test/reference/view.html), as a module.

import { $, canvas, narrow, panel, reduced } from './els'
import { V } from './state'
import { markSel, sizeSheet, snapH, toOverview } from './sheet'
import { labels } from './labels'
import { applyFocus } from './focus'
import { GAP2, ZONES, layout } from './layout'
import { buildWorld } from './build'
import { applyFilter } from './filter'
import { traffic } from './traffic'
import { crumbs } from './names'

export function csize() {
    const r = canvas.getBoundingClientRect()
    return { w: r.width || 1, h: r.height || 1, l: r.left, t: r.top }
}
export function visArea() {
    const c = csize()
    const rail = !narrow() && V.panelOpen ? panel.getBoundingClientRect().width : 0
    const res =
        narrow() && V.panelOpen
            ? V.snap === 'half'
                ? V.sheetH
                : Math.min(V.sheetH, snapH('peek'))
            : 0
    return { w: Math.max(80, c.w - rail), h: Math.max(80, c.h - res) }
}
export function apply() {
    const c = csize()
    V.vb.h = (V.vb.w * c.h) / c.w
    canvas.setAttribute(
        'viewBox',
        `${V.vb.x.toFixed(1)} ${V.vb.y.toFixed(1)} ${V.vb.w.toFixed(1)} ${V.vb.h.toFixed(1)}`,
    )
    V.ppu = c.w / V.vb.w
    V.FITW = fitBox(V.BOX, 0, Infinity).w
    labels()
    if (V.FOCUS || V.PREVIEW) applyFocus()
}
export const fitPpu = (b?: any) => {
    const v = visArea()
    return Math.min((v.w - 32) / b.w, (v.h - 16 - TOPBAND) / b.h)
}
// a canvas is the same whatever the screen (v31): one board shown at Fit, so a wider screen draws
// it larger and a phone smaller, never laid out anew. The fleet takes two or three boxes to a row,
// whichever Fit shows larger (v40), each box as wide as its members (v16.4)
const REF = { w: 1092 - 32, h: 816 - 76 }
const refPpu = (b: any) => Math.min(REF.w / b.w, REF.h / b.h)
export function bestAllCols(): [number, number] {
    const save = V.NCOL
    let best = save,
        bp = -1
    for (const n of [2, 3]) {
        layout(n)
        const p = refPpu(V.BOX)
        if (p > bp + 1e-6) {
            bp = p
            best = n
        }
    }
    layout(save)
    return [best, bp]
}
export function setCols(n?: any, force?: any) {
    if (n === V.NCOL && !force) return false
    layout(n)
    buildWorld()
    applyFilter()
    markSel()
    traffic()
    return true
}
// Fit shows the whole fleet at every size (v40): a board too big to read at Fit is made
// smaller, never cropped
export function initialView() {
    setCols(bestAllCols()[0])
    return { ...fitBox(V.BOX, 0, Infinity), h: 0 }
}
export const TOPBAND = 60
// a box shown whole, never past cap: a team zoomed to is shown at 120% at most, and Fit as large
// as the canvas makes it (v16.4)
export function fitBox(b?: any, pad?: any, cap = 1.2) {
    pad = pad == null ? 24 : pad
    const c = csize(),
        v = visArea()
    const p = Math.min(cap, (v.w - 2 * pad) / b.w, (v.h - pad - TOPBAND) / b.h)
    return {
        x: b.x + b.w / 2 - v.w / 2 / p,
        y: b.y + b.h / 2 - (TOPBAND + v.h - pad) / 2 / p,
        w: c.w / p,
    }
}
export function animateTo(t?: any) {
    const f: any = { ...V.vb },
        t0 = performance.now(),
        dur = reduced() ? 0 : 380
    ;(function step(n?: any) {
        // a frame's time can be before the call's: never run backwards
        const p = dur ? Math.max(0, Math.min(1, (n - t0) / dur)) : 1,
            e = 1 - Math.pow(1 - p, 3)
        V.vb = {
            x: f.x + (t.x - f.x) * e,
            y: f.y + (t.y - f.y) * e,
            w: f.w + (t.w - f.w) * e,
            h: 0,
        }
        apply()
        if (p < 1) requestAnimationFrame(step)
    })(t0)
}
// zoomed out, the board goes down to half its size at Fit, never back up
export const maxW = () => V.FITW / 0.5
export const bestAll = () => V.BEST || (V.BEST = bestAllCols())
export function zoomAt(f?: any, cx?: any, cy?: any) {
    const c = csize()
    if (f < 1) {
        const [bn, bp] = bestAll()
        const nextPpu = c.w / (V.vb.w / f)
        if (bn !== V.NCOL && nextPpu < bp * 1.02) {
            setCols(bn)
            V.vb = { ...fitBox(V.BOX, 0, Infinity), h: 0 }
            apply()
            return
        }
    }
    const nw = Math.min(maxW(), Math.max(250, V.vb.w / f)),
        k = nw / V.vb.w
    V.vb = { x: cx - (cx - V.vb.x) * k, y: cy - (cy - V.vb.y) * k, w: nw, h: 0 }
    apply()
}
export function toWorld(ev?: any) {
    const c = csize()
    return { x: V.vb.x + (ev.clientX - c.l) / V.ppu, y: V.vb.y + (ev.clientY - c.t) / V.ppu }
}
export const visCenter = () => {
    const v = visArea()
    return { x: V.vb.x + v.w / 2 / V.ppu, y: V.vb.y + v.h / 2 / V.ppu }
}
export function fit() {
    V.userMoved = false
    if (narrow() && V.panelOpen && ['half', 'full'].includes(V.snap)) {
        V.snap = 'peek'
        sizeSheet()
    }
    // and to mini where at peek the team boxes would stand under 8 px apart
    if (narrow() && V.panelOpen && V.snap === 'peek' && fitPpu(V.BOX) * GAP2 < 8) {
        V.snap = 'mini'
        sizeSheet()
    }
    const [n] = bestAllCols()
    if (setCols(n)) apply()
    animateTo(fitBox(V.BOX, 0, Infinity))
    crumbs()
}
export function zoomTo(a?: any) {
    V.userMoved = true
    const c = csize(),
        v = visArea(),
        p = Math.max(V.ppu, 1.1)
    animateTo({ x: a.x - v.w / 2 / p, y: a.y - v.h / 2 / p, w: c.w / p })
}
export function ensureVisible(a?: any) {
    if (V.view !== 'graph') return
    const v = visArea()
    const sx = (a.x - V.vb.x) * V.ppu,
        sy = (a.y - V.vb.y) * V.ppu
    if (sx < 40 || sx > v.w - 40 || sy < 40 || sy > v.h - 40)
        animateTo({ x: a.x - v.w / 2 / V.ppu, y: a.y - v.h / 2 / V.ppu, w: V.vb.w })
}
export const ptrs: any = new Map()
export let drag: any = null,
    pinch: any = null,
    moved = 0
export const ptrUp = (e?: any) => {
    if (!ptrs.has(e.pointerId)) return
    ptrs.delete(e.pointerId)
    if (ptrs.size < 2) pinch = null
    if (ptrs.size === 0) {
        const tap = drag && moved < 6 && e.type === 'pointerup'
        drag = null
        canvas.classList.remove('drag')
        if (tap && V.mode !== 'overview') {
            toOverview()
        }
    } else if (ptrs.size === 1) {
        const [p] = [...ptrs.values()]
        drag = { x: p.x, y: p.y, vb: { ...V.vb } }
    }
}

export function init(): void {
    addEventListener('resize', () => {
        V.BEST = null
    })
    canvas.addEventListener(
        'wheel',
        (e?: any) => {
            e.preventDefault()
            V.userMoved = true
            const p = toWorld(e)
            zoomAt(Math.exp(-e.deltaY * 0.0018), p.x, p.y)
        },
        { passive: false },
    )
    canvas.addEventListener('pointerdown', (e?: any) => {
        if (e.target.closest('.bird,.opnode,.tr')) return
        ptrs.set(e.pointerId, { x: e.clientX, y: e.clientY })
        try {
            canvas.setPointerCapture(e.pointerId)
        } catch (_: any) {}
        if (ptrs.size === 1) {
            drag = { x: e.clientX, y: e.clientY, vb: { ...V.vb } }
            moved = 0
            canvas.classList.add('drag')
        } else if (ptrs.size === 2) {
            const [p, q] = [...ptrs.values()]
            V.userMoved = true
            pinch = {
                d: Math.hypot(p.x - q.x, p.y - q.y) || 1,
                w: V.vb.w,
                mid: toWorld({ clientX: (p.x + q.x) / 2, clientY: (p.y + q.y) / 2 }),
            }
            drag = null
            moved = 99
        }
    })
    canvas.addEventListener('pointermove', (e?: any) => {
        if (!ptrs.has(e.pointerId)) return
        ptrs.set(e.pointerId, { x: e.clientX, y: e.clientY })
        if (pinch && ptrs.size >= 2) {
            const [p, q] = [...ptrs.values()]
            const d = Math.hypot(p.x - q.x, p.y - q.y) || 1,
                c = csize()
            const nw = Math.min(maxW(), Math.max(250, (pinch.w * pinch.d) / d)),
                np = c.w / nw
            V.vb = {
                x: pinch.mid.x - ((p.x + q.x) / 2 - c.l) / np,
                y: pinch.mid.y - ((p.y + q.y) / 2 - c.t) / np,
                w: nw,
                h: 0,
            }
            apply()
            return
        }
        if (drag) {
            const dx = e.clientX - drag.x,
                dy = e.clientY - drag.y
            moved = Math.max(moved, Math.hypot(dx, dy))
            if (moved > 5) V.userMoved = true
            V.vb = { ...drag.vb, x: drag.vb.x - dx / V.ppu, y: drag.vb.y - dy / V.ppu }
            apply()
        }
    })
    canvas.addEventListener('pointerup', ptrUp)
    canvas.addEventListener('pointercancel', ptrUp)
    canvas.addEventListener('dblclick', (e?: any) => {
        const p = toWorld(e)
        const z = ZONES.find(
            (z?: any) => p.x > z.x && p.x < z.x + z.w && p.y > z.y && p.y < z.y + z.h,
        )
        if (z) {
            V.userMoved = true
            animateTo(fitBox({ x: z.x, y: z.y - 30, w: z.w, h: z.h + 30 }, 16))
            crumbs(z.t)
        }
    })
    $('zin').onclick = () => {
        V.userMoved = true
        const c = visCenter()
        zoomAt(1.3, c.x, c.y)
    }
    $('zout').onclick = () => {
        V.userMoved = true
        const c = visCenter()
        zoomAt(1 / 1.3, c.x, c.y)
    }
    $('zfit').onclick = fit
}
