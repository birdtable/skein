// The window, the messages in it, and the traffic lines they draw on the graph. The approved
// design's code (site/test/reference/view.html), as a module.

import { op } from './layout'
import { V, WINDEF } from './state'
import { liveEnd, visible } from './common'
import { dayStart, isToday, mday } from './time'
import { A, MSG, byId, byName } from './world'
import { labels } from './labels'
import { el } from './marks'
import { openChat } from './chat'

export const W = () =>
    V.WINK === 'today' ? Math.max(1, liveEnd() - dayStart(liveEnd())) : WINDEF[V.WINK]![0]
export const winLabel = () =>
    V.WINK === 'today' && !isToday(liveEnd()) ? mday(liveEnd()) : WINDEF[V.WINK]![1]
export function inWin(m?: any) {
    const end = liveEnd(),
        t = m.m
    return t <= end && t > end - W()
}
export function chain(id?: any) {
    const c: any = []
    let a = byId[id]
    while (a) {
        c.push(a.id)
        a = a.up === 'operator' ? null : byName[a.up]
    }
    c.push('op')
    return c
}
export function perAgent() {
    const per: any = {}
    MSG.filter(inWin).forEach((m?: any) => {
        ;[m.f, m.to].forEach((id?: any) => {
            const v = (per[id] = per[id] || { inn: 0, out: 0, side: 0 })
            if (id === m.to) v.inn++
            else v.out++
            if (m.side) v.side++
        })
    })
    return per
}
export function traffic() {
    // the home draws no graph: nothing of it to update
    if (!op.g) return
    V.trafficLayer.replaceChildren()
    A.forEach((a?: any) => {
        if (V.edgeEls[a.id]) V.edgeEls[a.id].classList.toggle('quiet', V.showMsgs)
    })
    labels()
    if (!V.showMsgs) return
    const per = perAgent()
    Object.entries(per).forEach(([id, v]: any) => {
        const a = byId[id],
            pts = V.ROUTE[id]
        if (!pts || !visible(a)) return
        const n = v.inn + v.out,
            w = n >= 6 ? 6 : n >= 3 ? 4 : 2.5
        const tp = el(
            'path',
            {
                class: 'traffic tr' + (v.side ? ' side' : '') + (a.inner_ ? ' inner' : ''),
                d: 'M' + pts.map((q?: any) => q.join(' ')).join(' L'),
                'stroke-width': w,
                'data-ag': id,
            },
            V.trafficLayer,
        )
        tp.addEventListener('click', (e?: any) => {
            e.stopPropagation()
            openChat({ agent: id })
        })
    })
}
