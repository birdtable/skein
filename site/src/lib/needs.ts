// The overview's needs, teams and heartbeat. The approved design's code
// (site/test/reference/view.html), as a module.

import { A, LANES, MSG, RAWHOME, RAWSNAP, RUNNING, ST, byId, tokWin } from './world'
import { H, atT, fleetRR, fmt, turnsNow, visible } from './common'
import { V } from './state'
import { ready, unserved } from './regions'
import { ownNeeds, stalledNeeds } from './own-needs'
import { joinM, markup, ur } from './html'
import { icon } from './marks'
import { doingLine, laneTitle, ticketOf, turnsWord } from './names'
import { mm } from './time'
import { inWin, winLabel } from './traffic'
import { allPast, switchLine } from './limits'

// Needs you is what a person can act on now: an agent waiting on a prompt or a question. A crash
// is the agent's state, and an account's limit is told in the accounts (accounts.ts), since no one
// can lift it before its reset (state.NeedOf on the server). Every account past its line is the
// one exception: there is nowhere to move a start to, and only a person can add an account.
/** One row of Needs you: an agent's, a stalled slot's, the project's own or the accounts'. */
interface Need {
    k: string
    id?: number | string
    s: string
    b: string
    t: string
    acct?: boolean
    own?: boolean
    unread?: string
}
export function needs() {
    const out: Need[] = []
    A.filter((a?: any) => visible(a) && a.s === 'waiting').forEach((a?: any) =>
        out.push({
            k: 'attn',
            id: a.id,
            s: a.s,
            b: `${a.n} is waiting on you`,
            t: a.ask || ST.waiting.says,
        }),
    )
    for (const n of stalledNeeds(RAWSNAP)) {
        const a = A.find((x?: any) => x.n === n.agent)
        if (a) out.push({ k: 'attn', id: a.id, s: 'attn', b: n.b, t: n.t })
    }
    out.push(...ownNeeds(RAWSNAP))
    const past = allPast()
    if (past && !V.past)
        out.push({
            k: 'attn',
            acct: true,
            s: 'queued',
            b: `Every account is past cswap's ${switchLine()}% line`,
            t: "new starts wait for their account's reset; only a person can add an account",
        })
    return out
}
// a stalled slot's holder isn't waiting, so its row takes the need's attn dot, the home's pdot,
// and not an agent's state (#396)
const ATTN = markup`<svg viewBox="-24 -24 48 48" aria-hidden="true"><circle r="8" fill="var(--attn)"/></svg>`
// the block is drawn only when something waits; the header's pill says "nothing" once
export const needsHTML = () => {
    const n = needs()
    return n.length
        ? markup`<ul class="items">${n.map((x) => (x.own ? ownRow(x) : markup`<li><button type="button" class="item ${x.k}" ${x.acct ? markup`data-accts="1"` : markup`data-sel="${x.id}"`}>${x.s === 'attn' ? ATTN : icon(x.s)}<span class="it"><b>${x.b}</b><span>${x.t}</span></span><span class="chev">›</span></button></li>`))}</ul>`
        : ''
}
// a project's own need opens nothing, so it is a row and not a button (V-1, V-22); an unread one
// carries the unread mark with its reason (R5)
const ownRow = (x: Need) =>
    markup`<li class="item ${x.k}">${icon(x.s)}<span class="it"><b>${x.b}</b><span>${x.unread ? markup`${ur(x.unread)} ` : ''}${x.t}</span></span></li>`
export function teamsHTML() {
    return markup`<div class="teams">${LANES.map(([team, lead]: any) => {
        const mem = A.filter((a?: any) => a.team === team && visible(a)),
            run = mem.filter((a?: any) => RUNNING.has(a.s)).length,
            L = lead && byId[lead]
        const t2 = L
            ? `${L.n}: ${ST[L.s].w}${RUNNING.has(L.s) && (ticketOf(L) || doingLine(L)) ? ' · ' + (ticketOf(L) || doingLine(L)) : ''}`
            : 'no lead · each agent reports to the hub'
        const bl = mem
            .filter((a?: any) => ['waiting', 'crashed', 'queued', 'held'].includes(a.s))
            .map((a?: any) => `${a.n} ${ST[a.s].w}`)
        return markup`<button type="button" class="team" data-team="${team}"><span class="t1"><b>${laneTitle(team)}</b><span>${run}/${mem.length} running</span></span><span class="t2">${t2}</span>${bl.length ? markup`<span class="t3">blocked: ${bl.join(' · ')}</span>` : ''}</button>`
    })}</div>`
}
export function pulseHTML() {
    const tot = Array.from({ length: 30 }, (_?: any, i?: any) =>
            A.reduce((s?: any, a?: any) => s + (H(a)[i] || 0), 0),
        ),
        m = Math.max(10, ...tot)
    const pts = tot
        .map(
            (v?: any, i?: any) =>
                `${(i * (300 / 29)).toFixed(1)},${(38 - (v / m) * 34).toFixed(1)}`,
        )
        .join(' ')
    const runA = A.filter((a?: any) => visible(a) && RUNNING.has(a.s)),
        inw = MSG.filter(inWin)
    // the cap is the example data's, or machine.toml's as the home's answer has it
    const mcap = RAWHOME?.machine?.cap
    const cap = V.demo
        ? V.past && V.scrubM < mm('11:40')
            ? 22
            : 18
        : mcap != null
          ? mcap
          : ur('machine.toml sets no cap')
    return markup`<div class="blk"><h3>Heartbeat, turns a minute, last 30 min</h3><svg class="spark" data-spark="${joinM(tot, ',')}" viewBox="0 0 300 40" preserveAspectRatio="none" aria-label="Fleet heartbeat; hover or touch for values"><polyline fill="none" stroke="var(--good)" stroke-width="1.8" points="${pts}"/></svg>
      <div class="grid2"><div class="stat"><b>${turnsNow(tot)}</b><span>${turnsWord(turnsNow(tot))} a minute ${atT()}</span></div>${mcap == null && !V.demo ? markup`<div class="stat"><b>${runA.length}</b><span>running</span></div>` : markup`<div class="stat"><b>${runA.length} of ${cap}</b><span>running, under the cap</span></div>`}
      <div class="stat"><b>${!V.demo && A.every((a?: any) => a.wUnread) ? ur('no transcript read today') : V.past ? fmt(A.reduce((s?: any, a?: any) => s + tokWin(a), 0) / 1000) : fmt(A.reduce((s?: any, a?: any) => s + a.w, 0)) + ' · ' + fmt(fleetRR())}</b><span>${V.past ? 'tokens written in the window' : 'tokens written · re-read today'}</span></div></div>
      ${
          // the fleet's count waits for the window's messages: not drawn while they are not
          // served (the operator's rule)
          unserved('msgs')
              ? ''
              : markup`<div class="row"><span>messages in the last ${winLabel()}</span><span>${ready('msgs') ? `${inw.length}, ${inw.filter((x?: any) => x.side).length} sideways` : ur('the messages are not read yet')}</span></div>`
      }</div>`
}
