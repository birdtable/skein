// The popovers: accounts, legend, projects, time. The approved design's code
// (site/test/reference/view.html), as a module.

import { $, narrow, panel } from './els'
import { V, chat } from './state'
import { projPop } from './home'
import { bindCommon, renderPanel } from './panel'
import { openAccounts, sizeSheet, toOverview } from './sheet'
import { put } from './dom'
import { acctCards, acctMark } from './accounts'
import { cswapDown, noSwitcher, readClock, switchLine } from './limits'
import { summary } from './header'

export const POPS: any = {
    acct: ['pop-acct', 'acctbtn'],
    help: ['pop-help', 'helpbtn'],
    proj: ['pop-proj', 'projbtn'],
    time: ['pop-time', 'datebtn'],
}
export let openPop: any = null,
    popAnchor: any = null
export function pop(name?: any, anchor?: any) {
    if (openPop === name) {
        closePop()
        return
    }
    closePop()
    openPop = name
    const [pid, bid] = POPS[name]
    const p = $(pid),
        b = anchor || $(bid)
    popAnchor = b
    if (name === 'acct') accts()
    p.hidden = false
    b.setAttribute('aria-expanded', 'true')
    placePop(p, b)
}
export function placeLegend(p?: any, b?: any) {
    const c = $('content').getBoundingClientRect(),
        rail = !narrow() && V.panelOpen ? panel.getBoundingClientRect().width : 0,
        sheet = narrow() && V.panelOpen ? panel.getBoundingClientRect().height : 0
    const L = c.left + 12,
        R_ = c.right - rail - 12,
        T = c.top + 12,
        B = c.bottom - 12
    if (narrow()) {
        p.style.left = '12px'
        p.style.right = '12px'
        p.style.width = 'auto'
        p.style.bottom = 'auto'
        p.style.top = T + 'px'
        p.style.maxHeight = $('scrub').getBoundingClientRect().top - 12 - T + 'px'
        return
    }
    const bR =
        b && b.offsetParent
            ? (b.closest('.zoom') || b).getBoundingClientRect()
            : { top: B - sheet, right: R_, left: R_, bottom: B }
    const w = Math.min(720, R_ - L)
    p.style.width = w + 'px'
    p.style.right = 'auto'
    const right = Math.min(R_, bR.right)
    p.style.left = Math.max(L, right - w) + 'px'
    const bottom = Math.min(B, bR.top - 8)
    p.style.maxHeight = Math.max(160, bottom - T) + 'px'
    p.style.top = 'auto'
    p.style.bottom = innerHeight - bottom + 'px'
}
export function placePop(p?: any, b?: any) {
    if (p.id === 'pop-help' && b && b.id === 'helpbtn') {
        placeLegend(p, b)
        return
    }
    p.style.bottom = 'auto'
    p.style.width = ''
    const r = b.getBoundingClientRect(),
        tb = $('top').getBoundingClientRect().bottom,
        scr = $('scrub').getBoundingClientRect(),
        sc = scr.height ? scr.top : innerHeight,
        top = Math.max(r.bottom, tb) + 8
    p.style.top = top + 'px'
    p.style.maxHeight = Math.max(160, sc - top - 10) + 'px'
    if (innerWidth < 700) {
        p.style.left = '12px'
        p.style.right = '12px'
    } else {
        p.style.right = 'auto'
        const w = p.offsetWidth
        p.style.left = Math.max(12, Math.min(r.right - w, innerWidth - w - 12)) + 'px'
    }
}
export function closePop() {
    if (!openPop) return
    const [pid, bid] = POPS[openPop]
    $(pid).hidden = true
    $(bid).setAttribute('aria-expanded', 'false')
    openPop = null
    popAnchor = null
}
export function accts() {
    acctMark()
    // every account past its line is a need, and the home's answer says so after the first paint
    if (!document.body.classList.contains('home')) summary()
    // the line over the cards is the example data's words; reading a machine, the switcher's
    const note = $('pop-acct').querySelector('.pbd > .note')
    if (!V.demo && note) {
        const down = cswapDown(),
            at = readClock()
        note.classList.toggle('bad', !!down)
        note.textContent = noSwitcher()
            ? 'No account switcher'
            : down
              ? `cswap unread${at ? ` at ${at}` : ''}`
              : `cswap switches at ${switchLine()}%`
    }
    put($('acs'), acctCards())
    bindCommon($('acs'))
}

export function init(): void {
    $('projbtn').onclick = () => {
        projPop()
        pop('proj')
    }
    $('datebtn').onclick = () => pop('time')
    $('timemenu').onclick = () => pop('time', $('timemenu'))
    $('speed2').onchange = (e?: any) => {
        $('speed').value = e.target.value
    }
    // on a project's page the accounts take the side panel's place; the home has no panel
    $('acctbtn').onclick = () =>
        document.body.classList.contains('home') ? pop('acct') : openAccounts()
    $('homehelp').onclick = (e?: any) => pop('help', e.currentTarget)
    $('helpbtn').onclick = () => pop('help')
    $('mockb').onclick = () => pop('help', $('helpbtn'))
    document.querySelectorAll('[data-closepop]').forEach((b?: any) => (b.onclick = closePop))
    document.addEventListener('pointerdown', (e?: any) => {
        if (!openPop) return
        const p = $(POPS[openPop][0])
        if (p.contains(e.target) || (popAnchor && popAnchor.contains(e.target))) return
        closePop()
    })
    document.addEventListener('keydown', (e?: any) => {
        if (e.key !== 'Escape') return
        if (openPop) {
            closePop()
            return
        }
        if (V.mode === 'chat' && chat.sub === 'thread') {
            chat.sub = 'list'
            chat.key = null
            renderPanel()
            return
        }
        if (V.mode !== 'overview') {
            toOverview()
            return
        }
        if (narrow() && V.panelOpen && ['half', 'full'].includes(V.snap)) {
            V.snap = 'peek'
            sizeSheet()
        }
    })
}
