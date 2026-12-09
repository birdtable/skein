// The page's start, in the design's order, and what a change on the source redraws. The approved
// design's code (site/test/reference/view.html), as a module.

import { $, narrow } from './els'
import { accts, closePop } from './pops'
import { V } from './state'
import { renderPanel } from './panel'
import { layoutPanel, select, sizeSheet } from './sheet'
import { apply, initialView } from './zoom'
import { put } from './dom'
import { markup } from './html'
import { DAYS, jumpDay, setWin } from './win'
import { NOWM, TODAY0, dayStart, mday } from './time'
import { goLive, showAt } from './replay'
import { header } from './header'
import { applyFilter } from './filter'
import { events, fixDetail } from './track'
import { setView } from './list'
import { crumbs } from './names'
import { W, inWin, traffic } from './traffic'
import { A, HOME, HUBROW, MSG, PROJ, byId } from './world'
import { $ as el } from './els'
import { Tip } from './tips'
import { relatedSet } from './focus'
import { ZONES, layout } from './layout'
import { renderHome } from './home'
import { rebuild } from './live'
import { first, onRedraw, rebuilt } from './load'
import { change, listen, tick } from './reread'
import { got } from './state'
import { paintSkeleton, painted } from './paint'
import { anchor, anchored, failedFirst, go, regions, wire } from './progress'
import { renderHomeReal } from './home-real'
import { applyFocus, fly, toast } from './focus'
import { labels } from './labels'
import { renderList } from './list'
import { MSG as messages, PROJECTS } from './world'
import { chat } from './state'
import { openChat } from './chat'
import { openOverview, setPanel, toOverview } from './sheet'
import { pop } from './pops'
import { homeHref } from './links'
import * as build from './build'
import * as zoom from './zoom'
import * as panel from './panel'
import * as sheet from './sheet'
import * as list from './list'
import * as pops from './pops'
import * as legend from './legend'
import * as replay from './replay'
import * as tips from './tips'

export let lastNarrow = narrow()
export function onResize() {
    closePop()
    const n = narrow()
    if (n !== lastNarrow) {
        lastNarrow = n
        if (n && !['mini', 'peek', 'half', 'full'].includes(V.snap)) V.snap = 'peek'
        renderPanel()
    }
    layoutPanel()
    if (V.view === 'graph' && !V.userMoved) V.vb = initialView()
    apply()
}

// what the design does after it changed its data on a tick (live() in the reference): fly the
// new messages, tell the ticker, redraw the agents whose state moved, then everything
function lived(moved: string[], fresh: number, note: string | undefined): void {
    if (fresh) {
        messages.slice(messages.length - fresh).forEach(fly)
        traffic()
    }
    if (note) toast(note)
    moved.forEach((id) => rebuild(byId[id]))
    labels()
    if (V.FOCUS) applyFocus()
    header()
    if (HOME) {
        home()
        return
    }
    redrawPanels()
    if (tick() % 6 === 0) accts()
}
// the panel and the list, unless the person is in the middle of using them
function redrawPanels(): void {
    const ae = document.activeElement
    if (!V.sd && !V.panelPress && !(ae && el('panel').contains(ae) && ae.tagName === 'A'))
        renderPanel()
    if (!V.listPress && !(ae && $('list').contains(ae) && /INPUT|SELECT/.test(ae.tagName)))
        renderList()
}

// the home: the design's on the example data, the machine's as the server sent it otherwise
const home = (): void => (V.demo ? renderHome() : renderHomeReal())
// the graph and everything drawn from the agents, again, for a world with other agents in it
function reworld(): void {
    if (!A.length) return
    layout(5)
    build.buildWorld()
    applyFilter()
    fixDetail(true)
    if (V.view === 'graph' && !V.userMoved) V.vb = initialView()
    apply()
    showAt(V.past ? V.scrubM : NOWM)
    redrawPanels()
}

/** Starts the page: paints its skeleton, reads the source, then wires and draws everything in
 *  the design's order. On the example data with ?slow=1 it stays on the skeleton (make parity
 *  holds that to the design's); reading a machine, each region fills in as its answer comes. */
