// An agent in the panel: its tabs, Now, Background, Resources, Tokens, Messages and Where. The
// approved design's code (site/test/reference/view.html), as a module.

import {
    ACCTS,
    ASG,
    CARD,
    MSG,
    OWNS,
    RUNNING,
    ST,
    annAt,
    byId,
    tokWin,
    type Ag,
    type Msg,
} from './world'
import { atT, fleetRR, fmt, liveEnd, toneVar } from './common'
import { linkOf, markup, ur, type Html, type Value } from './html'
import { V } from './state'
import { mclock, mwhen } from './time'
import {
    backBtn,
    closeBtn,
    copyHTML,
    explain,
    lastCompact,
    lifeline,
    relHTML,
    doingHTML,
    driftHTML,
    heartHTML,
    whereRows,
} from './agent-parts'
import { inWin, winLabel } from './traffic'
import { convRow, convos } from './chat'
import { bgHTML } from './bg'
import { resHTML } from './res'
import { icon } from './marks'
import { ready } from './regions'
import { errors } from './load'
import { skeleton } from './skeleton'

// the context block, or in its place the dash where the transcript was not read (R5)
const ctxBlock = (a: any, _p: number, read: Html): Html =>
    a.ctxU
        ? markup`<div class="blk"><h3>Context</h3><div class="row"><span>${ur('the transcript was not read')} of ${a.lim}k</span><span>${a.cmp} compaction${a.cmp === 1 ? '' : 's'}</span></div></div>`
        : read

// A session outside the roster in the panel: its name, its state, what it is, the folder it
// works in and whom of the fleet it talked with, and nothing else. skein never started it, so
// the panel offers no start line, no launcher and no command for it (R2).
interface Talk {
    sent: number
    recv: number
    last: number
}

// each agent of the fleet it messaged or heard from in the window, the latest first
function talked(a: Ag): [string, Talk][] {
    const by = new Map<string, Talk>()
    for (const m of MSG.filter(inWin) as Msg[]) {
        const from = m.f === a.id
        if (!from && m.to !== a.id) continue
        const o: string = from ? m.to : m.f
        if (!byId[o] || byId[o].out) continue
        const t = by.get(o) ?? { sent: 0, recv: 0, last: 0 }
        if (from) t.sent++
        else t.recv++
        t.last = Math.max(t.last, m.m)
        by.set(o, t)
    }
    return [...by.entries()].sort((p, q) => q[1].last - p[1].last)
}

// Whom it talked with is drawn from the messages the page holds: the window's when they are
// served, else those of the fleet agents whose answer is read. An empty list before
// the window is read is unread, never "no one" (R5).
function talkHTML(talk: [string, Talk][]): Html {
    if (talk.length)
        return markup`<ul class="rels">${talk.map(([o, t]) => markup`<li><button type="button" class="relit" data-sel="${o}" data-relto="${o}">${byId[o].n} · ${t.sent} sent, ${t.recv} received · last ${mwhen(t.last)}</button></li>`)}</ul>`
    return ready('msgs')
        ? markup`<p class="note">no agent of the fleet</p>`
        : markup`<p class="note">${ur('the messages are not read yet')} not read yet: open a fleet agent it talked with</p>`
}

function outsideHTML(a: Ag): [Html, Html] {
    const talk = talked(a)
    const head = markup`<div class="ititle"><span class="ic">${icon(a.s)}</span><div class="tt"><h2 title="${a.n}">${a.n}</h2><span class="st" data-css="color:${toneVar(ST[a.s].tone)}">${ST[a.s].w}</span></div>${backBtn}${closeBtn}</div>`
    // a folder that is not served is left out, as a row with no value is (2026-10-21)
    const top = markup`<div class="isec"><p class="meta">outside the fleet · ${a.kind || 'outside session'}</p>
      ${a.wt && a.wt !== '—' ? markup`<div class="blk"><h3>Where</h3><div class="row"><span>folder</span><span>${a.wt}</span></div></div>` : ''}
      <div class="blk"><h3>Talked with, in the last ${winLabel()}</h3>${talkHTML(talk)}</div></div>`
    return [head, top]
}

