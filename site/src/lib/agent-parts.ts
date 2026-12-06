// The parts of an agent's panel: its banner, lifeline, sparkline and relations. The approved
// design's code (site/test/reference/view.html), as a module.

import { joinM, markup, ur, type Value } from './html'
import { H, beats, liveEnd } from './common'
import { ST, byId } from './world'
import { icon } from './marks'
import { EVENTS } from './track'
import { mwhen } from './time'
import { relKinds } from './focus'
import { ago, ticketOf } from './names'
import { chain, winLabel } from './traffic'
import { V } from './state'

export const copyHTML = (c?: any) =>
    markup`<div class="cmd"><code>${c}</code><button type="button" class="btn" data-copy="${c}">Copy</button></div>`
/** Each Copy under root puts its command on the clipboard, and says so. */
export function wireCopy(root: ParentNode): void {
    root.querySelectorAll<HTMLElement>('[data-copy]').forEach(
        (x) =>
            (x.onclick = () => {
                const t = x.dataset['copy'] ?? '',
                    o = x.textContent
                try {
                    navigator.clipboard.writeText(t).then(
                        () => {
                            x.textContent = 'Copied'
                            setTimeout(() => (x.textContent = o), 1400)
                        },
                        () => {
                            x.textContent = 'Select it'
                        },
                    )
                } catch {
                    x.textContent = 'Select it'
                }
            }),
    )
}
export const closeBtn = markup`<button type="button" class="btn ico" data-close aria-label="Close the panel">×</button>`
export const backBtn = markup`<button type="button" class="back" data-back aria-label="Back to the overview">‹ Overview</button>`
export function explain(a?: any) {
    const S_ = ST[a.s]
    const extra = (
        {
            waiting: a.ask,
            idle: a.rest,
            standing: a.stand,
            starting: a.start,
            queued: a.queue,
            held: a.hold,
            crashed: a.crash,
        } as Record<string, any>
    )[a.s]
    return markup`<div class="stbanner ${S_.tone}">${icon(a.s)}<div><b>${S_.w}</b><span>${extra || S_.says}</span></div></div>`
}
export function lifeline(a?: any) {
    const path: any = ['queued', 'starting', 'working', 'idle', 'standing', 'exited']
    const cur = a.s === 'waiting' ? 'working' : a.s
    return markup`<div class="lifeline">${joinM(
        path.map((s?: any) => markup`<span class="${s === cur ? 'on' : ''}">${ST[s].w}</span>`),
        markup`<i>›</i>`,
    )}</div>`
}
export const spark = (h?: any) => {
    const m = Math.max(6, ...h)
    return h
        .map(
            (v?: any, i?: any) =>
                `${(i * (300 / (h.length - 1))).toFixed(1)},${(38 - (v / m) * 34).toFixed(1)}`,
        )
        .join(' ')
}
export const lastCompact = (a?: any) => {
    if (a.out) return ''
    const e = EVENTS.filter(
        (x?: any) => x.id === a.id && x.k === 'compact' && x.m <= liveEnd(),
    ).pop()
    return e ? `last compaction ${mwhen(e.m)}` : 'no compaction in 30 days'
}
export function relHTML(a?: any) {
    if (a.out) return markup``
    const k = relKinds(a.id)
    const li = (id?: any, txt?: any) =>
        markup`<li><button type="button" class="relit" data-sel="${id}" data-relto="${id}">${txt}</button></li>`
    const talk = Object.entries(k.talk).sort((p?: any, q?: any) => q[1].last - p[1].last)
    return markup`<div class="blk"><h3>Relations, in the last ${winLabel()} <label class="chk2"><input type="checkbox" data-withteam ${V.withTeam ? 'checked' : ''}> include team</label></h3><ul class="rels">
      <li class="rh">Reports to</li>${li(chain(a.id)[1] && chain(a.id)[1] !== 'op' ? chain(a.id)[1] : a.id, k.up.join(' → '))}
      ${k.reps.length ? markup`<li class="rh">Reports</li>${k.reps.map((b?: any) => li(b.id, `${b.n} · ${ST[b.s].w}`))}` : ''}
      ${k.spawned.length || k.subs.length ? markup`<li class="rh">Spawned</li>${k.spawned.map((b?: any) => li(b.id, `${b.n} · ${ST[b.s].w}`))}${k.subs.map((s?: any) => markup`<li class="relsub">${s.type}: ${s.desc}</li>`)}` : ''}
      ${talk.length ? markup`<li class="rh">Talked with</li>${talk.map(([o, t]: any) => li(o, markup`${byId[o].n} · ${t.sent} sent, ${t.recv} received · last ${mwhen(t.last)}${t.side ? markup` · <b class="sidec">sideways</b>` : ''}${t.out ? markup` · <b class="outf">outside</b>` : ''}`))}` : ''}
    </ul></div>`
}

