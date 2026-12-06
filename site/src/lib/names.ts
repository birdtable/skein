// The crumbs, each agent's state line, and the short names and summaries of the far zooms. The
// approved design's code (site/test/reference/view.html), as a module.

import { ck } from './common'
import { $ } from './els'
import { A, PROJ } from './world'
import { NS } from './dom'
import { limitHold } from './limits'
import { waitWords } from './waits'

export function crumbs(t?: any, n?: any) {
    const c = $('crumbs')
    c.textContent = [PROJ, t, n].filter(Boolean).join(' › ')
    c.title = c.textContent
}
/** The ticket when one was read, else nothing: the mirror's '—' is no ticket. */
/** How long ago, in whole minutes: under one is just now. */
export const ago = (n: number): string => (n < 1 ? 'just now' : `${n} min ago`)
/** Turns, or one turn. */
export const turnsWord = (n: number): string => (n === 1 ? 'turn' : 'turns')
export const ticketOf = (a?: any) => (a.ticket && a.ticket !== '—' ? a.ticket : '')
/** What a running agent does, in one line: the call in flight, else its last call and how long
 * ago, after its ticket when one was read. The inspector, List and the phone say the same. */
export function doingLine(a?: any) {
    if (a.step) return `${a.step[0]} · ${a.step[1]}`
    const last = a.lastStep ? `last: ${a.lastStep[0]} ${ago(a.lastStep[1])}` : ''
    return [ticketOf(a), last].filter(Boolean).join(' · ')
}
// a time the snapshot didn't serve is left out, never printed as undefined
const mins = (a?: any) => (a.since == null ? '' : `${a.since} min · `)
export function stateLine(a?: any) {
    switch (a.s) {
        case 'working':
            return a.throw ? `for ${a.up} · ${a.ttl}` : `${ck(a)} of ${a.lim}k`
        case 'waiting':
            return `${mins(a)}${ck(a)} of ${a.lim}k`
        case 'idle':
            return `${mins(a)}${ck(a)} of ${a.lim}k`
        case 'standing':
            return a.stand || 'committing, pushing'
        case 'starting':
            return a.throw ? `for ${a.up} · ${a.ttl}` : 'brief read, starting work'
        case 'queued':
            // why, as the board says it: "account, until 19:59" for a limit, "platform's share,
            // 1 of 1" for a share (the designer)
            return (
                limitHold(a)
                    ?.replace(/^queued: account, (.+)$/, 'account, until $1')
                    .replace(/^queued: /, '') ?? waitWords(a.queue)
            )
        case 'held':
            return 'stopped by you'
        case 'asleep':
            return 'a note wakes it'
        case 'exited':
            return a.at ? `since ${a.at}` : ''
        case 'crashed':
            return a.at ? `at ${a.at}, not pushed` : 'not pushed'
        case 'done':
            return a.at ? `at ${a.at}, cleaned up` : 'cleaned up'
        case 'unknown':
            return 'record unreadable'
        case 'notstarted':
            return 'never started'
    }
    return ''
}
export const split = (n?: any) => {
    const i = n.lastIndexOf(' ')
    if (i > 0) return [n.slice(0, i), n.slice(i + 1)]
    const j = n.indexOf('-')
    return j > 0 ? [n.slice(0, j + 1), n.slice(j + 1)] : [n]
}
export function setLines(t?: any, lines?: any, x?: any, y?: any, lh?: any) {
    t.textContent = ''
    lines.forEach((s?: any, i?: any) => {
        const ts = document.createElementNS(NS, 'tspan')
        ts.setAttribute('x', x)
        ts.setAttribute('y', y + i * lh)
        ts.textContent = s
        t.appendChild(ts)
    })
}
export const ABBR: any = {
    Service: 'Svc',
    Warehouse: 'Inv',
    Adapter: 'Adp',
    Developer: 'Dev',
    Designer: 'Dsgn',
    Orchestrator: 'Orch',
    Process: '',
    Platform: 'Plat',
    Foundation: 'Fdn',
    Engineer: 'Eng',
    Extension: 'Ext',
    Listing: 'List',
    Kiosk: 'Shop',
    Package: 'Pkg',
    'Order-Run': 'Sell',
    Printer: 'Print',
    Agent: '',
    Wagtail: 'Wtal',
}
export const shortName = (a?: any) =>
    a.short ||
    (a.throw
        ? `${(a.kind || 'tmp').slice(0, 3)} ${(a.n.split('-')[1] || '').slice(0, 4)}`
        : a.n
              .split(' ')
              .map((w?: any) => (ABBR[w] !== undefined ? ABBR[w] : w.slice(0, 6)))
              .filter(Boolean)
              .join(' ')
    ).slice(0, 10)
/** A box's title: the team's name, or, for the box of agents with no team, who they report
 *  to, by the name the roster gives it, when they all report to the same one. */
export function laneTitle(team: string): string {
    if (team !== 'direct') return team
    const ups = [...new Set(A.filter((a?: any) => a.team === 'direct').map((a?: any) => a.up))]
    const up = ups.length === 1 ? ups[0] : null
    return up ? `no team · reports to ${up === 'operator' ? 'you' : up}` : 'no team'
}
export const TEAMSHORT: any = {
    warehouse: 'inv',
    'order-run': 'sell',
    platform: 'plat',
    direct: 'direct',
    ui: 'ui',
    core: 'core',
    hub: 'hub',
    outside: 'out',
}
export const fitText = (cands?: any, px?: any) =>
    cands.find((c?: any) => c.length * 8.8 <= px) || cands[cands.length - 1]
