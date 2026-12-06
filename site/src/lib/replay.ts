// Replay: T moved by the track, the band, the keyboard and play. The approved design's code
// (site/test/reference/view.html), as a module.

import { DAY, NOWM, dayStart, fmtDur, mwhen } from './time'
import { A, MSG, byId, segStart } from './world'
import { presentKey, offIn, stateNow } from './present'
import { V, WINDEF } from './state'
import { rebuild } from './live'
import { moment } from './load'
import { apply, setCols } from './zoom'
import { visible } from './common'
import { markSel } from './sheet'
import { labels } from './labels'
import { applyFocus, fly } from './focus'
import { header } from './header'
import { renderPanel } from './panel'
import { W, traffic } from './traffic'
import { renderList } from './list'
import { drawTrack, fixDetail, updateMode } from './track'
import { $, band, detail, playBtn, trackEl } from './els'
import { bucket, setWin } from './win'
import { Tip } from './tips'
import { put } from './dom'
import { markup } from './html'

export function showAt(m?: any) {
    m = Math.max(0, Math.min(NOWM, Math.round(m)))
    const was = presentKey()
    V.past = m < NOWM
    V.scrubM = m
    A.forEach((a?: any) => {
        if (a.liveS === undefined) {
            a.liveS = a.s
            a.liveCtx = a.ctx
            a.liveSince = a.since
            a.liveAt = a.at
            a.liveStep = a.step
        }
        const s = stateNow(a, m)
        const hide = s === null || offIn(a, s)
        a.g.style.display = hide ? 'none' : ''
        if (V.edgeEls[a.id]) V.edgeEls[a.id].style.display = hide ? 'none' : ''
        if (s !== null && s !== a.s) {
            a.s = s
            rebuild(a)
        }
        if (V.past) {
            a.ctx = a.hctx[m]
            a.since = m - segStart(a, m)
            a.at = mwhen(segStart(a, m))
            // the step it was on, its turns and its log at T come with the moment (moment())
        } else {
            a.ctx = a.liveCtx
            a.pastLog = null
            if (a.liveSince !== undefined) a.since = a.liveSince
            if (a.liveAt !== undefined) a.at = a.liveAt
            a.step = a.liveStep
        }
    })
    if (presentKey() !== was) {
        V.BEST = null
        setCols(V.NCOL, true)
        apply()
    }
    if (V.selected && !visible(byId[V.selected])) {
        V.mode = 'overview'
        V.selected = null
        markSel()
    }
    labels()
    applyFocus()
    header()
    renderPanel()
    traffic()
    renderList()
    if (V.scrubM < V.DS + W() * 0 || V.scrubM > V.DE) fixDetail(true)
    else drawTrack()
    updateMode()
    if (V.past && W() <= 240 && !V.rdrag)
        MSG.filter((x?: any) => {
            const d = m - x.m
            return d >= 0 && d < 4
        }).forEach(fly)
    moment()
}
export function goLive() {
    stopPlay()
    showAt(NOWM)
    fixDetail(true)
}
export const detM = (x?: any) => {
    const r = detail.getBoundingClientRect()
    return V.DS + ((x - r.left) / r.width) * (V.DE - V.DS)
}
export const rEnd = (e?: any) => {
    if (!V.rdrag) return
    const d = V.rdrag
    V.rdrag = null
    if (d.moved < 3 && d.kind === 'click') showAt(detM(e.clientX))
    fixDetail(false)
}
export const bandM = (x?: any) => {
    const r = band.getBoundingClientRect()
    return Math.max(0, Math.min(NOWM, ((x - r.left) / r.width) * NOWM))
}
export let player: any = null,
    acc = 0
export function stopPlay() {
    clearInterval(player)
    player = null
    put(playBtn, markup`${markup`▶<span class="lbl">Play</span>`}`)
    playBtn.setAttribute('aria-label', 'Play forward from T')
}