export async function start(): Promise<void> {
    $('mockb').hidden = !V.demo
    document.querySelectorAll<HTMLElement>('.mockt').forEach((e) => (e.hidden = !V.demo))
    const slow = V.demo && V.query.has('slow')
    if (!V.demo || slow) paintSkeleton(!V.project)
    if (slow) return
    if (!V.demo) wire({ world: reworld, panels: redrawPanels, accounts: accts, home })
    await first()
    if (!V.demo && got[anchor()] !== 'ok') {
        painted()
        failedFirst()
        // its retry brings it in on its own (again.ts): then the start goes on from that answer
        await anchored()
        rebuilt()
        // the error stood in #home: a project's views take its place again, and the home and a
        // project with no agents show #home themselves below
        $('home').hidden = true
    }
    painted()
    $('allp').setAttribute('href', homeHref())
    const graph = A.length > 0
    events()
    if (graph) {
        layout(5)
        build.buildWorld()
    }
    zoom.init()
    panel.init()
    sheet.init()
    list.init()
    pops.init()
    legend.init()
    replay.init()
    tips.init()
    onRedraw(() => {
        labels()
        if (V.FOCUS) applyFocus()
        header()
        if (HOME) home()
        else redrawPanels()
    }, redrawPanels)
    addEventListener('resize', onResize)
    put(
        $('daylist'),
        markup`${DAYS()
            .slice()
            .reverse()
            .map(
                (d?: any) =>
                    markup`<li><button type="button" class="plink" data-day="${d}"><b>${d === TODAY0 ? 'Today' : mday(d)}</b><span class="note">${d === TODAY0 ? 'back to live' : 'replay this day, 24 h window'}</span></button></li>`,
            )}`,
    )
    document.querySelectorAll('[data-day]').forEach(
        (b?: any) =>
            (b.onclick = () => {
                const d = +b.dataset.day
                if (d === TODAY0) (goLive(), closePop())
                else jumpDay(d)
            }),
    )
    accts()
    header()
    applyFilter()
    fixDetail(true)
    if (graph) setView(V.view)
    renderPanel()
    layoutPanel()
    if (graph && V.view === 'graph') {
        V.vb = initialView()
        V.fitted = true
        apply()
    }
    crumbs()
    if (document.fonts && document.fonts.ready)
        document.fonts.ready.then(() => {
            if (narrow() && V.panelOpen) sizeSheet()
            if (graph && V.view === 'graph' && !V.userMoved) {
                V.vb = initialView()
                apply()
            }
        })
    ;(window as any).__skein = {
        select,
        toOverview,
        openOverview,
        setPanel,
        setView,
        showAt,
        pop,
        closePop,
        openChat,
        chat,
        get state() {
            const { mode, selected, panelOpen, snap, view, LOD, ppu } = V
            return { mode, selected, panelOpen, snap, view, LOD, ppu }
        },
        setSnap(s?: any) {
            V.snap = s
            sizeSheet()
        },
        time: () => ({
            scrubM: V.scrubM,
            past: V.past,
            W: W(),
            WINK: V.WINK,
            NOWM,
            TODAY0,
            DAY: 1440,
            DS: V.DS,
            DE: V.DE,
            dayStart: dayStart(V.scrubM),
            msgWin: MSG.filter(inWin).length,
        }),
        readout: (m?: any, b?: any) => Tip.readout(m, b),
        related: (id?: any) => [...(relatedSet(id) || [])],
        teamOf: (id?: any) => {
            const a = byId[id]
            return !a ? '' : HUBROW.has(a.id) ? 'hub' : a.out ? 'outside' : a.team
        },
        resetView: () => {
            V.userMoved = false
            V.vb = initialView()
            apply()
        },
        setWin: (k?: any) => setWin(k),
        jumpDay: (d?: any) => jumpDay(d),
        routes() {
            const r: any = {}
            Object.entries(V.ROUTE).forEach(([id, p]: any) => {
                if (byId[id].g && byId[id].g.style.display !== 'none') r[id] = p
            })
            ZONES.forEach((z?: any) => {
                if (z.portPath) r['port:' + z.team] = z.portPath
            })
            return r
        },
    }
    showAt(NOWM)
    $('projname').textContent = HOME ? 'all projects' : PROJ
    if (HOME) {
        el('projbtn').querySelector('.bt > span').textContent =
            `skein · ${PROJECTS.length} project${PROJECTS.length === 1 ? '' : 's'}`
        document.body.classList.add('home')
        $('graph').hidden = true
        $('list').hidden = true
        $('home').hidden = false
        V.panelOpen = false
        layoutPanel()
        home()
    } else if (!graph) {
        $('graph').hidden = true
        $('list').hidden = true
        $('home').hidden = false
        put(
            $('home'),
            markup`${markup`<div class="hwrap"><section class="empty"><h2>No project called “${PROJ}”</h2><p class="note">${V.demo ? 'This mock-up has example data for northwind, acme and wagtail.' : 'skein knows no project by that name on this machine.'} <a href="${homeHref()}">See all projects</a>.</p></section></div>`}`,
        )
    }
    const ag = V.query.get('agent')
    if (ag && byId[ag] && !HOME) select(ag, true)
    if (!V.demo) {
        regions()
        go()
    }
    // a re-read never goes back to a skeleton: at most the live dot dims while it reads
    const b = document.body.dataset
    listen(async (c) => {
        if (!V.demo) b['updating'] = '1'
        try {
            await change(c, lived)
        } finally {
            delete b['updating']
        }
    })
}
