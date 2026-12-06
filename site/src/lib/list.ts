// The list view: the table, or the phone's cards, and switching views. The approved design's code
// (site/test/reference/view.html), as a module.

import { A, HUBROW, LANES, MSG, PROJ, RUNNING, ST, byId, isOut } from './world'
import { SGROUPS, listed, outsNow, rowData } from './table'
import { phaseWord } from './header'
import { T, V, filter } from './state'
import { renderTable } from './table-render'
import { bindListBar, groupSeg, needStrip, pickedGroups, stateChips } from './list-bar'
import { $, store } from './els'
import { chain, inWin, perAgent, traffic, winLabel } from './traffic'
import { H, PERSON, needsTitle, toneVar, turnsNow, visible } from './common'
import { doingLine, laneTitle, stateLine, ticketOf, turnsWord } from './names'
import { joinM, markup } from './html'
import { icon } from './marks'
import { OUTICON } from './bg'
import { clock, mwhen } from './time'
import { needs, needsHTML } from './needs'
import { put } from './dom'
import { bindCommon } from './panel'
import { apply, initialView } from './zoom'
import { keyShown } from './key'

const upper = (s: string): string => s.charAt(0).toUpperCase() + s.slice(1)
// the hub row, then each team, as the snapshot names them: the hub's row once, under the hub,
// whatever team the roster gives it (the designer)
export const GROUPS = (): any[] =>
    [['hub', 'The hub', (a?: any) => HUBROW.has(a.id), null]].concat(
        LANES.map(([t, lead]: any) => [
            t,
            t === 'direct' ? upper(laneTitle(t)) : t,
            (a?: any) => a.team === t && !HUBROW.has(a.id),
            lead,
        ]),
    )