export function init(): void {
    $('golive').onclick = goLive
    detail.addEventListener('pointerdown', (e?: any) => {
        e.preventDefault()
        stopPlay()
        const m = detM(e.clientX),
            w = W(),
            edge = e.target.closest('.e')
        V.rdrag = {
            x: e.clientX,
            moved: 0,
            kind: edge
                ? edge.classList.contains('l')
                    ? 'start'
                    : 'end'
                : e.target.closest('#range')
                  ? 'move'
                  : 'click',
            off: V.scrubM - m,
            start: V.scrubM - w,
        }
        try {
            detail.setPointerCapture(e.pointerId)
        } catch (_: any) {}
    })
    detail.addEventListener('pointermove', (e?: any) => {
        if (!V.rdrag) return
        V.rdrag.moved = Math.max(V.rdrag.moved, Math.abs(e.clientX - V.rdrag.x))
        if (V.rdrag.moved < 3) return
        const m = detM(e.clientX)
        if (V.rdrag.kind === 'move' || V.rdrag.kind === 'click') {
            if (V.rdrag.kind === 'click') ((V.rdrag.kind = 'move'), (V.rdrag.off = W() / 2))
            showAt(m + V.rdrag.off)
        } else if (V.rdrag.kind === 'start') {
            const w = Math.max(30, Math.round(V.scrubM - m))
            WINDEF.custom = [w, fmtDur(w)]
            V.WINK = 'custom'
            showAt(V.scrubM)
        } else if (V.rdrag.kind === 'end') {
            const w = Math.max(30, Math.round(m - V.rdrag.start))
            WINDEF.custom = [w, fmtDur(w)]
            V.WINK = 'custom'
            showAt(V.rdrag.start + w)
        }
        drawTrack()
    })
    detail.addEventListener('pointerup', rEnd)
    detail.addEventListener('pointercancel', () => {
        V.rdrag = null
    })
    detail.addEventListener('dblclick', (e?: any) => {
        showAt(detM(e.clientX) + W() / 2)
        fixDetail(false)
    })
    $('ovband').addEventListener('pointerdown', (e?: any) => {
        e.preventDefault()
        stopPlay()
        const edge = e.target.closest('.e')
        V.bdrag = {
            x: e.clientX,
            moved: 0,
            kind: edge
                ? edge.classList.contains('l')
                    ? 'l'
                    : 'r'
                : e.target.closest('#brush')
                  ? 'pan'
                  : 'click',
            m0: bandM(e.clientX),
            ds: V.DS,
            de: V.DE,
        }
        try {
            $('ovband').setPointerCapture(e.pointerId)
        } catch (_: any) {}
    })
    $('ovband').addEventListener('pointermove', (e?: any) => {
        if (!V.bdrag) return
        V.bdrag.moved = Math.max(V.bdrag.moved, Math.abs(e.clientX - V.bdrag.x))
        if (V.bdrag.moved < 3) return
        const m = bandM(e.clientX),
            d = m - V.bdrag.m0
        if (V.bdrag.kind === 'pan' || V.bdrag.kind === 'click') {
            const S = V.bdrag.de - V.bdrag.ds
            V.DS = Math.max(0, Math.min(NOWM - S, V.bdrag.ds + d))
            V.DE = V.DS + S
        } else if (V.bdrag.kind === 'l') {
            V.DS = Math.max(0, Math.min(V.DE - 60, m))
        } else {
            V.DE = Math.min(NOWM, Math.max(V.DS + 60, m))
        }
        // the window stays inside what the detail track shows
        if (V.scrubM > V.DE) showAt(V.DE)
        else if (V.scrubM - W() < V.DS && V.scrubM < V.DS + W()) showAt(Math.min(V.DE, V.DS + W()))
        drawTrack()
    })
    $('ovband').addEventListener('pointerup', (e?: any) => {
        if (!V.bdrag) return
        const d = V.bdrag
        V.bdrag = null
        if (d.moved < 3) {
            const day = dayStart(bandM(e.clientX))
            V.DS = Math.max(0, day)
            V.DE = Math.min(NOWM, day + DAY)
            if (V.scrubM < V.DS || V.scrubM > V.DE) showAt(Math.min(NOWM, day + DAY - 1))
            drawTrack()
        }
    })
    trackEl.addEventListener('keydown', (e?: any) => {
        const b = bucket()
        let m: any = null
        if (e.key === ' ') {
            e.preventDefault()
            playBtn.click()
            return
        }
        if (e.key === 'ArrowLeft') m = V.scrubM - (e.shiftKey ? W() : b)
        else if (e.key === 'ArrowRight') m = V.scrubM + (e.shiftKey ? W() : b)
        else if (e.key === 'Home') m = V.DS + W()
        else if (e.key === 'End') m = NOWM
        if (m == null) return
        e.preventDefault()
        stopPlay()
        showAt(m)
        Tip.track(V.scrubM, true)
    })
    playBtn.onclick = () => {
        if (player) {
            stopPlay()
            return
        }
        if (!V.past) (showAt(Math.max(0, NOWM - W())), fixDetail(true))
        const sp = +$('speed').value
        acc = 0
        put(playBtn, markup`${markup`❚❚<span class="lbl">Pause</span>`}`)
        playBtn.setAttribute('aria-label', 'Pause')
        player = setInterval(() => {
            acc += (sp * 0.25) / 60
            const step = Math.floor(acc)
            if (!step) return
            acc -= step
            const n = V.scrubM + step
            if (n >= NOWM) {
                goLive()
                return
            }
            showAt(n)
        }, 250)
    }
    document.querySelectorAll('[data-win]').forEach((b?: any) => {
        if (b.closest('#presets') || b.closest('#pop-time')) b.onclick = () => setWin(b.dataset.win)
    })
    addEventListener('keydown', (e?: any) => {
        if (e.key === ' ' && document.activeElement === document.body) {
            e.preventDefault()
            playBtn.click()
        }
    })
}
