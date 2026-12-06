// The accounts: their cards, in the side panel's place on a project's page and in the popover on
// the home, and the one mark of a limit, a dot on the top bar's Accounts button. A limit is never
// a Needs you item: no one can lift it before its reset, so it is told here and by the agent it
// holds back (the approved design's code, site/test/reference/view.html).

import { $ } from './els'
import { put } from './dom'
import { V } from './state'
import { A, ACCTS, RUNNING } from './world'
import { joinM, markup, ur } from './html'
import {
    allPast,
    cswapDown,
    cswapWords,
    limitHold,
    noSwitcher,
    readClock,
    switchLine,
} from './limits'
import { fmtPct } from './units'
import { visible } from './common'
import { offIn } from './present'
import { backBtn } from './agent-parts'

// Close returns to the overview, as Back does: the accounts are a place the panel visits
const closeAccts = markup`<button type="button" class="btn ico" data-back aria-label="Close the accounts">×</button>`

// a limit's figure and its reset, or the dash where the switcher read none
const lim = (v: number | null, reset: string) =>
    v == null
        ? ur('the account switcher read no figure for this limit')
        : markup`${fmtPct(v)} · resets ${reset}`

const runningOn = (n?: string) =>
    A.filter((a?: any) => (n == null || a.acct === n) && RUNNING.has(a.s))

// what an account is to a start, the same words in every state (the designer)
const role = (ac: any, on: number) =>
    ac.active ? 'active for new starts' : on ? 'in use' : 'spare'

// while the switcher can't be read, each account says unread for each limit, never a
// percentage it didn't read and never 0
const unreadCard = (ac?: any) => {
    const on = runningOn(ac.n).length
    return markup`<div class="ac ${ac.active ? 'active' : ''}"><div class="nm"><span>${ac.n}</span><em>${role(ac, on)}</em></div>
      <div class="row"><span>5 hours</span><span class="note">unread</span></div><div class="row"><span>week</span><span class="note">unread</span></div></div>`
}

/** What the switcher's state means for a start: red while it can't be read, every start
 *  refused (R4); amber while every account is past its line, each start waiting for its
 *  account's reset. Nothing while an account has room. */
export function acctNote() {
    const down = cswapDown()
    const queued = A.filter((a?: any) => a.s === 'queued').map((a?: any) => a.n)
    const run = runningOn().length
    if (noSwitcher())
        return markup`<div class="acnote" role="status"><b>No account switcher on this machine</b><p>skein reads cswap's files to check a start's account against its limits. With no cswap there is no account to read, so a start checks none and the other checks still hold (R4, D23).</p></div>`
    const at = readClock()
    if (down)
        return markup`<div class="acnote bad" role="status"><b>Can't read cswap</b><p>${at ? `At ${at} ` : ''}${cswapWords(down)}. skein tries again with every read.</p>
      <p>Until it reads, every start is refused: a start checks its account, and an account that can't be read refuses it (R4).${queued.length ? ` ${queued.join(', ')}, queued, ${queued.length === 1 ? 'waits' : 'wait'} for this too.` : ''} ${run ? `The ${run} running carry on.` : 'Nothing is running.'}</p></div>`
    const past = allPast()
    if (past) {
        const resets = past
            .filter((p) => p.reset)
            .map((p) => markup`on ${p.name} until <b>${p.reset}</b>`)
        // with the box at one line, this is where to learn who waits (the designer)
        const waits = waitLines().map((w) => w + '.')
        return markup`<div class="acnote attn" role="status"><b>Every account is past cswap's ${switchLine()}% line</b><p>There's no account to move to, so new starts wait for their account's reset${resets.length ? markup`: ${joinM(resets, ', ')}` : ''}.${waits.length ? ` ${waits.join(' ')}` : ''}</p>
      <p>Running agents carry on; skein stops none of them. Room sooner means another account in cswap, and adding one is a person's job.</p></div>`
    }
    return ''
}

/** One card per account: both limits with their resets, and who runs on it. */
export function acctCards() {
    if (noSwitcher()) return markup`${acctNote()}`
    if (cswapDown())
        return markup`${acctNote()}${ACCTS.map(unreadCard)}<p class="note">Unread is unread: no account shows a percentage it didn't read, and none shows 0.</p>`
    // with every account past the line there is nowhere to move to: the note above says so
    const nowhere = !!allPast()
    return markup`${acctNote()}${ACCTS.map((ac?: any) => (V.demo ? demoCard(ac, nowhere) : card(ac, nowhere)))}`
}

// the example data's card, as the reference draws it
function demoCard(ac?: any, nowhere?: boolean) {
    const on = A.filter((a?: any) => a.acct === ac.n && RUNNING.has(a.s)),
        c = (v?: any) => (v >= 90 ? 'bad' : v >= 80 ? 'attn' : '')
    return markup`<div class="ac ${ac.active ? 'active' : ''}"><div class="nm"><span>${ac.n}</span><em>${role(ac, on.length)}</em></div>
      <div class="row"><span>5 hours</span><span>${lim(ac.h5, ac.r5)}</span></div><div class="bar ${c(ac.h5)}"><i data-css="width:${ac.h5 ?? 0}%"></i></div>
      <div class="row"><span>week</span><span>${lim(ac.wk, ac.rw)}</span></div><div class="bar ${c(ac.wk)}"><i data-css="width:${ac.wk ?? 0}%"></i></div>
      <div class="who">${
          joinM(
              on.map((a?: any) => markup`<button type="button" data-sel="${a.id}">${a.n}</button>`),
              '',
          ) || markup`<span class="note">no agent on it</span>`
      }</div>
      <p class="note ${ac.h5 >= 90 ? 'attn' : ''}">${ac.h5 >= 90 && !nowhere ? `over the switch line: ${on.length} agent${on.length === 1 ? ' moves' : 's move'} to the account with the most room at the next turn` : `${on.length} running here`}</p></div>`
}

