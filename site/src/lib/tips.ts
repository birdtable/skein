// Readouts: on hover with a pointer, on press and drag on touch. The approved design's code
// (site/test/reference/view.html), as a module.

import { $, band, detail, trackEl } from './els'
import { put } from './dom'
import { markup } from './html'
import { liveEnd } from './common'
import { A, MSG, RUNNING, byId, inGap, stateAt } from './world'
import { NOWM, fmtDur, mclock, mday, mwhen } from './time'
import { evIn } from './track'
import { V } from './state'
import { W } from './traffic'
import { NS } from './dom'

// made in the design's order, after the track's own listeners (start.ts), so a drag moves T
// before the readout reads it
export let Tip: any
export function init(): void {
    Tip = (() => {
        const el = document.createElement('div')
        el.id = 'tip'
        el.className = 'tip'
        el.setAttribute('role', 'tooltip')
        el.hidden = true
        document.body.appendChild(el)
        const guide = document.createElement('div')
        guide.className = 'guide'
        guide.hidden = true
        trackEl.appendChild(guide)
        let timer: any = null,
            warmUntil = 0
        const render = (lines?: any) => {
            put(
                el,
                markup`${lines.filter(Boolean).map((l?: any, i?: any) => (i ? markup`<span>${l}</span>` : markup`<b>${l}</b>`))}`,
            )
        }
        // above the hovered point, else below; always 8px inside the viewport; never on the point itself
        function place(x?: any, avoid?: any) {
            el.hidden = false
            const r = el.getBoundingClientRect()
            let left = Math.max(8, Math.min(innerWidth - 8 - r.width, x - r.width / 2))
            let top = avoid.top - 8 - r.height
            if (top < 8) top = avoid.bottom + 8
            if (top + r.height > innerHeight - 8) top = Math.max(8, innerHeight - 8 - r.height)
            el.style.left = left + 'px'
            el.style.top = top + 'px'
        }
        function show(lines?: any, x?: any, avoid?: any, instant?: any) {
            clearTimeout(timer)
            const go = () => {
                render(lines)
                place(x, avoid)
                warmUntil = Date.now() + 700
            }
            if (instant || !el.hidden || Date.now() < warmUntil) go()
            else timer = setTimeout(go, 150)
        }
        function hide() {
            clearTimeout(timer)
            if (!el.hidden) warmUntil = Date.now() + 500
            el.hidden = true
            guide.hidden = true
        }
        function guideAt(clientX?: any) {
            const r = trackEl.getBoundingClientRect()
            guide.hidden = false
            guide.style.left = Math.max(0, Math.min(r.width, clientX - r.left)) + 'px'
        }
        // what happened in [b0,b1)
        function readout(m?: any, Bk?: any, title?: any) {
            const g = inGap(m)
            if (g)
                return [
                    title || `${mday(m)} ${mclock(m)}`,
                    'no data',
                    g[2],
                    `${mwhen(g[0])} – ${mwhen(g[1])}`,
                ]
            const b0 = m - Bk / 2,
                b1 = m + Bk / 2,
                run = A.filter((a?: any) => RUNNING.has(stateAt(a, m) ?? '')).length,
                work = A.filter((a?: any) => stateAt(a, m) === 'working').length
            const ms = MSG.filter((x?: any) => x.m >= b0 && x.m < b1),
                ev = evIn(b0, b1),
                cnt = (k?: any) => ev.filter((e?: any) => e.k === k).length
            const wm = Math.round(work * Bk),
                toks = wm * 1.6
            const notable = ev
                .filter((e?: any) => ['crashed', 'restart', 'pause'].includes(e.k))
                .slice(0, 2)
                .map((e?: any) =>
                    e.k === 'pause'
                        ? `${e.n}: ${mwhen(e.m)} to ${mwhen(e.end)}`
                        : `${e.k === 'crashed' ? 'stopped unexpectedly' : 'restarted'}: ${byId[e.id].n}, ${mwhen(e.m)}`,
                )
            return [
                title || `${mday(m)} ${mclock(m)}`,
                `${run} running · ${work} working`,
                `${ms.length} message${ms.length === 1 ? '' : 's'}${ms.filter((x?: any) => x.side).length ? ` · ${ms.filter((x?: any) => x.side).length} sideways` : ''}${ms.filter((x?: any) => x.out).length ? ` · ${ms.filter((x?: any) => x.out).length} outside` : ''} in ${fmtDur(Math.max(1, Math.round(Bk)))}`,
                [
                    cnt('starting') && `${cnt('starting')} started`,
                    cnt('exited') && `${cnt('exited')} exited`,
                    cnt('crashed') && `${cnt('crashed')} failed`,
                    cnt('compact') &&
                        `${cnt('compact')} compaction${cnt('compact') === 1 ? '' : 's'}`,
                ]
                    .filter(Boolean)
                    .join(' · ') || 'no starts, exits or failures',
                // the example data's estimate; a machine's tokens are not on the timeline
                ...(V.demo
                    ? [
                          `≈ ${toks >= 1000 ? (toks / 1000).toFixed(1) + 'M' : Math.round(toks) + 'k'} tokens written`,
                      ]
                    : []),
                ...notable,
            ]
        }
        const bandM = (x?: any) => {
            const r = band.getBoundingClientRect()
            return Math.max(0, Math.min(NOWM, ((x - r.left) / r.width) * NOWM))
        }
        const dM = (x?: any) => {
            const r = detail.getBoundingClientRect()
            return Math.max(V.DS, Math.min(V.DE, V.DS + ((x - r.left) / r.width) * (V.DE - V.DS)))
        }
        const xOf = (m?: any) => {
            const r = detail.getBoundingClientRect()
            return r.left + ((m - V.DS) / (V.DE - V.DS)) * r.width
        }
        function bandTip(e?: any, instant?: any) {
            const m = bandM(e.clientX),
                r = band.getBoundingClientRect()
            guideAt(e.clientX)
            const onBrush = e.target.closest && e.target.closest('#brush .e')
            const lines = onBrush
                ? [
                      onBrush.classList.contains('l') ? 'Detail starts' : 'Detail ends',
                      mwhen(onBrush.classList.contains('l') ? V.DS : V.DE),
                      'drag to change what the track shows',
                  ]
                : readout(m, 60).concat(['click: zoom the track to this day'])
            show(lines, e.clientX, { top: r.top - 2, bottom: r.bottom + 2 }, instant)
        }
        function detTip(clientX?: any, instant?: any, target?: any) {
            const r = detail.getBoundingClientRect()
            guideAt(clientX)
            const edge = target && target.closest && target.closest('#range .e')
            const lines = edge
                ? [
                      edge.classList.contains('l') ? 'Window starts' : 'Window ends (T)',
                      mwhen(edge.classList.contains('l') ? V.scrubM - W() : V.scrubM),
                      `window ${fmtDur(W())} · drag to resize`,
                  ]
                : readout(dM(clientX), Math.max(1, (V.DE - V.DS) / 120))
            show(lines, clientX, { top: r.top - 12, bottom: r.bottom }, instant)
        }
        $('ovband').addEventListener('pointermove', (e?: any) => {
            if (e.pointerType === 'mouse' || V.bdrag) bandTip(e, !!V.bdrag)
        })
        $('ovband').addEventListener('pointerleave', () => {
            if (!V.bdrag) hide()
        })
        $('ovband').addEventListener('pointerup', (e?: any) => {
            if (e.pointerType !== 'mouse') setTimeout(hide, 1200)
        })
        detail.addEventListener('pointermove', (e?: any) => {
            if (e.pointerType === 'mouse' || V.rdrag) detTip(e.clientX, !!V.rdrag, e.target)
        })
        detail.addEventListener('pointerleave', () => {
            if (!V.rdrag) hide()
        })
        detail.addEventListener('pointerup', (e?: any) => {
            if (e.pointerType !== 'mouse') setTimeout(hide, 1200)
        })
        // anything with data-tip: heatmap cells, bars, stats
        let tipTarget: any = null
        document.addEventListener('pointerover', (e?: any) => {
            const t = e.target.closest && e.target.closest('[data-tip]')
            if (t === tipTarget) return
            tipTarget = t
            if (!t) {
                if (!e.target.closest('#ovband,#detail,.spark')) hide()
                return
            }
            const r = t.getBoundingClientRect()
            show(t.dataset.tip.split('|'), r.left + r.width / 2, r, e.pointerType !== 'mouse')
        })
        document.addEventListener('pointerdown', (e?: any) => {
            const t = e.target.closest && e.target.closest('[data-tip]')
            if (t && e.pointerType !== 'mouse') {
                const r = t.getBoundingClientRect()
                show(t.dataset.tip.split('|'), r.left + r.width / 2, r, true)
            }
        })
        // sparklines: a crosshair with the value and the time
        document.addEventListener('pointermove', (e?: any) => {
            const sp = e.target.closest && e.target.closest('svg.spark[data-spark]')
            if (!sp) return
            const r = sp.getBoundingClientRect(),
                vals = sp.dataset.spark.split(',').map(Number),
                i = Math.max(
                    0,
                    Math.min(
                        vals.length - 1,
                        Math.round(((e.clientX - r.left) / r.width) * (vals.length - 1)),
                    ),
                )
            let ch = sp.querySelector('line.ch')
            if (!ch) {
                ch = document.createElementNS(NS, 'line')
                ch.setAttribute('class', 'ch')
                ch.setAttribute('y1', 0)
                ch.setAttribute('y2', 40)
                sp.appendChild(ch)
            }
            const x = i * (300 / (vals.length - 1))
            ch.setAttribute('x1', x)
            ch.setAttribute('x2', x)
            const t = liveEnd() - (vals.length - 1 - i)
            show(
                [
                    `${mclock(t)}`,
                    sp.dataset.unit
                        ? `${vals[i]} ${sp.dataset.unit}`
                        : `${vals[i]} ${vals[i] === 1 ? 'turn' : 'turns'} a minute`,
                ],
                r.left + (i / (vals.length - 1)) * r.width,
                r,
                true,
            )
        })
        document.addEventListener('pointerout', (e?: any) => {
            const sp = e.target.closest && e.target.closest('svg.spark')
            if (sp && !sp.contains(e.relatedTarget)) {
                const ch = sp.querySelector('line.ch')
                if (ch) ch.remove()
                hide()
            }
        })
        addEventListener('scroll', hide, true)
        addEventListener('keydown', (e?: any) => {
            if (e.key === 'Escape') hide()
        })
        return {
            show,
            hide,
            el,
            track: (m?: any, instant?: any) => detTip(xOf(m), instant),
            readout,
        }
    })()
}