export function agentHTML(a?: any) {
    // a session outside the roster is its own panel: skein never started it (R2)
    if (a.out) return outsideHTML(a)
    const p = a.ctx / a.lim,
        acct = ACCTS.find((x?: any) => x.n === a.acct),
        run = RUNNING.has(a.s)
    const mine = MSG.filter((m?: any) => (m.f === a.id || m.to === a.id) && m.m <= liveEnd())
        .slice()
        .reverse()
    const as = ASG[a.id]
    const asgBlock = ['hub', 'oversight'].includes(a.role)
        ? ''
        : as
          ? markup`<div class="blk"><h3>Assigned</h3><div class="asg ${as.other ? 'mismatch' : ''}"><div class="row"><span>${as.ticket}</span><span>by ${as.by} at ${as.t}</span></div>${as.branch ? markup`<div class="row"><span>branch</span><span>${as.branch}</span></div>` : ''}${as.other ? markup`<div class="row"><span data-css="color:var(--attn)">working on</span><span data-css="color:var(--attn)">${as.other}, not what it was assigned</span></div>` : ''}<span class="src">from ${as.src}${/no skein assign|only/.test(as.src) ? ' · weaker: ask the lead to record it with skein assign' : ''}</span></div></div>`
          : !V.demo
            ? '' // what an agent was assigned waits on skein assign
            : markup`<div class="blk"><h3>Assigned</h3><p class="note">Nothing recorded. A lead records it with <code>skein assign "${a.n}" &lt;ticket&gt;</code>.</p></div>`
    const ow = OWNS[a.id]
    const resp = ow
        ? markup`<div class="blk"><h3>Responsible for</h3><div class="asg"><span data-css="font-size:var(--fs-s)">${CARD[ow[1]]}</span><div class="row"><span>owns</span><span>${ow[2]}</span></div><a class="src" href="${linkOf(a.cardUrl)}" target="_blank" rel="noopener noreferrer">role card: ${ow[1]}.md</a></div></div>`
        : ''
    let body: Value = ''
    if (V.tab === 'now') {
        const lg = (V.past && a.pastLog ? a.pastLog : a.log) ?? []
        const an = annAt(a.id, liveEnd())
        body = markup`${
            an.length
                ? markup`<div class="blk"><h3>Annotations</h3><ul class="rlist">${an.map((x?: any) => markup`<li class="ann ${x.k}"><span class="rk">${x.k === 'rate' ? 'rate limit' : x.k === 'compact' ? 'compacting' : x.k === 'hook' ? 'hook' : 'guard'}</span><span>${x.text}</span><span class="rs">since ${mwhen(x.from)}</span></li>`)}</ul></div>`
                : ''
        }${relHTML(a)}${resp}${asgBlock}${
            run
                ? markup`
        ${String(doingHTML(a)) ? markup`<div class="blk"><h3>Doing ${atT()}</h3>${doingHTML(a)}</div>` : ''}
        <div class="blk"><h3>Heartbeat, turns a minute, last 30 min</h3>${heartHTML(a)}</div>
        ${ctxBlock(a, p, markup`<div class="blk"><h3>Context</h3><div class="row"><span>${a.ctx}k of ${a.lim}k</span><span>${Math.round(p * 100)}% · ${a.cmp} compaction${a.cmp === 1 ? '' : 's'}</span></div><div class="bar ${p >= 0.9 ? 'bad' : p >= 0.8 ? 'attn' : ''}" data-tip="Context|${a.ctx}k of ${a.lim}k (${(p * 100).toFixed(1)}%)|${a.cmp} compaction${a.cmp === 1 ? '' : 's'} this session|${lastCompact(a)}"><i data-css="width:${Math.min(100, p * 100).toFixed(1)}%"></i></div></div>`)}
        ${lg.length ? markup`<div class="blk"><h3>Recent steps</h3><ul class="log">${lg.slice(0, 7).map((l?: any, i?: any) => markup`<li class="${i === 0 && l.fresh ? 'new' : ''}"><span class="tm">${l.t}</span><span class="tool">${l.tool}</span><span class="d" data-content>${l.d}</span></li>`)}</ul></div>` : ''}`
                : markup`
        <div class="blk"><h3>Where it left off</h3><div class="now" data-content>${a.nowline || a.ticket}<span class="t">read from the team run log on main</span></div></div>
        <div class="blk"><h3>${a.s === 'crashed' ? 'Restart it' : a.s === 'done' ? 'Its answer' : 'Start it again'}</h3>${a.s === 'done' ? markup`<div class="now" data-content>${a.ticket}</div>` : copyHTML(`skein start "${a.n}" --apply`)}${a.s === 'crashed' ? markup`<p class="note">${a.unpushed != null ? `Its ${a.unpushed} unpushed files are in its worktree.` : 'Whatever it had not pushed is in its worktree.'} The restart resumes the same session, so nothing is lost.</p>` : ''}</div>`
        }`
        body = markup`${body}<div class="blk"><h3>Lifecycle</h3>${lifeline(a)}</div>`
    }
    if (V.tab === 'tokens' && V.past) {
        body = markup`<div class="blk"><h3>Tokens in the window</h3><div class="grid2"><div class="stat"><b>${fmt(tokWin(a) / 1000)}</b><span>written, the last ${winLabel()} as at ${mclock(V.scrubM)}</span></div><div class="stat"><b>${a.ctx}k</b><span>context at ${mclock(V.scrubM)}</span></div></div></div><p class="note">Session totals show when you go back to live.</p>`
    } else if (V.tab === 'tokens') {
        const rec = MSG.filter((m?: any) => m.to === a.id)
        body = markup`<div class="blk"><h3>Tokens today</h3><div class="grid2"><div class="stat"><b>${a.tokU ? ur('the transcript was not read') : fmt(a.w)}</b><span>written</span></div><div class="stat"><b>${a.tokU ? ur('the transcript was not read') : fmt(a.rr)}</b><span>re-read from cache</span></div><div class="stat"><b>${((a.rr / Math.max(1, fleetRR())) * 100).toFixed(1)}%</b><span>of the fleet's re-read</span></div><div class="stat"><b>${a.cmp}</b><span>compactions</span></div></div></div>
        <div class="blk"><h3>Budget</h3><div class="row"><span>context limit</span><span>${a.lim}k</span></div><div class="row"><span>model</span><span>${a.model}</span></div><div class="row"><span>messages received</span><span>${rec.length}${rec.every((m?: any) => m.cost == null) ? '' : `, cost ≈ ${rec.reduce((s?: any, m?: any) => s + (m.cost ?? 0), 0)}k re-read`}</span></div></div>
        ${acct ? markup`<div class="blk"><h3>Account</h3><div class="row"><span>${acct.n}</span><span>5 hours ${acct.h5 == null ? ur('not read') : `${acct.h5}%`} · week ${acct.wk == null ? ur('not read') : `${acct.wk}%`}</span></div>${acct.h5 >= 90 ? markup`<div class="row"><span data-css="color:var(--attn)">over the 90% switch line</span><span data-css="color:var(--attn)">moves at its next turn</span></div>` : ''}</div>` : ''}`
    }
    // its messages are the window's, or its own answer's while the window's are not served:
    // until that answer is in, the tab says nothing rather than none
    const told = ready('msgs') || a.detail
    if (V.tab === 'messages' && told) {
        const cs = convos().filter(
            (c?: any) => c.ids.includes(a.id) && (c.kind === 'pair' || a.role === 'lead'),
        )
        body = cs.length
            ? markup`<div class="blk"><h3>Its conversations</h3><ul class="convs">${cs.map(convRow)}</ul></div><p class="note">Tap one to read it in Chat. Sideways ones are dashed.</p>`
            : ''
    }
    if (V.tab === 'bg') {
        body =
            bgHTML(a) ||
            markup`<p class="note">No subagents, shells, monitors or workflows in this window.</p>`
    }
    if (V.tab === 'res') {
        body = resHTML(a)
    }
    // live, the tabs its own answer fills keep their skeleton until it is in, never "0" or
    // "not running" before it (the designer); a failed read says why
    if (!V.demo && !V.past && !told && ['tokens', 'messages', 'res'].includes(V.tab))
        body = errors.agent
            ? markup`<p class="sknote bad" role="alert"><b>${a.n}'s answer could not be read:</b> ${errors.agent}</p>`
            : skeleton('ibody')
    if (V.tab === 'where') {
        body = markup`<div class="blk"><h3>Where</h3>${whereRows(a)}<div class="row"><span>reports to</span><span>${a.up}</span></div><div class="row"><span>team</span><span>${a.team === 'direct' ? 'no team' : a.team}</span></div></div>
        <div class="blk"><h3>Commands</h3>${copyHTML(`skein status "${a.n}"`)}${run ? copyHTML(`skein stop "${a.n}" --apply`) : ''}${copyHTML(`skein usage "${a.n}"`)}</div>`
    }
    const head = markup`<div class="ititle"><span class="ic">${icon(a.s)}</span><div class="tt"><h2 title="${a.n}">${a.n}</h2><span class="st" data-css="color:${toneVar(ST[a.s].tone)}">${a.throw ? `throwaway ${a.kind} · ` : ''}${ST[a.s].w}</span></div>${backBtn}${closeBtn}</div>
      <div class="opens">${run ? markup`<a class="btn primary" href="https://claude.ai/code" target="_blank" rel="noopener noreferrer" title="Remote Control is on: the session is in the Claude app and on claude.ai/code under its roster name">Open in Claude</a>` : markup`<button type="button" class="btn primary" data-copy="skein start &quot;${a.n}&quot; --apply">Copy start line</button>`}<a class="btn mac-only" href="superset://v2-workspace/${a.ws || a.sid}" title="Opens this agent's terminal in Superset, on the Mac that runs it">Open in Superset</a></div>`
    const top = markup`<div class="isec">${V.past ? markup`<p class="pastnote">As it was at ${mwhen(V.scrubM)}: steps, tokens and messages up to that moment.</p>` : ''}
      <p class="meta">${a.role} · ${a.team === '—' || a.team === 'direct' ? 'no team' : 'team ' + a.team} · reports to ${a.up}</p>
      ${run ? markup`<p class="note">Remote Control on: in the Claude app as “${a.n}”.</p>` : ''}<p class="note phone-only">Superset opens only on the Mac; on the phone use Open in Claude. This page reaches the phone through <code>tailscale serve</code>, tailnet only.</p>
      <div class="pills"><span class="pill">${a.model}</span>${a.acct !== '—' ? markup`<span class="pill ${acct && acct.h5 >= 90 ? 'attn' : ''}">${a.acct}</span>` : ''}${a.ttl ? markup`<span class="pill attn">stops by ${a.ttl}</span>` : ''}</div>${explain(a)}${driftHTML(a)}</div>
      <div class="tabs" role="tablist">${[
          ['now', 'Now'],
          ['bg', 'Background'],
          ['res', 'Resources'],
          ['tokens', 'Tokens'],
          ['messages', told ? `Messages (${mine.length})` : 'Messages'],
          ['where', 'Where'],
      ].map(
          ([k, l]: any) =>
              markup`<button type="button" role="tab" data-tab="${k}" aria-selected="${V.tab === k}">${l}</button>`,
      )}</div>
      <div class="isec">${body}</div>`
    return [head, top]
}
