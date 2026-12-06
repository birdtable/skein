// Focus: a selected agent and its relations stay strong and the rest is muted; a message's flight;
// the ticker. The approved design's code (site/test/reference/view.html), as a
// module.

import { A, HUBID, MSG, OUT, SUBS, byId, byName } from './world'
import { V } from './state'
import { laneOf, op } from './layout'
import { chain, inWin } from './traffic'
import { liveEnd, visible } from './common'
import { $, canvas, reduced, world } from './els'
import { el } from './marks'
import { put } from './dom'
import { markup } from './html'
import { clock } from './time'

export const upPath = (id?: any) => {
    const a = byId[id]
    if (!a || !V.ROUTE[id]) return []
    let p = V.ROUTE[id].slice().reverse()
    const z = laneOf(a)
    if (a.up === byId[HUBID]?.n && z && z.portPath && a.role !== 'lead')
        p = p.concat(z.portPath.slice().reverse())
    return p
}
export function msgPath(f?: any, to?: any) {
    const ca = chain(f),
        cb = chain(to),
        lca = ca.find((x?: any) => cb.includes(x))
    if (!lca) return []
    let pts: any = []
    ca.slice(0, ca.indexOf(lca)).forEach((id?: any) => (pts = pts.concat(upPath(id))))
    cb.slice(0, cb.indexOf(lca))
        .reverse()
        .forEach((id?: any) => (pts = pts.concat(upPath(id).slice().reverse())))
    return pts
}
export function relatedSet(id?: any) {
    const a = byId[id]
    if (!a) return null
    const S: any = new Set([id])
    chain(id).forEach((x?: any) => S.add(x))
    A.filter((b?: any) => b.up === a.n && visible(b)).forEach((b?: any) => S.add(b.id))
    MSG.filter(inWin).forEach((m?: any) => {
        if (m.f === id) S.add(m.to)
        if (m.to === id) S.add(m.f)
    })
    if (V.withTeam && !a.out)
        A.filter((b?: any) => b.up === a.up && visible(b)).forEach((b?: any) => S.add(b.id))
    return S
}
export function relKinds(id?: any) {
    const a = byId[id],
        up = chain(id)
            .slice(1)
            .filter((x?: any) => x !== 'op')
            .map((x?: any) => byId[x].n)
            .concat(['operator']),
        reps = A.filter((b?: any) => b.up === a.n && visible(b) && !b.throw),
        spawned = A.filter((b?: any) => b.up === a.n && visible(b) && b.throw),
        subs = (SUBS[id] || []).filter((s?: any) => s.start <= liveEnd())
    const talk: any = {}
    MSG.filter(inWin).forEach((m?: any) => {
        if (m.f !== id && m.to !== id) return
        const o = m.f === id ? m.to : m.f
        const t = (talk[o] = talk[o] || { sent: 0, recv: 0, last: 0, side: false, out: false })
        if (m.f === id) t.sent++
        else t.recv++
        t.last = Math.max(t.last, m.m)
        t.side = t.side || m.side
        t.out = t.out || m.out
    })
    return { up, reps, spawned, subs, talk }
}
export function applyFocus() {
    // the home draws no graph: nothing of it to update
    if (!op.g) return
    const fid = V.FOCUS || V.PREVIEW,
        S = fid ? relatedSet(fid) : null
    canvas.classList.toggle('focusing', !!V.FOCUS)
    canvas.classList.toggle('previewing', !V.FOCUS && !!V.PREVIEW)
    A.concat(OUT).forEach((a?: any) => {
        if (!a.g) return
        const r = !S || S.has(a.id)
        a.g.classList.toggle('rel', !!S && r)
        a.g.classList.toggle('mut', !!S && !r)
    })
    op.g.classList.toggle('mut', !!S && !S.has('op'))
    op.g.classList.toggle('rel', !!S && S.has('op'))
    Object.entries(V.edgeEls).forEach(([id, e]: any) => {
        const a = byId[id],
            par = a.up === 'operator' ? 'op' : (byName[a.up] || {}).id
        const r = !S || (S.has(id) && S.has(par))
        e.classList.toggle('rel', !!S && r)
        e.classList.toggle('mut', !!S && !r)
        if (S && r && V.trafficLayer) world.insertBefore(e, V.trafficLayer)
    })
    world.querySelectorAll('.edge.port').forEach((e?: any) => {
        const t = e.dataset.team,
            r = !S || A.some((a?: any) => a.team === t && S.has(a.id))
        e.classList.toggle('mut', !!S && !r)
        e.classList.toggle('rel', !!S && r)
    })
    world.querySelectorAll('rect.zone').forEach((z?: any) => {
        const t = z.dataset.team,
            r =
                !S ||
                A.concat(OUT).some((a?: any) => (a.out ? 'outside' : a.team) === t && S.has(a.id))
        z.classList.toggle('mut', !!S && !r)
    })
    world.querySelectorAll('text.zlbl').forEach((z?: any) => {
        const t = z.dataset.team,
            r =
                !S ||
                A.concat(OUT).some((a?: any) => (a.out ? 'outside' : a.team) === t && S.has(a.id))
        z.classList.toggle('mut', !!S && !r)
    })
    if (!V.focusLayer || !V.focusLayer.isConnected) V.focusLayer = el('g', { id: 'focuslines' })
    else world.insertBefore(V.focusLayer, V.dotLayer)
    V.focusLayer.replaceChildren()
    if (V.FOCUS) {
        const k = relKinds(V.FOCUS)
        Object.entries(k.talk).forEach(([o, t]: any) => {
            const pts = msgPath(V.FOCUS, o)
            if (pts.length < 2) return
            const cls = t.out ? 'out' : t.side ? 'side' : 'msg',
                n = t.sent + t.recv
            const p = el(
                'path',
                {
                    class: 'fline ' + cls,
                    d: 'M' + pts.map((q?: any) => q.join(' ')).join(' L'),
                    'stroke-width': n >= 6 ? 5 : n >= 3 ? 3.5 : 2.5,
                },
                V.focusLayer,
            )
            if (t.sent) p.setAttribute('marker-end', `url(#arr-${cls})`)
            if (t.recv) p.setAttribute('marker-start', `url(#arr-${cls})`)
        })
    }
    // counts on the partners, relative to the focus
    A.concat(OUT).forEach((a?: any) => {
        if (!a.cnt) return
        if (V.FOCUS && a.id !== V.FOCUS) {
            const t = relKinds(V.FOCUS).talk[a.id]
            if (t) {
                a.cnt.textContent = `${t.recv}↓ ${t.sent}↑`
                a.cnt.setAttribute('fill', t.out ? 'var(--slate)' : 'var(--action)')
                a.cnt.style.display = V.LOD === 'far' ? 'none' : ''
            }
        }
    })
}
export function setFocus(id?: any) {
    V.FOCUS = id
    V.PREVIEW = null
    applyFocus()
}
export function fly(m?: any) {
    // the home draws no graph: nothing of it to update
    if (!op.g) return
    if (reduced() || V.view !== 'graph') return
    const pts = msgPath(m.f, m.to)
    if (pts.length < 2) return
    const segs: any = []
    let L = 0
    for (let i = 1; i < pts.length; i++) {
        const d = Math.hypot(pts[i][0] - pts[i - 1][0], pts[i][1] - pts[i - 1][1])
        segs.push(d)
        L += d
    }
    const dot = el('circle', { class: 'msgdot' + (m.side ? ' side' : ''), r: 6 * V.S }, V.dotLayer)
    const t0 = performance.now(),
        dur = 1400
    ;(function step(n?: any) {
        let d = Math.min(1, (n - t0) / dur) * L,
            i = 0
        while (i < segs.length - 1 && d > segs[i]) {
            d -= segs[i]
            i++
        }
        const f = segs[i] ? d / segs[i] : 0,
            a = pts[i],
            b = pts[i + 1]
        dot.setAttribute('cx', a[0] + (b[0] - a[0]) * f)
        dot.setAttribute('cy', a[1] + (b[1] - a[1]) * f)
        if (n - t0 < dur) requestAnimationFrame(step)
        else dot.remove()
    })(t0)
}
export function toast(t?: any) {
    const e = $('toast')
    put(e, markup`${markup`<b>${clock()}</b> ${t}`}`)
}