/** What the agent does now: the call in flight while it works, else its last call and how long
 * ago, never a duration from a call nothing is running. */
export function doingHTML(a?: any) {
    const t = ticketOf(a)
    if (a.step && a.s === 'working')
        return markup`<div class="now" data-content>${a.step[0]} · ${a.step[1]}<span class="t">${[a.stepSince >= 1 ? `for ${a.stepSince} min` : '', t].filter(Boolean).join(' · ')}</span></div>`
    if (a.lastStep)
        return t
            ? markup`<div class="now" data-content>${t}<span class="t">last: ${a.lastStep[0]} ${ago(a.lastStep[1])}</span></div>`
            : markup`<div class="now" data-content>last: ${a.lastStep[0]} ${ago(a.lastStep[1])}</div>`
    return t ? markup`<div class="now" data-content>${t}</div>` : markup``
}
/** The heartbeat from the transcript's own times, or the dash with the reason none was read. */
export function heartHTML(a?: any) {
    const b = beats(a)
    if (!b && !V.demo)
        return markup`<p class="note">${ur(V.past ? 'turns at a past moment are not served (G-127)' : 'no transcript of it could be read')}</p>`
    const h = b ?? H(a)
    return markup`<svg class="spark" data-spark="${joinM(h, ',')}" viewBox="0 0 300 40" preserveAspectRatio="none" aria-label="Heartbeat; hover or touch for values"><polyline fill="none" stroke="${a.s === 'working' ? 'var(--good)' : 'var(--grey)'}" stroke-width="1.8" points="${spark(h)}"/></svg>`
}

const n_ = (n: number, one: string, many: string): string => `${n} ${n === 1 ? one : many}`
/** Where its work is and whether it is saved, the R3 fact: the worktree and the session
 *  while they have values, the branch, and what is not committed or not pushed. */
export function whereRows(a?: any) {
    const row = (k: string, v: Value) =>
        markup`<div class="row"><span>${k}</span><span>${v}</span></div>`
    const tree =
        a.dirty == null
            ? ur('git status was not read')
            : a.dirty
              ? n_(a.dirty, 'file not committed', 'files not committed')
              : 'clean'
    const push =
        a.unpushed == null
            ? 'no upstream'
            : a.unpushed
              ? n_(a.unpushed, 'commit not pushed', 'commits not pushed')
              : 'pushed'
    return markup`${a.wt !== '—' ? row('worktree', a.wt) : ''}${a.branch ? markup`${row('branch', a.branch)}${row('work', markup`${tree} · ${push}`)}` : ''}${a.sid !== '—' ? row('session', a.sid) : ''}`
}
/** The settings changed since it started, which apply at its next start. */
export function driftHTML(a?: any) {
    return a.drift
        ? markup`<div class="stbanner drift"><div><b>Settings changed since it started</b><span>${joinM(a.drift, ' · ')} · applies at its next start</span></div></div>`
        : ''
}
