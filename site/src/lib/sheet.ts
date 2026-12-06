// The panel as a rail on wide screens and a sheet on narrow ones, and selecting an agent. The
// approved design's code (site/test/reference/view.html), as a module.

import { V } from './state'
import { $, ibody, ihead, narrow, panel, store } from './els'
import { renderPanel } from './panel'
import { renderList } from './list'
import { A, byId } from './world'
import { applyFocus } from './focus'
import { crumbs } from './names'
import { ensureVisible, zoomTo } from './zoom'
import { openChat } from './chat'
import { moment } from './load'

export function setPanel(open?: any, persist?: any) {
    V.panelOpen = open
    if (persist !== false) store.set('skein-view.panel', open ? 'open' : 'closed')
    if (open) {
        if (narrow() && !['mini', 'peek', 'half', 'full'].includes(V.snap)) V.snap = 'peek'
        renderPanel()
    }
    layoutPanel()
    renderList()
}
export function layoutPanel() {
    const n = narrow()
    panel.hidden = !V.panelOpen
    document.body.classList.toggle('panel-open', V.panelOpen)
    $('panelbtn').setAttribute('aria-pressed', V.panelOpen)
    $('edgetab').hidden = V.panelOpen
    $('chatbtn').setAttribute('aria-pressed', V.panelOpen && V.mode === 'chat')
    $('sumbtn').classList.toggle('on', V.panelOpen && V.mode === 'overview')
    if (document.body.classList.contains('home')) $('acctbtn').removeAttribute('aria-pressed')
    else $('acctbtn').setAttribute('aria-pressed', V.panelOpen && V.mode === 'accounts')
    if (n && V.panelOpen) sizeSheet()
    else {
        document.body.classList.remove('sheet-low', 'sheet-up')
        panel.style.removeProperty('height')
        V.sheetH = 0
    }
}
export function sheetAvail() {
    return Math.max(
        120,
        $('scrub').getBoundingClientRect().top - $('top').getBoundingClientRect().bottom - 8,
    )
}
export function snapH(s?: any) {
    if (!narrow() || !V.panelOpen) return 0
    const was = panel.dataset.snap
    panel.dataset.snap = ''
    const av = sheetAvail(),
        hd = $('handle').offsetHeight || 22,
        tt = ihead.querySelector('.ititle')
    const mini = Math.min(av, hd + (tt ? tt.offsetHeight : 44) + 10),
        peek = Math.min(av, Math.max(mini, hd + ihead.offsetHeight))
    panel.dataset.snap = was
    return (
        { closed: 0, mini, peek, half: Math.max(peek, Math.round(av * 0.55)), full: av } as Record<
            string,
            any
        >
    )[s]
}
export function sizeSheet(h?: any) {
    panel.dataset.snap = V.snap
    const H = h != null ? h : snapH(V.snap)
    V.sheetH = H
    panel.style.height = H + 'px'
    document.documentElement.style.setProperty('--sheet-h', H + 'px')
    panel.dataset.snap = V.snap
    document.body.classList.toggle('sheet-low', ['mini', 'peek'].includes(V.snap))
    document.body.classList.toggle('sheet-up', ['half', 'full'].includes(V.snap))
}
export function sdStart(e?: any) {
    if (!narrow()) return
    if (e.target.closest('a,input,select,button:not(.handle)')) return
    V.sd = { y: e.clientY, h: panel.getBoundingClientRect().height, m: 0 }
    panel.classList.add('dragging')
    try {
        e.currentTarget.setPointerCapture(e.pointerId)
    } catch (_: any) {}
}
export function sdMove(e?: any) {
    if (!V.sd) return
    const dy = e.clientY - V.sd.y
    V.sd.m = Math.max(V.sd.m, Math.abs(dy))
    panel.style.height = Math.max(0, Math.min(sheetAvail(), V.sd.h - dy)) + 'px'
}
export function sdEnd() {
    if (!V.sd) return
    const ph = parseFloat(panel.style.height),
        H = Number.isFinite(ph) ? ph : V.sd.h,
        m = V.sd.m
    V.sd = null
    panel.classList.remove('dragging')
    if (m < 6) {
        V.snap =
            ({ mini: 'peek', peek: 'half', half: 'full', full: 'peek' } as Record<string, any>)[
                V.snap
            ] || 'peek'
        sizeSheet()
        return
    }
    const c = ['closed', 'mini', 'peek', 'half', 'full'].map((s?: any) => [s, snapH(s)])
    c[0]![1] = Math.max(0, c[1]![1] - 40)
    const best = c.reduce((b?: any, x?: any) => (Math.abs(x[1] - H) < Math.abs(b[1] - H) ? x : b))
    if (best[0] === 'closed') {
        setPanel(false)
        return
    }
    V.snap = best[0]
    sizeSheet()
}
export function markSel() {
    A.forEach((a?: any) => a.g.classList.toggle('sel', a.id === V.selected))
    if (typeof applyFocus === 'function') {
        V.FOCUS = V.mode === 'agent' ? V.selected : null
        applyFocus()
    }
}
export function toOverview() {
    V.mode = 'overview'
    V.selected = null
    markSel()
    crumbs()
    if (V.panelOpen) {
        renderPanel()
        layoutPanel()
    }
    renderList()
}
export function openOverview(focusNeeds?: any) {
    V.mode = 'overview'
    V.selected = null
    markSel()
    crumbs()
    if (narrow()) V.snap = focusNeeds ? 'half' : ['half', 'full'].includes(V.snap) ? V.snap : 'peek'
    if (!V.panelOpen) ((V.panelOpen = true), store.set('skein-view.panel', 'open'))
    renderPanel()
    layoutPanel()
    renderList()
    if (focusNeeds) {
        const n = $('needs')
        if (n) ibody.scrollTop = Math.max(0, n.offsetTop - 8)
    }
}
/** The accounts in the panel's place, as an agent takes it; again, back to the overview. */
export function openAccounts() {
    if (V.panelOpen && V.mode === 'accounts') {
        toOverview()
        return
    }
    V.mode = 'accounts'
    V.selected = null
    markSel()
    crumbs()
    if (narrow()) V.snap = ['half', 'full'].includes(V.snap) ? V.snap : 'half'
    if (!V.panelOpen) ((V.panelOpen = true), store.set('skein-view.panel', 'open'))
    renderPanel()
    layoutPanel()
    renderList()
}
// A bird tapped on the graph is in view already, so the graph stays: a pan would move every
// bird under the finger. A selection from List, Chat or a link keeps its bird in view.
export function select(id?: any, zoom?: any, tapped?: boolean) {
    V.selected = id
    V.mode = 'agent'
    markSel()
    const a = byId[id]
    crumbs(['hub', '—', 'direct'].includes(a.team) ? null : a.team, a.n)
    if (narrow() && (!V.panelOpen || V.snap === 'mini')) V.snap = 'peek'
    if (!V.panelOpen) {
        V.panelOpen = true
        store.set('skein-view.panel', 'open')
    }
    renderPanel()
    layoutPanel()
    renderList()
    if (zoom) zoomTo(a)
    else if (!tapped) ensureVisible(a)
    void moment(false)
}

export function init(): void {
    ;[$('handle'), ihead].forEach((x?: any) => {
        x.addEventListener('pointerdown', sdStart)
        x.addEventListener('pointermove', sdMove)
        x.addEventListener('pointerup', sdEnd)
        x.addEventListener('pointercancel', sdEnd)
    })
    $('handle').addEventListener('click', (e?: any) => {
        if (e.detail === 0) {
            V.snap =
                ({ mini: 'peek', peek: 'half', half: 'full', full: 'peek' } as Record<string, any>)[
                    V.snap
                ] || 'peek'
            sizeSheet()
        }
    })
    $('chatbtn').onclick = () => {
        if (V.panelOpen && V.mode === 'chat') {
            toOverview()
            return
        }
        openChat({})
    }
    $('panelbtn').onclick = () => setPanel(!V.panelOpen)
    $('edgetab').onclick = () => setPanel(true)
    $('sumbtn').onclick = () => {
        if (V.panelOpen && V.mode === 'overview') {
            if (narrow()) {
                V.snap = ['half', 'full'].includes(V.snap) ? 'peek' : 'half'
                sizeSheet()
            } else setPanel(false)
        } else openOverview(false)
    }
}