// the Traffic key beside the lines it names: shown only while a message in the window is drawn
const syncKey = (): void => {
    const k = $('tkey')
    if (k) k.hidden = !keyShown(V.showMsgs, MSG, inWin)
}
// every change of the window, the moment or the data renders the list, so the key follows it
export function renderList() {
    syncKey()
    if (V.view !== 'list') return
    if (innerWidth >= 700) renderTable($('list'))
    else renderCards()
}
export function renderCards() {
    const box = $('list'),
        keep = box.scrollTop,
        per = V.showMsgs ? perAgent() : {},
        w = A.filter((a?: any) => visible(a) && a.s === 'waiting').length
    // by state a row stands on its own, so none is indented under another
    const row = (a?: any, flat = false) => {
        if (!listed(a)) return ''
        if (filter.size && !filter.has(a.s)) return ''
        const v = per[a.id]
        const line = RUNNING.has(a.s) ? doingLine(a) : stateLine(a)
        const lvl =
                flat || a.role === 'lead' || (HUBROW.has(a.id) && !a.throw) ? 0 : a.throw ? 2 : 1,
            tm = a.team === '—' || a.team === 'hub' ? 'hub' : a.team,
            // no team is no colour: a neutral rail, never the palette's last hue
            rail = tm === 'direct' ? 'var(--line)' : `var(--team-${tm})`
        return markup`<button type="button" class="arow lvl ${V.selected === a.id ? 'sel' : ''}" data-sel="${a.id}" data-level="${lvl}" data-css="--rail:${rail};padding-left:${14 + lvl * 18}px"><span class="ai">${icon(a.s)}</span><span class="at"><span class="an">${a.n}${a.role === 'lead' ? markup`<em class="tag">lead</em>` : ''}${a.throw ? markup`<em class="tag">throwaway ${a.kind}</em>` : ''}</span><span class="as"><b data-css="color:${toneVar(ST[a.s].tone)}">${ST[a.s].w}</b>${line ? ` · ${line}` : ''}</span></span>${v ? markup`<span class="amsg ${v.side ? 'side' : ''}">${v.inn}↓ ${v.out}↑</span>` : ''}<span class="chev" aria-hidden="true">›</span></button>`
    }
    // a session outside the fleet, as the table lists it: its state beside the outside icon and
    // what it talked with (#318)
    const outRow = (o?: any) =>
        markup`<button type="button" class="arow lvl ${V.selected === o.id ? 'sel' : ''}" data-sel="${o.id}" data-level="1" data-css="--rail:var(--team-outside);padding-left:32px"><span class="ai">${OUTICON}</span><span class="at"><span class="an">${o.n}</span><span class="as"><b data-css="color:${toneVar(ST[o.s].tone)}">${ST[o.s].w}</b> · ${rowData(o).doing}</span></span><span class="chev" aria-hidden="true">›</span></button>`
    // the chips are the table's, the outside counted with them; the count is of the fleet, and of
    // the outside only while they are picked (the designer)
    const vis = A.filter(listed),
        outs = outsNow(),
        outOn = filter.has('outside'),
        hits = vis.filter((a?: any) => !filter.size || filter.has(a.s)),
        run = vis.filter((a?: any) => RUNNING.has(a.s)).length,
        of = vis.length + (outOn ? outs.length : 0),
        outGrp = (title: string) =>
            outs.length && (!filter.size || outOn)
                ? markup`<section class="grp" data-group="outside"><div class="ghead"><div class="gt"><b>${title}</b><span class="gc">${outs.length}</span></div></div>${joinM(outs.map(outRow), '')}</section>`
                : ''
    const byTeam = () =>
        GROUPS()
            .map(([t, title, fn, lead]: any) => {
                const mem = A.filter((a?: any) => fn(a) && listed(a))
                // a filter shows the teams it leaves something in, and only those
                if (!mem.length || (filter.size && !mem.some((a?: any) => filter.has(a.s))))
                    return ''
                const run = mem.filter((a?: any) => RUNNING.has(a.s)).length,
                    L = lead && byId[lead]
                const bl = mem
                    .filter((a?: any) => ['waiting', 'crashed', 'queued', 'held'].includes(a.s))
                    .map((a?: any) => `${a.n} ${ST[a.s].w}`)
                const gl =
                    t === 'hub'
                        ? 'reports to you, the operator'
                        : L
                          ? `${L.n}: ${ST[L.s].w}${RUNNING.has(L.s) && (ticketOf(L) || doingLine(L)) ? ' · ' + (ticketOf(L) || doingLine(L)) : ''}`
                          : 'no lead · each agent reports to the hub'
                // the lead first, then its agents, each throwaway right under the agent that started it
                const base = (L ? [L].concat(mem.filter((a?: any) => a !== L)) : mem).filter(
                        (a?: any) => !a.throw,
                    ),
                    ordered: any = []
                base.forEach((a?: any) => {
                    ordered.push(a)
                    mem.filter((t?: any) => t.throw && t.up === a.n).forEach((t?: any) =>
                        ordered.push(t),
                    )
                })
                mem.filter((t?: any) => t.throw && !ordered.includes(t)).forEach((t?: any) =>
                    ordered.push(t),
                )
                const rows = ordered.map((a?: any) => row(a))
                return markup`<section class="grp" data-group="${t}"><div class="ghead"><div class="gt"><b>${title}</b><span class="gc">${run}/${mem.length} running</span></div><span class="gl">${gl}</span>${bl.length ? markup`<span class="gb">blocked: ${bl.join(' · ')}</span>` : ''}</div>${joinM(rows, '')}</section>`
            })
            .concat([outGrp('Outside the fleet')])
    // By state: what needs you first, the not running last as one line of names, since none of
    // them has anything to show
    const byState = () =>
        SGROUPS.map(([k, w, ss]) => {
            if (k === 'outside') return outGrp(w)
            const mem = hits.filter((a?: any) => ss.includes(a.s))
            if (!mem.length) return ''
            const body =
                k === 'off'
                    ? markup`<p class="offnames">${mem.map((a?: any) => `${a.n}${a.s === 'queued' ? ' (queued)' : ''}`).join(', ')}</p>`
                    : joinM(
                          mem.map((a?: any) => row(a, true)),
                          '',
                      )
            return markup`<section class="grp" data-group="s:${k}"><div class="ghead ${k === 'need' ? 'gneed' : ''}"><div class="gt"><b>${w}</b><span class="gc">${mem.length}</span></div></div>${body}</section>`
        })
    const groups = T.group === 'state' ? byState() : byTeam()
    const chips = stateChips(
        vis.map((a?: any) => ({ state: a.s })).concat(outs.map(() => ({ state: 'outside' }))),
    )
    const bar = markup`<div class="lbar">${chips}<div class="lsum">${groupSeg()}<span>${filter.size ? markup`${pickedGroups().join(' + ')} · ${hits.length + (outOn ? outs.length : 0)} of ${of} · <button type="button" class="lnk" data-tclear>Clear</button>` : `${run} of ${vis.length} running`}</span></div></div>`
    const opRow = markup`<button type="button" class="arow" data-opnode="1"><span class="ai">${PERSON()}</span><span class="at"><span class="an">operator · you</span><span class="as">${w ? markup`<b data-css="color:var(--attn)">${w} waiting on you</b> · tap for the list` : 'the one human'}</span></span><span class="chev" aria-hidden="true">›</span></button>`
    const card = markup`<section class="ovcard"><div class="blk"><h3>${PROJ} fleet · ${phaseWord()} · ${V.past ? 'as at ' + mwhen(V.scrubM) : clock() + ' live'}</h3></div><div class="grp" data-css="border-radius:10px">${opRow}</div>${needs().length ? markup`<div class="blk"><h3>${needsTitle()}</h3>${needsHTML()}</div>` : ''}<div class="kpis">${(() => {
        const runA = A.filter((a?: any) => visible(a) && RUNNING.has(a.s)),
            tot = A.reduce((s?: any, a?: any) => s + turnsNow(H(a)), 0),
            inw = MSG.filter(inWin)
        return markup`<div class="stat"><b>${runA.length}</b><span>running</span></div><div class="stat"><b>${tot}</b><span>${turnsWord(tot)} a minute</span></div><div class="stat"><b>${inw.length}</b><span>messages, ${winLabel()}</span></div>`
    })()}</div></section>`
    put(
        box,
        markup`${markup`<div class="lwrap">${V.panelOpen ? acctNeed() : card}${bar}${groups}<p class="lfoot">${V.demo ? "Mock-up · example data · read from Claude's own files, no database (v1)" : "Read from Claude's own files, no database (v1)"}</p></div>`}`,
    )
    box.scrollTop = keep
    bindCommon(box)
    bindListBar(box)
}
// with the panel open its card is not drawn, but every account past its line, which no chip can
// count, still says so over the list (the designer)
const acctNeed = () => {
    const n = needs().filter((x?: any) => x.acct)
    return n.length ? needStrip(n) : ''
}
export function setView(v?: any, persist?: any) {
    V.view = v
    document.querySelectorAll('.hl').forEach((x?: any) => x.classList.remove('hl'))
    if (v === 'graph' && V.lastHover && byId[V.lastHover] && !isOut(V.lastHover)) {
        chain(V.lastHover).forEach((id?: any) => {
            if (byId[id] && byId[id].g) byId[id].g.classList.add('hl')
            if (V.edgeEls[id]) V.edgeEls[id].classList.add('hl')
        })
    }
    document.body.classList.toggle('view-list', v === 'list')
    if (persist) store.set('skein-view.view', v)
    $('graph').hidden = v !== 'graph'
    $('list').hidden = v !== 'list'
    document
        .querySelectorAll('[data-view]')
        .forEach((b?: any) => b.setAttribute('aria-pressed', b.dataset.view === v))
    if (v === 'graph') {
        if (!V.fitted) {
            V.vb = initialView()
            V.fitted = true
        }
        apply()
    }
    renderList()
}

export function init(): void {
    document
        .querySelectorAll('[data-view]')
        .forEach((b?: any) => (b.onclick = () => setView(b.dataset.view, true)))
    $('msgbtn').onclick = (e?: any) => {
        V.showMsgs = !V.showMsgs
        e.currentTarget.setAttribute('aria-pressed', V.showMsgs)
        traffic()
        renderList()
    }
}
