// The scrubber: the 30-day band, the detail track, its ticks and density, the window's range. The
// approved design's code (site/test/reference/view.html), as a module.

import { DAY, DOW, NOWM, TODAY0, dateOf, dayStart, mclock, mday, mwhen } from './time'
import { A, GAPS, HISTEV, MSG, PAUSES, byId, inGap, stateAt } from './world'
import { W, winLabel } from './traffic'
import { V } from './state'
import { $, band, brushEl, detail, rangeEl, trackEl } from './els'
import { put } from './dom'
import { markup, type Html } from './html'

// working agents each hour, and the notable events, of the timeline as first read (load.ts)
export let HOURLY = new Uint8Array(0)
export let EVENTS: any[] = []
export function events(): void {
    HOURLY = (() => {
        const h = new Uint8Array(NOWM / 60 + 1)
        for (let i = 0; i < h.length; i++) {
            const m = i * 60 + 30
            h[i] = A.filter((a?: any) => stateAt(a, m) === 'working').length
        }
        return h
    })()
    EVENTS = (() => {
        const ev: any = []
        A.forEach((a?: any) =>
            a.plan.forEach(([f, s]: any, i?: any) => {
                if (f <= 0 || f > NOWM) return
                const prev = i ? a.plan[i - 1][1] : null
                if (s === 'crashed') ev.push({ m: f, id: a.id, k: 'crashed' })
                else if (s === 'starting' && prev === 'crashed')
                    ev.push({ m: f, id: a.id, k: 'restart' })
                else if (s === 'starting') ev.push({ m: f, id: a.id, k: 'starting' })
                else if (s === 'exited') ev.push({ m: f, id: a.id, k: 'exited' })
            }),
        )
        HISTEV.forEach((e?: any) => ev.push({ m: e.m, id: e.id, k: 'compact' }))
        PAUSES.forEach(([a, b, n]: any) => ev.push({ m: a, k: 'pause', n, end: b }))
        return ev.sort((p?: any, q?: any) => p.m - q.m)
    })()
}
export const evIn = (b0?: any, b1?: any) => EVENTS.filter((e?: any) => e.m >= b0 && e.m < b1)
export function fixDetail(force?: any) {
    const w = W(),
        S = Math.min(NOWM, Math.max(120, Math.round(w * 4)))
    if (force || V.scrubM - w < V.DS || V.scrubM > V.DE) {
        V.DE = Math.min(NOWM, V.scrubM + Math.round(S * 0.2))
        V.DS = Math.max(0, V.DE - S)
        if (V.DE - V.DS < S) V.DE = Math.min(NOWM, V.DS + S)
    }
    drawTrack()
}
export const TSTEPS: any = [5, 15, 30, 60, 180, 360, 720, DAY, 2 * DAY, 7 * DAY]
export function tickStep() {
    const w = detail.getBoundingClientRect().width || 600,
        S = V.DE - V.DS,
        minPx = innerWidth < 700 ? 64 : 72
    return TSTEPS.find((t?: any) => (S / t) * minPx <= w) || 7 * DAY
}
export function drawTicks() {
    const st = tickStep(),
        S = V.DE - V.DS,
        out: any = []
    let t = Math.ceil((V.DS - TODAY0) / st) * st + TODAY0
    if (st >= DAY) t = dayStart(V.DS) + DAY
    for (; t <= V.DE; t += st) {
        const lbl =
            st >= DAY
                ? `${DOW[dateOf(t).getDay()]} ${dateOf(t).getDate()}`
                : (((t - TODAY0) % DAY) + DAY) % DAY === 0
                  ? `${DOW[dateOf(t).getDay()]} ${dateOf(t).getDate()}`
                  : mclock(t)
        out.push({ x: (t - V.DS) / S, lbl })
    }
    put(
        $('ticks'),
        markup`${out.filter((o?: any) => o.x > 0.06 && o.x < 0.94).map((o?: any) => markup`<span data-css="left:${(o.x * 100).toFixed(2)}%">${o.lbl}</span>`)}`,
    )
}
export function drawBand() {
    const p: Html[] = []
    const H = 10
    for (let d = 0; d <= 30; d++) {
        const ds = TODAY0 - (30 - d) * DAY,
            wd = dateOf(ds + 720).getDay()
        if (wd === 0 || wd === 6)
            p.push(
                markup`<rect x="${Math.max(0, ds / 60)}" y="0" width="24" height="${H}" fill="var(--sunk)"/>`,
            )
    }
    for (let i = 0; i < HOURLY.length; i++) {
        const v = HOURLY[i]
        if (v && !inGap(i * 60 + 30))
            p.push(
                markup`<rect x="${i}" y="${H - v * 0.45}" width="1" height="${v * 0.45}" fill="var(--good)" opacity=".55"/>`,
            )
    }
    GAPS.forEach(([a, b]: any) => {
        p.push(
            markup`<rect x="${a / 60}" y="0" width="${(b - a) / 60}" height="${H}" fill="url(#hatch)"/>`,
        )
    })
    for (let d = 0; d <= 30; d++) {
        const ds = TODAY0 - (30 - d) * DAY
        if (ds > 0)
            p.push(
                markup`<rect x="${ds / 60}" y="0" width=".35" height="${H}" fill="var(--grey)" opacity=".7"/>`,
            )
    }
    PAUSES.forEach(([a, b]: any) => {
        p.push(
            markup`<rect x="${a / 60}" y="0" width="${(b - a) / 60}" height="2" fill="var(--attn)"/>`,
        )
    })
    EVENTS.filter((e?: any) => e.k === 'crashed').forEach((e?: any) => {
        p.push(markup`<rect x="${e.m / 60 - 0.6}" y="0" width="1.6" height="3" fill="var(--bad)"/>`)
    })
    p.push(
        markup`<rect x="${(V.scrubM - W()) / 60}" y="${H - 2}" width="${Math.max(0.8, W() / 60)}" height="2" fill="var(--action)"/>`,
    )
    put(band, markup`${p}`)
}
export function drawDensity() {
    const S = V.DE - V.DS,
        n = 120,
        bw = S / n
    const p: Html[] = []
    for (let i = 0; i < n; i++) {
        const m = V.DS + i * bw + bw / 2
        if (m > NOWM) break
        if (inGap(m)) continue
        const v = A.filter((a?: any) => stateAt(a, m) === 'working').length
        if (v)
            p.push(
                markup`<rect x="${i}" y="${8 - v * 0.36}" width=".8" height="${v * 0.36}" fill="var(--good)" opacity=".5"/>`,
            )
    }
    MSG.forEach((x?: any) => {
        if (x.m >= V.DS && x.m <= V.DE)
            p.push(
                markup`<rect x="${(((x.m - V.DS) / S) * n).toFixed(2)}" y="0" width=".5" height="2" fill="${x.out ? 'var(--slate)' : 'var(--action)'}"/>`,
            )
    })
    EVENTS.forEach((e?: any) => {
        if (
            e.m >= V.DS &&
            e.m <= V.DE &&
            (e.k === 'crashed' || e.k === 'restart' || e.k === 'pause')
        )
            p.push(
                markup`<rect x="${(((e.m - V.DS) / S) * n - 0.4).toFixed(2)}" y="0" width="1" height="8" fill="${e.k === 'pause' ? 'var(--attn)' : 'var(--bad)'}" opacity=".9"/>`,
            )
    })
    GAPS.forEach(([a, b]: any) => {
        if (b > V.DS && a < V.DE) {
            const x0 = Math.max(0, ((a - V.DS) / S) * n),
                x1 = Math.min(n, ((b - V.DS) / S) * n)
            p.push(markup`<rect x="${x0}" y="0" width="${x1 - x0}" height="8" fill="url(#hatch)"/>`)
        }
    })
    $('density').setAttribute('viewBox', `0 0 ${n} 8`)
    put($('density'), markup`${p}`)
    drawGapLabels()
}
export function drawGapLabels() {
    const S = V.DE - V.DS
    put(
        $('gaplabels'),
        markup`${GAPS.filter(([a, b]: any) => b > V.DS && a < V.DE).map(([a, b]: any) => {
            const l = Math.max(0, (a - V.DS) / S),
                r = Math.min(1, (b - V.DS) / S)
            return (r - l) * detail.getBoundingClientRect().width > 60
                ? markup`<span class="gaplab" data-css="left:${(l * 100).toFixed(2)}%;width:${((r - l) * 100).toFixed(2)}%" data-tip="No data|${mwhen(a)} – ${mwhen(b)}|${GAPS.find((g?: any) => g[0] === a)[2]}">no data</span>`
                : ''
        })}`,
    )
}
export function drawTrack() {
    const S = V.DE - V.DS,
        w = W(),
        l = (V.scrubM - w - V.DS) / S,
        r = (V.scrubM - V.DS) / S,
        cl = Math.max(0, l),
        cr = Math.min(1, r)
    rangeEl.style.left = cl * 100 + '%'
    rangeEl.style.width = Math.max(0, (cr - cl) * 100) + '%'
    rangeEl.classList.toggle('clipl', l < 0)
    $('rl').textContent = mwhen(Math.max(0, V.scrubM - w))
    $('rr').textContent = mwhen(V.scrubM)
    const px = (cr - cl) * detail.getBoundingClientRect().width
    rangeEl.classList.toggle('narrow', px < 170)
    rangeEl.classList.toggle('tiny', px < 80)
    brushEl.style.left = (V.DS / NOWM) * 100 + '%'
    brushEl.style.width = Math.max(0.4, ((V.DE - V.DS) / NOWM) * 100) + '%'
    trackEl.setAttribute(
        'aria-valuetext',
        `${V.past ? 'Replaying' : 'Live'}: the last ${winLabel()}, ${V.past ? 'as at ' + mday(V.scrubM) + ' ' + mclock(V.scrubM) : 'live'}`,
    )
    drawTicks()
    drawBand()
    drawDensity()
}
export function updateMode() {
    const sc = $('scrub')
    sc.classList.toggle('past', V.past)
    $('modetxt').textContent = V.past ? 'REPLAY' : 'LIVE'
    $('modesub').textContent = V.past
        ? `Replaying ${mday(V.scrubM)} ${mclock(V.scrubM)} · ${winLabel()} window${inGap(V.scrubM) ? ' · no data here' : ''}`
        : `the last ${winLabel()}`
    $('golive').hidden = !V.past
    document
        .querySelectorAll('#presets [data-win], #pop-time [data-win]')
        .forEach((b?: any) => b.setAttribute('aria-pressed', b.dataset.win === V.WINK))
    $('datebtn').textContent = (V.past ? mday(V.scrubM) : 'Today') + ' ▾'
    // the ticker: in replay, the last message at or before T inside the window
    if (V.past) {
        const m = MSG.filter((x?: any) => x.m <= V.scrubM && x.m > V.scrubM - W()).pop()
        put(
            $('toast'),
            markup`${m ? markup`<b>${mwhen(m.m)}</b> ${byId[m.f].n} → ${byId[m.to].n}: <span data-content>${m.s}</span>` : 'No messages in this window'}`,
        )
        $('toast').dataset.m = m ? m.m : ''
    }
}