// reading a machine: past the switch line is amber, since it needs you and nothing is broken, and
// a full limit red; who runs on it, or one muted line when none does (the designer)
function card(ac?: any, nowhere?: boolean) {
    const on = A.filter((a?: any) => a.acct === ac.n && RUNNING.has(a.s)),
        line = switchLine(),
        c = (v?: any) => (v == null ? '' : v >= 100 ? 'bad' : v >= line ? 'attn' : ''),
        over = (ac.h5 ?? 0) >= line || (ac.wk ?? 0) >= line
    return markup`<div class="ac ${ac.active ? 'active' : ''}"><div class="nm"><span>${ac.n}</span><em>${role(ac, on.length)}</em></div>
      <div class="row"><span>5 hours</span><span>${lim(ac.h5, ac.r5)}</span></div><div class="bar ${c(ac.h5)}"><i data-css="width:${ac.h5 ?? 0}%"></i></div>
      <div class="row"><span>week</span><span>${lim(ac.wk, ac.rw)}</span></div><div class="bar ${c(ac.wk)}"><i data-css="width:${ac.wk ?? 0}%"></i></div>
      ${
          on.length
              ? markup`<div class="who">${joinM(
                    on.map(
                        (a?: any) =>
                            markup`<button type="button" data-sel="${a.id}">${a.n}</button>`,
                    ),
                    '',
                )}</div>`
              : markup`<p class="note">no agent on it</p>`
      }${over && !nowhere && on.length ? markup`<p class="note attn">over the switch line: ${on.length} agent${on.length === 1 ? ' moves' : 's move'} to the account with the most room at the next turn</p>` : ''}</div>`
}

/** The agents whose start a limit holds back: the server's word outside the example data. */
// a queued agent is a line in its team's box, not a bird, and a limit still holds it
export const heldByLimit = () =>
    A.filter((a?: any) => (visible(a) || offIn(a, a.s)) && a.s === 'queued' && a.limit)

/** Who waits for which account's reset, one line each: "builder-2 waits for work's reset", by
 *  its account's reset, which the line above it times: one time, never two that round apart
 *  (the designer). The accounts' card and the List's strip both say it. */
export const waitLines = (): string[] =>
    heldByLimit().map((a?: any) => {
        const on = /^queued until [^:]+:\d\d(?: [^:]*)?: (\S+) is at/.exec(a.queue ?? '')?.[1]
        if (on) return `${a.n} waits for ${on}'s reset`
        const t = limitHold(a)?.replace(/^queued: account,? ?/, '')
        return `${a.n} waits${t ? ` for ${t}` : ''}`
    })

/** The dot on the Accounts button, shown only while a limit holds an agent's work back; the
 *  button itself red while the switcher can't be read. */
export function acctMark() {
    const held = heldByLimit(),
        down = cswapDown()
    $('acctwarn').hidden = !held.length && !down
    // a limit holding a start needs you, and nothing is broken: amber; red is the switcher unread
    $('acctwarn').classList.toggle('attn', !V.demo && !down)
    $('acctbtn').classList.toggle('over', !!held.length && !down)
    $('acctbtn').classList.toggle('down', !!down)
    acctStrip(down)
    $('acctbtn').setAttribute(
        'title',
        down
            ? `Accounts: cswap can't be read, so nothing starts`
            : held.length
              ? `Accounts: a limit holds ${held.map((a?: any) => a.n).join(', ')} back`
              : 'Accounts',
    )
}

/** The accounts in the side panel's place, as the agent inspector takes it; Close returns to the overview. */
export function accountsHTML() {
    const at = readClock()
    const st = noSwitcher()
        ? markup`<span class="st">no account switcher</span>`
        : cswapDown()
          ? markup`<span class="st bad">cswap unread${at ? ` at ${at}` : ''}</span>`
          : V.demo
            ? markup`<span class="st">switching at ${switchLine()}%, the account switcher's own setting${V.past ? '' : ' · live'}</span>`
            : markup`<span class="st">cswap switches at ${switchLine()}%${V.past ? '' : ' · live'}</span>`
    const head = markup`<div class="ititle"><div class="tt"><h2>Accounts</h2>${st}</div>${backBtn}${closeAccts}</div>`
    return [head, markup`<div class="isec"><div class="acs">${acctCards()}</div></div>`]
}

// the strip over the board and the list while the switcher can't be read: red, since it's
// broken, and gone when it reads; nothing to press. The views start under it, so it
// covers nothing, and the board fits itself again to the room left
function acctStrip(down: string | null) {
    let el = document.getElementById('acstrip')
    const on = !!down && !document.body.classList.contains('home')
    if (on && !el) {
        el = document.createElement('div')
        el.id = 'acstrip'
        el.className = 'acstrip'
        el.setAttribute('role', 'status')
        $('content').prepend(el)
    }
    if (el && on) {
        const run = runningOn().length
        put(
            el,
            markup`<b>cswap can't be read</b><span>: every account's use is unread, so nothing starts until it reads again.${run ? ` The ${run} running carry on.` : ''}</span>`,
        )
    }
    if (el) el.hidden = !on
    const h = on && el ? `${el.offsetHeight + 16}px` : ''
    document.body.classList.toggle('acdown', on)
    if (h !== document.body.style.getPropertyValue('--acstrip-h')) {
        document.body.style.setProperty('--acstrip-h', h)
        dispatchEvent(new Event('resize'))
    }
}
