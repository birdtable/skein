// The panel: what it shows, and the one binding of every control drawn in it. The approved
// design's code (site/test/reference/view.html), as a module.

import { V, chat } from './state'
import { $, ibody, ihead, narrow, panel, reduced, world } from './els'
import { agentHTML } from './agent'
import { LANES, MSG, byId } from './world'
import { chatHTML, openChat } from './chat'
import { overviewHTML } from './overview-panel'
import { accountsHTML } from './accounts'
import { put } from './dom'
import { markup } from './html'
import { region } from './regions'
import { openAccounts, openOverview, select, setPanel, sizeSheet, toOverview } from './sheet'
import { closePop } from './pops'
import { toggleFilter } from './filter'
import { jumpDay, setWin } from './win'
import { liveEnd } from './common'
import { showAt } from './replay'
import { NOWM } from './time'
import { ZONES } from './layout'
import { animateTo, fitBox } from './zoom'
import { crumbs } from './names'
import { applyFocus, msgPath } from './focus'
import { renderList } from './list'
import { el } from './marks'
import { wireCopy } from './agent-parts'

export let panelHover = false,
    panelPress = false,
    lastPanelTouch = 0,
    listPress = false
export const chatFrozen = () => panelHover || V.panelPress || Date.now() - lastPanelTouch < 3000
export function renderPanel() {
    if (!V.panelOpen) return
    const key = V.mode + ':' + (V.selected || '') + ':' + V.tab + ':' + chat.sub + ':' + chat.key,
        same = key === V.lastKey,
        keep = same ? ibody.scrollTop : 0,
        nearBottom = ibody.scrollHeight - ibody.scrollTop - ibody.clientHeight < 48
    V.lastKey = key
    const [h, b] =
        V.mode === 'agent' && V.selected
            ? agentHTML(byId[V.selected])
            : V.mode === 'chat'
              ? chatHTML()
              : V.mode === 'accounts'
                ? accountsHTML()
                : overviewHTML()
    put(ihead, markup`${h}`)
    // the conversations wait for the messages' own answer (regions.ts)
    put(ibody, V.mode === 'chat' ? region('msgs', markup`${b}`, 'chat') : markup`${b}`)
    ibody.scrollTop = keep
    if (V.mode === 'chat' && chat.sub === 'thread') {
        const fe = chat.focus != null && ibody.querySelector('#msg-' + chat.focus)
        if (fe) {
            ibody.scrollTop = Math.max(0, fe.offsetTop - ibody.clientHeight / 3)
            chat.focus = null
        } else if (!same || (nearBottom && !V.past)) ibody.scrollTop = ibody.scrollHeight
    }
    bindCommon(panel)
    panel.querySelectorAll('[data-tab]').forEach(
        (x?: any) =>
            (x.onclick = () => {
                V.tab = x.dataset.tab
                renderPanel()
            }),
    )
    panel.querySelectorAll('[data-close]').forEach((x?: any) => (x.onclick = () => setPanel(false)))
    panel.querySelectorAll('[data-back]').forEach((x?: any) => (x.onclick = () => toOverview()))
    if (narrow() && !V.sd) sizeSheet()
}
export function bindCommon(root?: any) {
    root.querySelectorAll(
        '.conv .c1 b,.st,.c2,.t2,.t3,.gl,.gb,.an,.as,.ititle h2,.ghead .gl,.clip,.tn,.arow .an,.arow .as,.team .t2,.team .t3',
    ).forEach((e?: any) => {
        if (!e.title && !e.closest('[data-tip]')) e.title = e.textContent.trim()
    })
    root.querySelectorAll('[data-sel]').forEach(
        (x?: any) =>
            (x.onclick = () => {
                closePop()
                select(x.dataset.sel, false)
            }),
    )
    root.querySelectorAll('[data-accts]').forEach(
        (x?: any) =>
            (x.onclick = () => {
                closePop()
                openAccounts()
            }),
    )
    root.querySelectorAll('[data-filter]').forEach(
        (x?: any) => (x.onclick = () => toggleFilter(x.dataset.filter)),
    )
    root.querySelectorAll('[data-win]').forEach(
        (x?: any) => (x.onclick = () => setWin(x.dataset.win)),
    )
    root.querySelectorAll('[data-daysel]').forEach(
        (x?: any) => (x.onchange = () => jumpDay(+x.value)),
    )
    root.querySelectorAll('[data-hm]').forEach(
        (x?: any) =>
            (x.onclick = () => {
                const ag = x.dataset.ag,
                    b0 = +x.dataset.b0,
                    b1 = +x.dataset.b1
                const i = MSG.findIndex(
                    (m?: any) =>
                        (m.f === ag || m.to === ag) && m.m >= b0 && m.m < b1 && m.m <= liveEnd(),
                )
                if (i >= 0) {
                    const m = MSG[i]
                    openChat({ key: 'p:' + [m.f, m.to].sort().join('~'), focus: i })
                } else {
                    showAt(Math.min(NOWM, +x.dataset.hm))
                }
            }),
    )
    root.querySelectorAll('[data-conv]').forEach(
        (x?: any) => (x.onclick = () => openChat({ key: x.dataset.conv })),
    )
    root.querySelectorAll('[data-chatsub]').forEach(
        (x?: any) =>
            (x.onclick = () => {
                chat.sub = x.dataset.chatsub
                if (chat.sub !== 'thread') chat.key = null
                renderPanel()
            }),
    )
    root.querySelectorAll('[data-chatback]').forEach(
        (x?: any) =>
            (x.onclick = () => {
                chat.sub = 'list'
                chat.key = null
                renderPanel()
            }),
    )
    root.querySelectorAll('[data-chatagent]').forEach(
        (x?: any) =>
            (x.onchange = () => {
                chat.agent = x.value
                chat.order = null
                renderPanel()
            }),
    )
    root.querySelectorAll('[data-chatteam]').forEach(
        (x?: any) =>
            (x.onchange = () => {
                chat.team = x.value
                chat.order = null
                renderPanel()
            }),
    )
    root.querySelectorAll('[data-more]').forEach(
        (x?: any) =>
            (x.onclick = () => {
                const i = +x.dataset.more
                chat.open.has(i) ? chat.open.delete(i) : chat.open.add(i)
                const b = x.closest('.bub')
                b.classList.toggle('open')
                x.textContent = b.classList.contains('open') ? 'less' : 'more'
            }),
    )
    root.querySelectorAll('[data-resort]').forEach(
        (x?: any) =>
            (x.onclick = () => {
                chat.order = null
                lastPanelTouch = 0
                renderPanel()
                ibody.scrollTop = 0
            }),
    )
    root.querySelectorAll('[data-earlier]').forEach(
        (x?: any) =>
            (x.onclick = () => {
                chat.all = true
                renderPanel()
            }),
    )
    root.querySelectorAll('[data-team]').forEach(
        (x?: any) =>
            (x.onclick = () => {
                const t = x.dataset.team,
                    L = LANES.find((l?: any) => l[0] === t)[1],
                    z = ZONES.find((z?: any) => z.team === t)
                if (V.view === 'graph')
                    animateTo(fitBox({ x: z.x, y: z.y - 30, w: z.w, h: z.h + 30 }, 16))
                if (L) select(L, false)
                else if (V.view === 'list') {
                    const g = $('list').querySelector(`[data-group="${t}"]`)
                    if (g)
                        g.scrollIntoView({
                            block: 'start',
                            behavior: reduced() ? 'auto' : 'smooth',
                        })
                }
                crumbs(z.t)
            }),
    )
    wireCopy(root)
    root.querySelectorAll('[data-withteam]').forEach(
        (x?: any) =>
            (x.onchange = () => {
                V.withTeam = x.checked
                applyFocus()
                renderPanel()
                renderList()
            }),
    )
    root.querySelectorAll('[data-relto]').forEach((x?: any) => {
        x.onmouseenter = () => {
            const o = byId[x.dataset.relto]
            if (o && o.g) o.g.classList.add('relhl')
            const pts = V.FOCUS && msgPath(V.FOCUS, x.dataset.relto)
            if (pts && pts.length > 1 && V.focusLayer)
                el(
                    'path',
                    { class: 'fline hlx', d: 'M' + pts.map((q?: any) => q.join(' ')).join(' L') },
                    V.focusLayer,
                )
        }
        x.onmouseleave = () => {
            world.querySelectorAll('.relhl').forEach((n?: any) => n.classList.remove('relhl'))
            world.querySelectorAll('.hlx').forEach((n?: any) => n.remove())
        }
    })
    root.querySelectorAll('[data-opnode]').forEach(
        (x?: any) => (x.onclick = () => openOverview(true)),
    )
}

export function init(): void {
    panel.addEventListener('pointerenter', () => {
        panelHover = true
    })
    panel.addEventListener('pointerleave', () => {
        panelHover = false
    })
    panel.addEventListener('pointerdown', () => {
        V.panelPress = true
        lastPanelTouch = Date.now()
    })
    $('list').addEventListener('pointerdown', () => {
        V.listPress = true
    })
    addEventListener('pointerup', () => {
        if (V.panelPress) lastPanelTouch = Date.now()
        V.panelPress = false
        V.listPress = false
    })
    addEventListener('pointercancel', () => {
        V.panelPress = false
        V.listPress = false
    })
    ibody.addEventListener(
        'scroll',
        () => {
            lastPanelTouch = Date.now()
        },
        { passive: true },
    )
}
