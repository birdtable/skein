// The List's bar, on the table and on the phone's list alike: the state chips, By team or By
// state, Clear, and what needs you as a strip. The approved design's code
// (site/test/reference/view.html), as a module.

import { T, filter } from './state'
import { SGROUPS } from './table'
import { needsTitle } from './common'
import { markup } from './html'
import { renderList } from './list'
import { toggleFilter } from './filter'
import { waitLines } from './accounts'

// the state chips: a group's states on together, Needs you amber while it isn't picked, and the
// unknown and the outside only while there are any
export function stateChips(rows: any[]) {
    return markup`<div class="chips" role="group" aria-label="Filter by state">${SGROUPS.map(
        ([k, w, ss]) => {
            const c = rows.filter((r?: any) => ss.includes(r.state)).length,
                on = ss.every((s) => filter.has(s))
            if (!c && (k === 'unknown' || k === 'outside')) return ''
            return markup`<button type="button" class="chip2 ${c ? '' : 'zero'} ${k === 'need' && c && !on ? 'need' : ''}" data-filter="${ss.join(',')}" aria-pressed="${on}">${k === 'outside' ? 'Outside' : w} ${c}${on ? ' ×' : ''}</button>`
        },
    )}</div>`
}
/** The states the chips have picked, by their chips' words: "Needs you + Working", and
 *  "Outside", which fits a phone's line where "Outside the fleet" wraps (the designer). */
export const pickedGroups = (): string[] =>
    SGROUPS.filter(([, , ss]) => ss.some((x) => filter.has(x))).map(([k, w]) =>
        k === 'outside' ? 'Outside' : w,
    )
/** What needs you, as a strip: every account past its line says who waits for which reset
 *  beside it, since no chip counts it (the designer). */
export function needStrip(n: any[]) {
    const wl = waitLines()
    return markup`<div class="nstrip" role="list" aria-label="${needsTitle()}"><b class="nlabel">${needsTitle()}</b>${n.map(
        (x?: any) => {
            const b = x.acct && wl.length ? `${x.b} · ${wl.join(' · ')}` : x.b
            // a project's own need opens nothing: its headline, as no button (V-21, V-22)
            if (x.own)
                return markup`<span class="nitem ${x.k}" role="listitem" data-tip="${b}|${x.t}">${b}</span>`
            return markup`<button type="button" class="nitem ${x.k} ${x.acct ? 'wrap' : ''}" ${x.acct ? markup`data-accts="1"` : markup`data-sel="${x.id}"`} data-tip="${b}|${x.t}">${b}</button>`
        },
    )}</div>`
}
export function groupSeg() {
    return markup`<span class="seg" role="group" aria-label="Group the list">${[
        ['team', 'By team'],
        ['state', 'By state'],
    ].map(
        ([g, w]) =>
            markup`<button type="button" data-tgroup="${g}" aria-pressed="${(T.group === 'state') === (g === 'state')}">${w}</button>`,
    )}</span>`
}
// By team or By state, and Clear: the bar's controls, on the table and on the phone's list
export function bindListBar(box: HTMLElement) {
    box.querySelectorAll<HTMLElement>('[data-tgroup]').forEach(
        (x) =>
            (x.onclick = () => {
                T.group = x.dataset.tgroup || 'team'
                renderList()
            }),
    )
    box.querySelectorAll<HTMLElement>('[data-tclear]').forEach(
        (x) =>
            (x.onclick = () => {
                T.team = ''
                T.q = ''
                toggleFilter('*')
            }),
    )
}
